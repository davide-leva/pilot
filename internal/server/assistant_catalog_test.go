package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"pilot/internal/secrets"
	"pilot/internal/testdb"
)

func TestChatCatalog(t *testing.T) {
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
	const endpoint = "https://npm.example.test"
	t.Setenv("PILOT_NPM_URL", endpoint)
	t.Setenv("PILOT_STATIC_WRITES", "1")
	t.Setenv("PILOT_AI_ENABLED", "1")
	t.Setenv("PILOT_AI_MODE", "copilot")
	ref, err := vault.Apply(ctx, 1, "", "create", secrets.Change{Ref: "secret://lab/test", Value: "TEST_ONLY"})
	must(err)
	_, err = db.Exec(`INSERT INTO providers(kind,endpoint,zone,revision,secret_id,healthy,checked_at) VALUES('npm',$1,'','one',$2,true,now())`, endpoint, ref)
	must(err)
	o := observer{api: api{db: db}, vault: vault}
	p := principal{user: 1, client: "chat", allow: adminGrants()}
	must(db.QueryRow("INSERT INTO conversations(owner_id,title) VALUES(1,'test') RETURNING id").Scan(&p.conversation))
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	writes := 0
	hosts := []object{}
	http.DefaultTransport = zoneTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "npm.example.test" || r.Header.Get("Authorization") != "Bearer TEST_ONLY" {
			t.Fatal("unexpected endpoint")
		}
		var body any = []object{}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/nginx/proxy-hosts":
			body = hosts
		case "GET /api/nginx/certificates", "GET /api/nginx/redirection-hosts", "GET /api/nginx/streams":
		case "GET /api/nginx/proxy-hosts/1":
			body = hosts[0]
		case "POST /api/nginx/proxy-hosts":
			var entry object
			must(json.NewDecoder(r.Body).Decode(&entry))
			if entry["forward_host"] != "app" || entry["forward_port"] != float64(8080) {
				t.Fatal(entry)
			}
			entry["id"] = 1
			entry["enabled"] = true
			hosts = append(hosts, entry)
			writes++
			body = entry
		case "DELETE /api/nginx/proxy-hosts/1":
			hosts = []object{}
			writes++
		default:
			t.Fatal(r.Method, r.URL.Path)
		}
		data, _ := json.Marshal(body)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})
	create := json.RawMessage(`{"resource":"site.test","upstream":"http://app:8080","tls":false,"websocket":true}`)
	if _, err = o.read(ctx, p, "proxy_create_plan", create); err != deniedRead {
		t.Fatal(err)
	}
	p.allow["proxy:plan"] = []string{"*"}
	apply := func(obs observation) {
		t.Helper()
		if len(obs.Items) != 1 || obs.Items[0]["state"] != "planned" {
			t.Fatal(obs)
		}
		id := obs.Items[0]["resource"].(string)
		var state string
		query := "SELECT state FROM assistant_review_status WHERE id=$1"
		must(db.QueryRow(query, id).Scan(&state))
		if state != "planned" {
			t.Fatal(state)
		}
		_, status, msg := o.runResource(ctx, vault, 1, resourceRequest{ID: id}, nil)
		if status != 200 {
			t.Fatal(status, msg)
		}
		must(db.QueryRow(query, id).Scan(&state))
		if state != "verified" {
			t.Fatal(state)
		}
	}
	proposal, err := o.read(ctx, p, "proxy_create_plan", create)
	must(err)
	if writes != 0 {
		t.Fatal(writes)
	}
	apply(proposal)
	blocked, err := o.read(ctx, p, "proxy_delete_plan", json.RawMessage(`{"resource":"other.test","provider_key":"1/site.test"}`))
	must(err)
	if blocked.Items[0]["state"] != "blocked" || writes != 1 {
		t.Fatal(blocked)
	}
	deletion, err := o.read(ctx, p, "proxy_delete_plan", json.RawMessage(`{"resource":"site.test","provider_key":"1/site.test"}`))
	must(err)
	apply(deletion)
	if writes != 2 || len(hosts) != 0 {
		t.Fatal(writes)
	}
}
