package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	pb "pilot/api/proto"
	"pilot/internal/agents"
	"pilot/internal/testdb"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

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

func TestAssistantConsoleBoundary(t *testing.T) {
	db := testdb.Open(t)
	t.Setenv("PILOT_AI_MODE", "copilot")
	t.Setenv("PILOT_AI_ENABLED", "1")
	t.Setenv("PILOT_AI_PROVIDER", "guided")
	if err := Bootstrap(context.Background(), db, "test-password"); err != nil {
		t.Fatal(err)
	}
	h := Router(db, fstest.MapFS{}, &agents.Hub{}, nil, nil)
	token := call(t, h, "POST", "login", `{"username":"admin","password":"test-password"}`, "", 200)["token"].(string)
	post := func(path, body, view string, want int) map[string]any {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/assistant/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Pilot-Chat", view)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d %s", path, w.Code, want, w.Body.String())
		}
		var data map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	view := strings.Repeat("a", 32)
	reply := post("messages", `{"message":"/console 1 id"}`, view, 200)
	if reply["permission"].(map[string]any)["level"] != "full" {
		t.Fatal(reply)
	}
	id := reply["conversation_id"].(string)
	path := "conversations/" + id + "/console"
	full := `{"conversation_id":"` + id + `","message":"/console","mode":"full"}`
	post("messages", full, view, 403)
	post(path, `{"full":true,"host":1}`, view, 403)
	grant := post(path, `{"full":true}`, view, 200)
	post("messages", full, strings.Repeat("b", 32), 403)
	post("messages", full, view, 200)
	renew := `{"renew":"` + grant["id"].(string) + `"}`
	post(path, renew, view, 200)
	post(path, strings.Replace(renew, "renew", "revoke", 1), view, 200)
	post("messages", full, view, 403)
	post(path, renew, view, 409)
}

type testConsoleHub struct{ hosts []int64 }

func (h *testConsoleHub) OpenConsole(ctx context.Context, host int64) (*agents.Terminal, error) {
	h.hosts = append(h.hosts, host)
	term := &agents.Terminal{Input: make(chan *pb.TerminalInput), Output: make(chan *pb.TerminalOutput, 1), Done: make(chan struct{})}
	go func() {
		select {
		case <-ctx.Done():
			return
		case in := <-term.Input:
			term.Output <- &pb.TerminalOutput{Completed: in.Assistant && in.Shell == "id -un", Account: "pilot-ai", Output: []byte("pilot-ai")}
		}
	}()
	return term, nil
}

