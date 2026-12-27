package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"time"

	pb "pilot/api/proto"
	"pilot/internal/agents"
)

var commandTimeout = errors.New("Tempo massimo del comando raggiunto. Controlla lo stato prima di riprovare.")

type liveCommand struct {
	line   string
	result chan *pb.TerminalOutput
}
type viewer struct {
	ctx  context.Context
	term *agents.Terminal
}
type sharedPTY struct {
	id       string
	host     int64
	name     string
	ctx      context.Context
	cancel   context.CancelFunc
	terminal *agents.Terminal
	commands chan liveCommand
	viewers  chan viewer
}

func (g *consoleGrant) openPTY(host int64, name string) (*sharedPTY, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if s := g.shells[host]; s != nil && s.ctx.Err() == nil {
		return s, nil
	}
	ctx, cancel := context.WithCancel(g.ctx)
	term, err := g.registry.hub.OpenConsole(ctx, host)
	if err != nil {
		cancel()
		return nil, err
	}
	var nonce [16]byte
	rand.Read(nonce[:])
	s := &sharedPTY{id: fmt.Sprintf("%x", nonce), host: host, name: name, ctx: ctx, cancel: cancel, terminal: term, commands: make(chan liveCommand), viewers: make(chan viewer)}
	if g.shells == nil {
		g.shells = map[int64]*sharedPTY{}
	}
	g.shells[host] = s
	go s.run()
	return s, nil
}

func (g *consoleGrant) interactive(ctx context.Context, p principal, host int64, name, key, line string) (object, error) {
	s, err := g.openPTY(host, name)
	for i := 0; err == agents.ErrConsolePending && i < 12; i++ {
		select {
		case <-ctx.Done():
			return nil, deniedRead
		case <-time.After(150 * time.Millisecond):
		}
		s, err = g.openPTY(host, name)
	}
	if err != nil {
		return nil, err
	}
	if !g.valid(p) || !g.audit(host, "*", "command:"+fmt.Sprintf("%x", sha256.Sum256([]byte(line)))) {
		return nil, deniedRead
	}
	command := liveCommand{line, make(chan *pb.TerminalOutput, 1)}
	select {
	case <-ctx.Done():
		return nil, deniedRead
	case <-s.ctx.Done():
		return nil, missingRead
	case s.commands <- command:
	}
	select {
	case <-ctx.Done():
		s.cancel()
		if ctx.Err() == context.DeadlineExceeded && g.ctx.Err() == nil {
			return nil, commandTimeout
		}
		return nil, deniedRead
	case <-s.ctx.Done():
		return nil, missingRead
	case out := <-command.result:
		if out == nil {
			return nil, agents.ErrConsoleBusy
		}
		return g.result(p, host, key, out)
	}
}

// Only the owning browser view may attach. No second OpenConsole or login.
func (g *consoleGrant) attach(ctx context.Context, host int64, id string) (*agents.Terminal, error) {
	g.mu.Lock()
	s := g.shells[host]
	g.mu.Unlock()
	if s == nil || s.id != id {
		return nil, deniedRead
	}
	v := viewer{ctx, &agents.Terminal{Input: make(chan *pb.TerminalInput), Output: make(chan *pb.TerminalOutput, 64), Done: make(chan struct{})}}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.ctx.Done():
		return nil, missingRead
	case s.viewers <- v:
		return v.term, nil
	}
}

const scrollbackBytes = 128 << 10

type terminalStream struct {
	prefix                   []byte
	partial                  []byte
	replay                   []byte
	account                  string
	ready, manual, capturing bool
	active                   *liveCommand
	output                   []byte
	outputLimit              int
	tail                     []byte
	truncated                bool
	view                     viewer
}

func (t *terminalStream) detach() {
	if t.view.term != nil {
		close(t.view.term.Done)
		t.view = viewer{}
	}
}
func (t *terminalStream) emit(data []byte) {
	if len(data) == 0 {
		return
	}
	t.replay = append(t.replay, data...)
	if len(t.replay) > scrollbackBytes {
		t.replay = t.replay[len(t.replay)-scrollbackBytes:]
	}
	if t.view.term != nil {
		select {
		case t.view.term.Output <- &pb.TerminalOutput{Output: bytes.Clone(data)}:
		default:
			t.detach()
		}
	}
	if t.active != nil && t.capturing {
		if t.outputLimit == 0 {
			t.outputLimit = consoleOutputLimit()
		}
		n := min(len(data), t.outputLimit-len(t.output))
		t.output = append(t.output, data[:n]...)
		if n < len(data) {
			if !t.truncated {
				t.tail = bytes.Clone(t.output[t.outputLimit/2:])
				t.output = t.output[:t.outputLimit]
				t.truncated = true
			}
			t.tail = append(t.tail, data[n:]...)
			t.tail = t.tail[len(t.tail)-(t.outputLimit-t.outputLimit/2):]
		}
	}
}

