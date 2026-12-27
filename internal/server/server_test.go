package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"pilot/internal/agents"
	"pilot/internal/testdb"
)

func call(t *testing.T, h http.Handler, method, path, body, token string, want int) map[string]any {
	t.Helper()
	r := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s %s: %d, want %d", method, path, w.Code, want)
	}
	var result map[string]any
	if want != 204 {
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
	}
	return result
}

func TestInvalidRequests(t *testing.T) {
	h := Router(nil, fstest.MapFS{}, nil, nil, nil)
	call(t, h, "GET", "session", "", "", 401)
	call(t, h, "POST", "login", "{}", "", 400)
	call(t, h, "POST", "login", strings.Repeat("x", 5000), "", 400)
	call(t, h, "GET", "network/nodes", "", "", 401)
}

func TestSessions(t *testing.T) {
	db := testdb.Open(t)
	var err error
	ctx := context.Background()
	for _, password := range []string{"test-password-1", "test-password-2"} {
		if err = Bootstrap(ctx, db, password); err != nil {
			t.Fatal(err)
		}
	}
	h := Router(db, fstest.MapFS{}, nil, nil, nil)
	call(t, h, "GET", "health", "", "", 200)
	call(t, h, "POST", "login", `{"username":"admin","password":"test-password-2"}`, "", 401)
	login := func() string {
		return call(t, h, "POST", "login", `{"username":"admin","password":"test-password-1"}`, "", 200)["token"].(string)
	}
	token := login()
	call(t, h, "GET", "session", "", token, 200)
	call(t, h, "POST", "logout", "", token, 204)
	call(t, h, "GET", "session", "", token, 401)
	token = login()
	if _, err = db.Exec("UPDATE sessions SET expires_at=now()-interval '1 minute'"); err != nil {
		t.Fatal(err)
	}
	call(t, h, "GET", "session", "", token, 401)
}

func TestRemoveAgent(t *testing.T) {
	db := testdb.Open(t)
	hub, rpc, err := agents.New(db, t.TempDir()+"/ca")
	if err != nil {
		t.Fatal(err)
	}
	defer rpc.Stop()
	h := Router(db, fstest.MapFS{}, hub, nil, nil)
	if _, err = db.Exec(`INSERT INTO hosts(hostname) VALUES ('node');
 INSERT INTO agents(id,host_id,certificate_hash) SELECT 'test-agent',id,'test' FROM hosts;
 INSERT INTO users(username,password_hash) VALUES('admin','unused'),('reader','unused')`); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"admin", "reader"} {
		if _, err = db.Exec("INSERT INTO sessions(token_hash,user_id,expires_at) SELECT $1,id,now()+interval '1 hour' FROM users WHERE username=$2", codeHash(name), name); err != nil {
			t.Fatal(err)
		}
	}
	const path = "agents/test-agent"
	const update = path + "/update"
	const payload = `{"repo":"https://github.com/davide-leva/pilot"}`
	call(t, h, "POST", update, payload, "reader", 403)
	call(t, h, "POST", update, payload, "admin", 409)
	if _, err = db.Exec("UPDATE agents SET version='1.0.0',last_seen=now(),capabilities=ARRAY['agent.manual-update.v1']"); err != nil {
		t.Fatal(err)
	}
	call(t, h, "POST", update, `{"repo":"https://github.com/other/pilot"}`, "admin", 409)
	call(t, h, "POST", update, payload, "admin", 202)
	call(t, h, "POST", update, payload, "admin", 409)
	if _, err = db.Exec("UPDATE agents SET update_until=now()-interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	call(t, h, "POST", update, payload, "admin", 202)
	call(t, h, "DELETE", path, "", "", 401)
	call(t, h, "DELETE", path, "", "reader", 403)
	call(t, h, "DELETE", path, "", "admin", 204)
	call(t, h, "DELETE", path, "", "admin", 404)
}
