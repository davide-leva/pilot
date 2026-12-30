package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"pilot/internal/catalog"
	"pilot/internal/operations"
	"pilot/internal/secrets"
	"pilot/internal/testdb"
)

func TestChatDNSCreate(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(Bootstrap(ctx, db, "test-password-3"))
	vault, err := secrets.Open(ctx, db, filepath.Join(t.TempDir(), "key"))
	must(err)
	t.Setenv("PILOT_PROVIDER_WRITES", "0")
	t.Setenv("PILOT_STATIC_WRITES", "1")
	t.Setenv("PILOT_AI_ENABLED", "1")
	t.Setenv("PILOT_AI_MODE", "copilot")
	engine, err := operations.New(ctx, db)
	must(err)
	h := Router(db, fstest.MapFS{}, nil, engine, vault)
	token := call(t, h, "POST", "login", `{"username":"admin","password":"test-password-3"}`, "", 200)["token"].(string)
	ref, err := vault.Apply(ctx, 1, "", "create", secrets.Change{Ref: "secret://dc1/test", Value: "TEST_ONLY"})
	must(err)
	zone := strings.Repeat("a", 32)
	_, err = db.Exec(`INSERT INTO providers(kind,endpoint,zone,zone_id,revision,secret_id,healthy,checked_at) VALUES('cloudflare',$1,'avel.space',$2,'one',$3,true,now())`, catalog.Cloudflare, zone, ref)
	must(err)
	o := observer{api: api{db: db}, vault: vault, engine: engine}
	p := principal{lang: "it", user: 1, client: "chat", allow: adminGrants(), view: strings.Repeat("a", 32)}
	must(db.QueryRow("INSERT INTO conversations(owner_id,title) VALUES(1,'test') RETURNING id").Scan(&p.conversation))
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	records := []object{}
	http.DefaultTransport = zoneTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme+"://"+r.URL.Host+r.URL.Path != catalog.Cloudflare+"/zones/"+zone+"/dns_records" || r.Header.Get("Authorization") != "Bearer TEST_ONLY" {
			t.Fatal("unexpected endpoint")
		}
		var body []byte
		switch r.Method {
		case "GET":
			body, _ = json.Marshal(object{"success": true, "result": records, "result_info": object{"page": 1, "total_count": len(records), "total_pages": 1}})
		case "POST":
			var entry object
			must(json.NewDecoder(r.Body).Decode(&entry))
			if entry["type"] != "A" || entry["content"] != "10.0.5.101" || entry["proxied"] != false || entry["ttl"] != float64(1) {
				t.Fatal(entry)
			}
			entry["id"] = fmt.Sprintf("%032x", len(records)+1)
			records = append(records, entry)
			body = []byte(`{"success":true}`)
		default:
			t.Fatal(r.Method)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})
	plan := func(name string) (observation, error) {
		args := json.RawMessage(fmt.Sprintf(`{"resource":%q,"record_type":"A","value":"10.0.5.101","ttl":1,"proxied":false}`, name))
		return o.read(ctx, p, "dns_create_plan", args)
	}
	const name = "thu.avel.space"
	if _, err = plan(name); err != deniedRead {
		t.Fatal(err)
	}
	p.allow["dns:plan"] = []string{"*"}
	blocked, err := plan("outside.example")
	must(err)
	if blocked.Items[0]["state"] != "blocked" {
		t.Fatal(blocked)
	}
	prepare := func(name string) chatReply {
		obs, err := plan(name)
		must(err)
		var reply chatReply
		reply.cite(obs)
		if reply.Sources[0].Plan == "" {
			t.Fatal(obs)
		}
		snapshot, err := o.planSnapshot(ctx, p)
		must(err)
		if !strings.Contains(string(snapshot), "10.0.5.101") {
			t.Fatal(string(snapshot))
		}
		return reply
	}
	reject := prepare(name).Sources[0].Plan
	call(t, h, "POST", "operations/reviews/"+reject+"/cancel", "{}", token, 200)
	confirm := func(id string, code int) {
		call(t, h, "POST", "reconcile/resources/confirm", fmt.Sprintf(`{"id":%q}`, id), token, code)
	}
	confirm(reject, 409)
	id := prepare(name).Sources[0].Plan
	if len(records) != 0 {
		t.Fatal("premature write")
	}
	confirm(id, 200)
	confirm(id, 409)
	blocked, err = plan(name)
	must(err)
	if blocked.Items[0]["state"] != "blocked" || len(records) != 1 || records[0]["name"] != name {
		t.Fatal(blocked)
	}
	_, err = db.Exec("INSERT INTO sessions(token_hash,user_id,expires_at) VALUES($1,1,now()+interval '1 hour')", p.session[:])
	must(err)
	p.allow["console:session"] = []string{"*"}
	p.terminal = &consoleGrant{registry: &consoleRegistry{db: db}, view: p.view, user: p.user, conversation: p.conversation, ctx: ctx, expires: time.Now().Add(time.Minute)}
	p.terminal.seen.Store(time.Now().UnixMilli())
	reply := prepare("other.avel.space")
	o.finishProposal(ctx, p, &reply)
	if !reply.Sources[0].Automatic || len(records) != 2 || !strings.Contains(reply.Answer, "verificato") {
		t.Fatal(reply)
	}

	// A verified creation must go back to the model before it can request
	// the next step. Use a separate transport from the fake DNS provider.
	round := 0
	client := &http.Client{Transport: zoneTransport(func(req *http.Request) (*http.Response, error) {
		round++
		body, err := io.ReadAll(req.Body)
		must(err)
		output := `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"DNS verificato."}]}]}`
		if round == 1 {
			args := `{"resource":"images.avel.space","record_type":"A","value":"10.0.5.101","ttl":1,"proxied":false}`
			output = fmt.Sprintf(`{"status":"completed","output":[{"type":"function_call","name":"dns_create_plan","call_id":"dns1","arguments":%q}]}`, args)
		} else if !strings.Contains(string(body), "verified") || !strings.Contains(string(body), "function_call_output") || len(records) != 3 {
			t.Fatal("missing verified DNS result")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(output))}, nil
	})}
	reply, err = o.complete(ctx, p, "Crea il record DNS per images.avel.space e verifica", nil, modelClient{provider: "openai", model: "test", endpoint: "https://model.invalid", client: client, remaining: 500000})
	must(err)
	if round != 2 || reply.Answer != "DNS verificato." || len(reply.Sources) != 1 || !reply.Sources[0].Automatic {
		t.Fatal(round, reply)
	}
	partial, err := chatLanguage("it").limitReply(reply, modelFailed)
	must(err)
	if !strings.Contains(partial.Answer, "images.avel.space") || !strings.Contains(partial.Answer, "interrotta") {
		t.Fatal(partial)
	}
}