func TestAssistantConsoleAllHosts(t *testing.T) {
	db := testdb.Open(t)
	t.Setenv("PILOT_AI_MODE", "copilot")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := principal{client: "chat", user: 1, view: strings.Repeat("a", 32), allow: adminGrants()}
	p.allow["console:session"] = []string{"*"}
	_, err := db.Exec(`INSERT INTO users(username,password_hash) VALUES('admin','unused');
 INSERT INTO hosts(hostname) VALUES('one'),('two'),('disabled');
 INSERT INTO agents(id,host_id,certificate_hash,capabilities,last_seen) VALUES('a',1,'a','{console.shell.v1}',now()),('b',2,'b','{console.shell.v1}',now()),('c',3,'c','{console.assistant.v1}',now())`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO sessions(token_hash,user_id,expires_at) VALUES($1,1,now()+interval '1 hour')", p.session[:]); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow("INSERT INTO conversations(owner_id,title) VALUES(1,'test') RETURNING id").Scan(&p.conversation); err != nil {
		t.Fatal(err)
	}
	h := &testConsoleHub{}
	c := &consoleRegistry{db: db, hub: h, active: map[string]*consoleGrant{}}
	g := &consoleGrant{registry: c, id: "aaaaaaaa-1111-1111-1111-111111111111", view: p.view, user: p.user, conversation: p.conversation, ctx: ctx, cancel: cancel, expires: time.Now().Add(time.Hour)}
	c.active[p.conversation] = g
	g.seen.Store(time.Now().UnixMilli())
	p.terminal = g
	o := observer{api: api{db: db}, consoles: c}
	for _, key := range []string{"1", "2", "3"} {
		result, err := o.read(ctx, p, "host_console", json.RawMessage(`{"resource":"`+key+`","command":"id -un"}`))
		if key == "3" {
			if err != missingRead {
				t.Fatal("disabled host", err)
			}
			continue
		}
		if err != nil || len(result.Items) != 1 || result.Items[0]["output"] != "pilot-ai" {
			t.Fatal(result, err)
		}
	}
	if len(h.hosts) != 2 || h.hosts[0] != 1 || h.hosts[1] != 2 {
		t.Fatal(h.hosts)
	}
	t.Run("model uses active shell without a plan", func(t *testing.T) {
		p.allow["docker:plan"] = []string{"*"}
		model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Instructions string
				Input        []object
				Tools        []object
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				return
			}
			if !strings.Contains(body.Instructions, "La console non richiede un piano Operations") || strings.Contains(body.Instructions, "prepara un solo piano") {
				t.Error("wrong permission instructions")
			}
			var hasConsole bool
			for _, tool := range body.Tools {
				if tool["name"] == "host_console" {
					hasConsole = true
				}
			}
			if !hasConsole {
				t.Error("missing console tool")
			}
			if last := body.Input[len(body.Input)-1]; last["type"] == "function_call_output" {
				if !strings.Contains(fmt.Sprint(last["output"]), "pilot-ai") {
					t.Error("missing command result")
				}
				fmt.Fprint(w, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"Account pilot-ai."}]}]}`)
				return
			}
			fmt.Fprint(w, `{"status":"completed","output":[{"type":"function_call","name":"host_console","call_id":"c","arguments":"{\"resource\":\"2\",\"command\":\"id -un\"}"}]}`)
		}))
		defer model.Close()
		reply, err := o.complete(ctx, p, "Verifica l’account Linux sull’host 2", []chatTurn{{Question: "Puoi procedere?", Answer: "Non c’è un piano."}}, modelClient{provider: "openai", endpoint: model.URL, model: "test", client: model.Client(), remaining: 100000})
		if err != nil || len(reply.Sources) != 1 || reply.Sources[0].Plan != "" || reply.Sources[0].Console == nil || reply.Sources[0].Console.Host != "2" || reply.Sources[0].Console.Account != "pilot-ai" || reply.Sources[0].Console.ExitCode != 0 || len(h.hosts) != 3 {
			t.Fatal(reply, err)
		}
	})
	for _, change := range []func(*principal){func(x *principal) { x.user++ }, func(x *principal) { x.session[0]++ }, func(x *principal) { x.client = "mcp" }, func(x *principal) { x.conversation = "other" }} {
		other := p
		change(&other)
		if c.lookup(other) != nil {
			t.Fatal("scope leak")
		}
	}
	shellCtx, stop := context.WithCancel(ctx)
	defer stop()
	g.shells = map[int64]*sharedPTY{1: {ctx: shellCtx, cancel: stop}}
	g.seen.Store(time.Now().Add(-chatGrace - time.Second).UnixMilli())
	other := p
	other.view = strings.Repeat("b", 32)
	if g.valid(p) || g.renew(other, g.id) || g.renew(p, "other") {
		t.Fatal("idle grant reused without matching renewal")
	}
	if !g.renew(p, g.id) || !g.valid(p) || shellCtx.Err() == nil || len(g.shells) != 0 {
		t.Fatal("expected permission without live shell")
	}
	g.close("revoked")
	if g.renew(p, g.id) {
		t.Fatal("revoked grant resumed")
	}
	if c.lookup(p) != nil || ctx.Err() == nil {
		t.Fatal("revocation failed")
	}
}
