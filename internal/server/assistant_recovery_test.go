package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	pb "pilot/api/proto"
	"pilot/internal/agents"
	"pilot/internal/testdb"
)

type oversizedConsole struct{ lines chan string }

func (h oversizedConsole) OpenConsole(ctx context.Context, host int64) (*agents.Terminal, error) {
	term := &agents.Terminal{Input: make(chan *pb.TerminalInput), Output: make(chan *pb.TerminalOutput, 1), Done: make(chan struct{})}
	go func() {
		select {
		case <-ctx.Done():
		case in := <-term.Input:
			h.lines <- in.Shell
			out := &pb.TerminalOutput{Completed: true, Account: "test", Output: []byte("ok")}
			if in.Shell == "logs" {
				out.Output = []byte("first" + strings.Repeat("X", 18000) + "last")
				out.Truncated = true
			}
			term.Output <- out
		}
	}()
	return term, nil
}

func TestRecoverTruncatedConsole(t *testing.T) {
	db := testdb.Open(t)
	t.Setenv("PILOT_AI_MODE", "copilot")
	ctx := context.Background()
	p := principal{user: 1, view: strings.Repeat("a", 32), client: "chat", allow: adminGrants()}
	p.allow["console:session"] = []string{"*"}
	_, err := db.Exec(`INSERT INTO users(username,password_hash) VALUES('admin','unused');
 INSERT INTO hosts(hostname) VALUES('test');
 INSERT INTO agents(id,host_id,certificate_hash,capabilities,last_seen) VALUES('a',1,'a','{console.shell.v1}',now())`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO sessions(token_hash,user_id,expires_at) VALUES($1,1,now()+interval '1 hour')", p.session[:]); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow("INSERT INTO conversations(owner_id,title) VALUES(1,'test') RETURNING id").Scan(&p.conversation); err != nil {
		t.Fatal(err)
	}
	for _, provider := range []string{"openai", "ollama"} {
		t.Run(provider, func(t *testing.T) {
			h := oversizedConsole{make(chan string, 10)}
			c := &consoleRegistry{db: db, hub: h}
			p.terminal = &consoleGrant{registry: c, id: "aaaaaaaa-1111-1111-1111-111111111111", view: p.view, user: p.user, conversation: p.conversation, ctx: ctx, expires: time.Now().Add(time.Minute)}
			p.terminal.seen.Store(time.Now().UnixMilli())
			o := observer{api: api{db: db}, consoles: c}
			round := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/show" {
					fmt.Fprint(w, `{"capabilities":["tools"]}`)
					return
				}
				var input struct{ Input, Messages []object }
				if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
					t.Error(err)
					return
				}
				open := provider == "openai"
				rows, field := input.Input, "output"
				if !open {
					rows, field = input.Messages, "content"
				}
				if strings.Contains(fmt.Sprint(rows), "fake-credential") {
					t.Error("rejected command leaked into model history")
				}
				last := fmt.Sprint(rows[len(rows)-1][field])
				round++
				switch round {
				case 2:
					for _, want := range []string{"output_limit", "exit_code", "first", "last", "retries_remaining"} {
						if !strings.Contains(last, want) {
							t.Errorf("missing %s", want)
						}
					}
				case 3:
					if !strings.Contains(last, "non rieseguito") {
						t.Error("replayed tool")
					}
				case 4:
					if !strings.Contains(last, "command_length") || !strings.Contains(last, "8192") {
						t.Error("missing command limit")
					}
				case 5:
					if !strings.Contains(last, "sensitive_command") || !strings.Contains(last, "non eseguito") {
						t.Error("missing secret protection feedback")
					}
				case 6:
					if !strings.Contains(last, "invalid_command") {
						t.Error("missing validation feedback")
					}
				case 7:
					if !strings.Contains(last, "ok") {
						t.Error("missing corrected result")
					}
					if open {
						fmt.Fprint(w, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]}`)
					} else {
						fmt.Fprint(w, `{"message":{"content":"ok"}}`)
					}
					return
				}
				line := "logs"
				if round == 3 {
					line = strings.Repeat("x", commandByteLimit+1)
				}
				if round == 4 {
					line = "DB_PASSWORD=fake-credential"
				}
				if round == 5 {
					line = "invalid\x00command"
				}
				if round == 6 {
					line = "logs | tail"
				}
				args := object{"command": line, "resource": "1"}
				raw, _ := json.Marshal(args)
				if open {
					json.NewEncoder(w).Encode(object{"status": "completed", "output": []object{{"type": "function_call", "name": "host_console", "arguments": string(raw), "call_id": fmt.Sprint(round)}}})
				} else {
					json.NewEncoder(w).Encode(object{"message": object{"tool_calls": []object{{"function": object{"name": "host_console", "arguments": args}}}}})
				}
			}))
			defer srv.Close()
			reply, err := o.complete(ctx, p, "diagnosi", nil, modelClient{provider: provider, model: "test", endpoint: srv.URL, client: srv.Client(), remaining: 500000})
			if err != nil || reply.Answer != "ok" || len(reply.Sources) != 2 || !reply.Sources[0].Partial || len(h.lines) != 2 || <-h.lines != "logs" || <-h.lines != "logs | tail" {
				t.Fatal(err, reply, round)
			}
		})
	}
}

func TestBoundedRecovery(t *testing.T) {
	s := recoveryState{max: 2}
	for i := 0; i < 3; i++ {
		obs := observation{Partial: true}
		if s.feedback(modelCall{}, &obs) != (i == 2) || obs.Recovery.Remaining != 2-i {
			t.Fatal(i, obs)
		}
	}
	stream := terminalStream{active: &liveCommand{}, capturing: true, outputLimit: 10}
	for _, part := range []string{"12345", "abcdefghi", "jk", "lmnop"} {
		stream.emit([]byte(part))
	}
	if !stream.truncated || string(stream.output[:5]) != "12345" || string(stream.tail) != "lmnop" {
		t.Fatal(stream)
	}
}

func TestConsoleCommandValidation(t *testing.T) {
	for command, want := range map[string]error{
		"DB_PASSWORD=$(openssl rand -hex 32)": commandSensitive,
		"DB_PASSWORD=fake-credential":         commandSensitive,
		"   ":                                 commandInvalid,
		"invalid\x1b":                         commandInvalid,
		"cd /srv/app\n\tdocker compose config --quiet": nil,
	} {
		if got := validateConsoleCommand(command); got != want {
			t.Errorf("got %v, want %v", got, want)
		}
	}
}