// The PTY can split an OSC at any byte, or coalesce it with the prompt.
func (t *terminalStream) feed(chunk []byte) {
	data := append(t.partial, chunk...)
	t.partial = nil
	for len(data) > 0 {
		i := bytes.Index(data, t.prefix)
		if i < 0 {
			for n := min(len(data), len(t.prefix)-1); n > 0; n-- {
				if bytes.Equal(data[len(data)-n:], t.prefix[:n]) {
					t.partial = bytes.Clone(data[len(data)-n:])
					data = data[:len(data)-n]
					break
				}
			}
			t.emit(data)
			return
		}
		t.emit(data[:i])
		data = data[i:]
		rest := data[len(t.prefix):]
		end := bytes.IndexByte(rest, 7)
		if end < 0 && len(rest) <= 5 {
			t.partial = bytes.Clone(data)
			return
		}
		if end < 0 || end > 5 {
			t.emit(data[:1])
			data = data[1:]
			continue
		}
		event := string(rest[:end])
		data = rest[end+1:]
		if event == "start" {
			t.capturing = true
			continue
		}
		code, err := strconv.ParseUint(event, 10, 8)
		if err != nil {
			continue
		}
		t.ready = true
		t.manual = false
		if t.active != nil {
			if t.truncated {
				copy(t.output[t.outputLimit/2:], t.tail)
				t.tail = nil
			}
			t.active.result <- &pb.TerminalOutput{Account: t.account, Completed: true, ExitCode: int32(code), Output: t.output, Truncated: t.truncated}
			t.active = nil
			t.output = nil
			t.truncated = false
		}
		t.capturing = false
	}
}

func (s *sharedPTY) send(frame *pb.TerminalInput) bool {
	select {
	case s.terminal.Input <- frame:
		return true
	case <-s.terminal.Done:
	case <-s.ctx.Done():
	case <-time.After(5 * time.Second):
	}
	return false
}

func (s *sharedPTY) run() {
	defer s.cancel()
	t := terminalStream{prefix: []byte("\x1b]777;" + s.id + ";")}
	defer t.detach()
	if !s.send(&pb.TerminalInput{Assistant: true, PromptId: s.id, Cols: 100, Rows: 30}) {
		return
	}
	opening := time.NewTimer(8 * time.Second)
	defer opening.Stop()
	for {
		var input <-chan *pb.TerminalInput
		var disconnected <-chan struct{}
		var commands <-chan liveCommand
		if t.ready {
			commands = s.commands
			opening.Stop()
		}
		if t.view.term != nil {
			input = t.view.term.Input
			disconnected = t.view.ctx.Done()
		}
		select {
		case <-s.ctx.Done():
			return
		case <-opening.C:
			return
		case <-s.terminal.Done:
			return
		case <-disconnected:
			t.detach()
		case v := <-s.viewers:
			t.detach()
			t.view = v
			v.term.Output <- &pb.TerminalOutput{Ready: true, Account: t.account}
			if len(t.replay) > 0 {
				v.term.Output <- &pb.TerminalOutput{Output: bytes.Clone(t.replay)}
			}
		case frame := <-input:
			if len(frame.Input) > 0 {
				if t.active != nil {
					if !bytes.Equal(frame.Input, []byte{3}) {
						continue
					}
				} else {
					t.manual = true
				}
			}
			if !s.send(frame) {
				return
			}
		case c := <-commands:
			if t.active != nil || t.manual {
				c.result <- nil
				continue
			}
			t.active = &c
			t.capturing = false
			if !s.send(&pb.TerminalInput{Input: []byte("\x1b[200~" + c.line + "\x1b[201~\r")}) {
				return
			}
		case frame, ok := <-s.terminal.Output:
			if !ok || frame.Failed {
				return
			}
			if frame.Ready {
				t.account = frame.Account
			}
			t.feed(frame.Output)
		}
	}
}
