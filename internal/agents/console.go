package agents

import (
	"context"
	"crypto/sha256"
	"errors"
	"sync"
	"time"

	"google.golang.org/grpc"
	pb "pilot/api/proto"
)

var (
	ErrConsolePending = errors.New("Il canale della console non è ancora pronto. Attendi la riconnessione dell’agent e riprova.")
	ErrConsoleBusy    = errors.New("Console già in uso su questo host.")
)

type consoleRegistry struct {
	sync.Mutex
	slots map[int64]*consoleSlot
}
type consoleSlot struct {
	open chan *Terminal
	busy bool
}
type Terminal struct {
	Input  chan *pb.TerminalInput
	Output chan *pb.TerminalOutput
	Done   chan struct{}
	ctx    context.Context
}

// A browser owns a single RPC until disconnect. Never reuse that RPC for a
// second browser, including when the same administrator immediately reconnects.
func (h *Hub) OpenConsole(ctx context.Context, host int64) (*Terminal, error) {
	h.consoles.Lock()
	defer h.consoles.Unlock()
	slot := h.consoles.slots[host]
	if slot == nil {
		return nil, ErrConsolePending
	}
	if slot.busy {
		return nil, ErrConsoleBusy
	}
	slot.busy = true
	t := &Terminal{make(chan *pb.TerminalInput), make(chan *pb.TerminalOutput), make(chan struct{}), ctx}
	slot.open <- t
	return t, nil
}

func (h *Hub) Console(stream grpc.BidiStreamingServer[pb.TerminalOutput, pb.TerminalInput]) error {
	ctx := stream.Context()
	leaf := certificate(ctx)
	if leaf == nil {
		return denied
	}
	ctx, release := h.streams.watch(ctx, leaf.Subject.CommonName)
	defer release()
	hash := sha256.Sum256(leaf.Raw)
	var host int64
	if h.db.QueryRowContext(ctx, "SELECT host_id FROM agents WHERE id=$1 AND certificate_hash=$2", leaf.Subject.CommonName, hash[:]).Scan(&host) != nil {
		return denied
	}
	slot := &consoleSlot{open: make(chan *Terminal, 1)}
	h.consoles.Lock()
	if h.consoles.slots == nil {
		h.consoles.slots = map[int64]*consoleSlot{}
	}
	if h.consoles.slots[host] != nil {
		h.consoles.Unlock()
		return ErrConsoleBusy
	}
	h.consoles.slots[host] = slot
	h.consoles.Unlock()
	defer func() {
		h.consoles.Lock()
		delete(h.consoles.slots, host)
		select {
		case waiting := <-slot.open:
			close(waiting.Done)
		default:
		}
		h.consoles.Unlock()
	}()
	expiration := time.NewTimer(time.Until(leaf.NotAfter))
	defer expiration.Stop()
	var term *Terminal
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-expiration.C:
		return denied
	case term = <-slot.open:
	}
	defer close(term.Done)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		for {
			out, err := stream.Recv()
			if err != nil || len(out.Output) > 32768 {
				return
			}
			select {
			case term.Output <- out:
			case <-ctx.Done():
				return
			case <-term.ctx.Done():
				return
			}
		}
	}()
	for {
		select {
		case <-expiration.C:
			return denied
		case <-ctx.Done():
			return ctx.Err()
		case <-term.ctx.Done():
			return nil
		case <-ended:
			return nil
		case frame := <-term.Input:
			if err := stream.Send(frame); err != nil {
				return err
			}
		}
	}
}
