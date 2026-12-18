package server

import (
	"context"
	"encoding/json"
	pb "pilot/api/proto"
	"pilot/internal/agents"
	"pilot/internal/testdb"
	"testing"
	"time"
)

func TestAssistantConsoleBoundary(t *testing.T) {
	db := testdb.Open(t)
	t.Setenv("PILOT_AI_MODE", "copilot")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	p := principal{user: 1, client: "chat", conversation: "aaaaaaaa-1111-1111-1111-111111111111", allow: grants{"console:session": {"1"}}}
	_, err := db.Exec(`INSERT INTO users(username,password_hash) VALUES('admin','unused'); INSERT INTO hosts(hostname) VALUES('h');INSERT INTO agents(id,host_id,certificate_hash,capabilities,last_seen) VALUES('a',1,'hash','{console.assistant.v1}',now())`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("INSERT INTO sessions(token_hash,user_id,expires_at) VALUES($1,1,now()+interval '1 hour')", p.session[:])
	if err != nil {
		t.Fatal(err)
	}
	c := &consoleRegistry{db: db, active: map[string]*consoleGrant{}}
	o := observer{api: api{db: db}, consoles: c}
	args := json.RawMessage(`{"resource":"1","command":"status"}`)
	if _, err = o.read(ctx, p, "host_console", args); err != deniedRead {
		t.Fatal(err)
	}
	terminal := &agents.Terminal{Input: make(chan *pb.TerminalInput), Output: make(chan *pb.TerminalOutput), Done: make(chan struct{})}
	life, end := context.WithCancel(ctx)
	defer end()
	g := &consoleGrant{registry: c, id: "aaaaaaaa-2222-2222-2222-222222222222", conversation: p.conversation, session: p.session, user: 1, host: 1, ctx: life, cancel: end, expires: time.Now().Add(time.Minute), term: terminal}
	c.active[p.conversation] = g
	p.terminal = g
	journal := json.RawMessage(`{"resource":"1"}`)
	if _, err = o.read(ctx, p, "journal_test", journal); err != deniedRead {
		t.Fatal("missing journal delegation", err)
	}
	g.diagnostic = true
	for _, cmd := range []string{"recover", "repair", "fix-web"} {
		if _, err = o.read(ctx, p, "host_console", json.RawMessage(`{"resource":"1","command":"`+cmd+`"}`)); err == nil {
			t.Fatal("diagnostic escalation", cmd)
		}
	}
	g.diagnostic = false
	for _, tc := range []struct {
		commands []string
		codes    []string
	}{
		{[]string{"status", "verify"}, []string{"0", "0"}},
		{[]string{"status", "verify", "repair", "status", "verify"}, []string{"1", "1", "0", "0", "0"}},
	} {
		go func() {
			for i, name := range tc.commands {
				select {
				case <-ctx.Done():
					return
				case frame := <-terminal.Input:
					if string(frame.Input) != name+"\n" {
						t.Error("wrong sequence")
					}
					terminal.Output <- &pb.TerminalOutput{Output: []byte("pilot-result " + name + " " + tc.codes[i] + "\r\n")}
				}
			}
		}()
		result, e := o.read(ctx, p, "host_console", json.RawMessage(`{"resource":"1","command":"recover"}`))
		if e != nil || result.Items[0]["exit_code"] != 0 {
			t.Fatal(e, result)
		}
	}
	g.journal = true
	if _, err = o.read(ctx, p, "journal_test", json.RawMessage(`{"resource":"2"}`)); err != deniedRead {
		t.Fatal("cross-host journal", err)
	}
	if _, err = o.read(ctx, p, "journal_test", json.RawMessage(`{"resource":"1","text":"custom"}`)); err != badRead {
		t.Fatal("untrusted journal text", err)
	}
	go func() {
		select {
		case frame := <-terminal.Input:
			if string(frame.Input) != "journal-test\n" {
				t.Error("wrong journal command")
			}
			select {
			case terminal.Output <- &pb.TerminalOutput{Output: []byte("pilot-result journal-test 0\r\n")}:
			case <-ctx.Done():
			}
		case <-ctx.Done():
		}
	}()
	reply, err := o.consoleRequest(ctx, p, []string{"journal-test"})
	if err != nil || len(reply.Sources) != 1 || reply.Sources[0].Tool != "journal_test" {
		t.Fatal(reply, err)
	}
	for _, change := range []func(*principal){func(x *principal) { x.user++ }, func(x *principal) { x.session[0]++ }, func(x *principal) { x.client = "mcp/x" }, func(x *principal) { x.conversation = "aaaaaaaa-3333-3333-3333-333333333333" }} {
		other := p
		change(&other)
		if c.lookup(other) != nil || len(other.tools()) != 0 {
			t.Fatal("cross-session access")
		}
	}
	for _, raw := range []string{`{"resource":"2","command":"status"}`, `{"resource":"1","command":"arbitrary"}`} {
		if _, err = o.read(ctx, p, "host_console", json.RawMessage(raw)); err == nil {
			t.Fatal(raw)
		}
	}
	go func() {
		select {
		case <-terminal.Input:
			g.close("revoked")
		case <-ctx.Done():
		}
	}()
	if _, err = o.read(ctx, p, "host_console", args); err != deniedRead {
		t.Fatal(err)
	}
	if c.lookup(p) != nil || life.Err() == nil {
		t.Fatal("revocation failed")
	}
	expired, stop := context.WithTimeout(ctx, 10*time.Millisecond)
	defer stop()
	g2 := &consoleGrant{registry: c, id: g.id, conversation: p.conversation, user: 1, host: 1, ctx: expired, cancel: stop, term: terminal, expires: time.Now().Add(10 * time.Millisecond)}
	c.active[p.conversation] = g2
	g2.watch()
	if c.lookup(p) != nil || len(c.active) != 0 {
		t.Fatal("expired grant")
	}
}

func TestAssistantConsoleRequest(t *testing.T) {
	db := testdb.Open(t)
	t.Setenv("PILOT_AI_MODE", "copilot")
	t.Setenv("PILOT_AI_PROVIDER", "openai")
	_, err := db.Exec(`INSERT INTO hosts(hostname) VALUES('pilot-console-lab'),('offline'),('ordinary');
 INSERT INTO agents(id,host_id,certificate_hash,capabilities,last_seen) VALUES
 ('a',1,'a','{console.assistant.v1}',now()),('b',2,'b','{console.assistant.v1}',now()-interval '10 minutes'),('c',3,'c','{}',now())`)
	if err != nil {
		t.Fatal(err)
	}
	o := observer{api: api{db: db}}
	p := principal{client: "chat", user: 1}
	for _, tc := range []struct {
		q      string
		review bool
	}{
		{"/console pilot-console-lab", true}, {"/console 1", true}, {"/console unknown", false}, {"/console offline", false}, {"/console ordinary", false}, {"/console status", false}, {"/console repair", false}, {"/console echo hello", false}, {"/console", false},
	} {
		reply, err := o.respond(context.Background(), p, tc.q, nil)
		if err != nil || reply.Answer == "" || (reply.ConsoleReview != nil) != tc.review || tc.review && reply.ConsoleReview.Host != 1 {
			t.Fatalf("%s: %+v %v", tc.q, reply, err)
		}
	}
	t.Setenv("PILOT_AI_MODE", "observer")
	reply, err := o.respond(context.Background(), p, "/console pilot-console-lab", nil)
	if err != nil || reply.ConsoleReview != nil {
		t.Fatal(reply, err)
	}
}

func TestAssistantConsoleView(t *testing.T) {
	p := principal{client: "chat", user: 1, conversation: "thread", view: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	g := &consoleGrant{view: p.view, conversation: p.conversation, user: p.user, ctx: context.Background(), expires: time.Now().Add(time.Hour)}
	g.seen.Store(time.Now().UnixMilli())
	if !g.matches(p) {
		t.Fatal("open chat denied")
	}
	other := p
	other.view = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if g.matches(other) {
		t.Fatal("another tab reused the grant")
	}
	other.view = ""
	if g.matches(other) {
		t.Fatal("missing tab reused the grant")
	}
	g.seen.Store(time.Now().Add(-chatGrace - time.Second).UnixMilli())
	if g.matches(p) {
		t.Fatal("lost chat still allowed")
	}
}
