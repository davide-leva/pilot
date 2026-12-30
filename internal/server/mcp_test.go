package server

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"pilot/internal/testdb"
)

func TestMCP(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	if err := Bootstrap(ctx, db, "test-password"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO hosts(hostname) VALUES('visible'),('hidden');
 INSERT INTO agents(id,host_id,certificate_hash,last_seen) VALUES('a',1,'a',now()),('b',2,'b',now());
 INSERT INTO host_samples(host_id,collected_at,address,metrics) VALUES(1,now()-interval '2 minutes','10.0.0.1','{"password":"CANARY"}')`); err != nil {
		t.Fatal(err)
	}
	const origin = "https://pilot.example"
	const issuer = "https://identity.example"
	const endpoint = origin + "/mcp"
	t.Setenv("PILOT_MCP_ENABLED", "0")
	disabled := Router(db, fstest.MapFS{}, nil, nil, nil)
	w := httptest.NewRecorder()
	disabled.ServeHTTP(w, httptest.NewRequest("POST", endpoint, nil))
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	t.Setenv("PILOT_MCP_PUBLIC_KEY", base64.StdEncoding.EncodeToString(der))
	t.Setenv("PILOT_MCP_ENABLED", "1")
	t.Setenv("PILOT_MCP_ORIGIN", origin)
	t.Setenv("PILOT_MCP_ISSUER", issuer)
	t.Setenv("PILOT_MCP_CLIENTS", `[{"client_id":"test","sub":"one","username":"admin","resources":{"hosts:read":["1"],"docker:read":["1"],"docker:plan":["1"]}}]`)
	h := Router(db, fstest.MapFS{}, nil, nil, nil)
	issue := func(changes object) string {
		now := time.Now().Unix()
		claims := object{"iss": issuer, "aud": endpoint, "client_id": "test", "sub": "one", "iat": now - 100, "exp": now + 120, "scope": "hosts:read services:read"}
		for k, v := range changes {
			claims[k] = v
		}
		enc := base64.RawURLEncoding.EncodeToString
		data, _ := json.Marshal(claims)
		token := enc([]byte(`{"alg":"RS256","typ":"at+jwt"}`)) + "." + enc(data)
		sum := sha256.Sum256([]byte(token))
		sig, e := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
		if e != nil {
			t.Fatal(e)
		}
		return token + "." + enc(sig)
	}
	invoke := func(token, body, from string, status int) string {
		t.Helper()
		r := httptest.NewRequest("POST", endpoint, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Origin", from)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || status == 401 && !strings.Contains(w.Header().Get("WWW-Authenticate"), "resource_metadata") {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	for _, change := range []object{{"iss": "other"}, {"exp": 1}, {"nbf": time.Now().Unix() + 120}, {"aud": "other"}} {
		invoke(issue(change), "{}", origin, 401)
	}
	for _, change := range []object{{"client_id": "other"}, {"sub": "other"}, {"scope": "write"}} {
		invoke(issue(change), "{}", origin, 403)
	}
	token := issue(nil)
	invoke(token+"x", "{}", origin, 401)
	invoke(token, "{}", "https://other.example", 403)
	if !strings.Contains(invoke(token, `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`, origin, 200), "pilot-observer") {
		t.Fatal("initialize")
	}
	invoke(token, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, origin, 202)
	list := invoke(token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, origin, 200)
	if !strings.Contains(list, `"name":"search"`) || !strings.Contains(list, `"name":"execute"`) || strings.Contains(list, `"name":"host_status"`) {
		t.Fatal(list)
	}
	search := `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"search","arguments":{"code":"() => tools.map(t=>t.name)"}}}`
	list = invoke(token, search, origin, 200)
	if !strings.Contains(list, "host_status") || strings.Contains(list, "docker_status") || strings.Contains(list, "service_diagnose") {
		t.Fatal(list)
	}
	if strings.Contains(list, "stack_plan") {
		t.Fatal("planner exposed to Observer")
	}
	planner := issue(object{"scope": "docker:read docker:plan"})
	tools := invoke(planner, `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`, origin, 200)
	if !strings.Contains(invoke(planner, search, origin, 200), "stack_plan") || !strings.Contains(tools, `"readOnlyHint":false`) || strings.Contains(tools, "confirm") || strings.Contains(tools, "host_console") {
		t.Fatal(tools)
	}
	blocked := invoke(planner, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"execute","arguments":{"code":"() => pilot.stack_plan({resource:'2',action:'docker.restart',container:'',stack:'app'})"}}}`, origin, 200)
	if !strings.Contains(blocked, "-32602") {
		t.Fatal(blocked)
	}
	run := func(name, id string) string {
		return invoke(token, fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"execute","arguments":{"code":"async () => await pilot.%s({resource:'%s'})"}}}`, name, id), origin, 200)
	}
	for _, v := range []string{run("host_status", "2"), run("docker_status", "1"), run("console", "1")} {
		if !strings.Contains(v, "-32602") {
			t.Fatal(v)
		}
	}
	body := run("host_status", "")
	if strings.Contains(body, "hidden") || strings.Contains(body, "CANARY") || !strings.Contains(body, "visible") {
		t.Fatal(body)
	}
	var res struct {
		Result struct{ StructuredContent observation }
	}
	if json.Unmarshal([]byte(body), &res) != nil || len(res.Result.StructuredContent.Items) != 1 {
		t.Fatal(body)
	}
	chat, err := (observer{api: api{db: db}}).guidedRead(ctx, principal{user: 1, client: "chat", allow: grants{"hosts:read": {"1"}}}, "host")
	got, _ := json.Marshal(res.Result.StructuredContent.Items)
	want, _ := json.Marshal(chat.Items)
	if err != nil || string(want) != string(got) || chat.Items[0]["stale"] != true {
		t.Fatal(err, string(got), string(want))
	}
}
