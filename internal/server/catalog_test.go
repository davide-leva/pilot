package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"pilot/internal/catalog"
	"pilot/internal/secrets"
	"pilot/internal/testdb"
)

func TestCatalog(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	check(Bootstrap(ctx, db, "test-password-3"))
	vault, err := secrets.Open(ctx, db, filepath.Join(t.TempDir(), "key"))
	check(err)
	var offline, changed atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer TEST_ONLY" || r.Method != "GET" {
			t.Error("invalid provider auth")
		}
		if offline.Load() {
			w.WriteHeader(503)
			return
		}
		switch r.URL.Path {
		case "/api/nginx/proxy-hosts":
			fmt.Fprint(w, `[{"id":7,"domain_names":["app.example","alias.example"],"enabled":true,"forward_scheme":"http","forward_host":"::1","forward_port":3000,"certificate_id":2,"advanced_config":"PRIVATE"}]`)
		case "/api/nginx/streams", "/api/nginx/redirection-hosts":
			fmt.Fprint(w, "[]")
		case "/api/nginx/certificates":
			year := 2030
			if changed.Load() {
				year++
			}
			fmt.Fprintf(w, `[{"id":2,"domain_names":["app.example"],"expires_on":"%d-10-10 14:30:00","meta":{"secret":"PRIVATE"}}]`, year)
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	t.Setenv("PILOT_NPM_URL", srv.URL)
	t.Setenv("PILOT_PROVIDER_WRITES", "0")
	h := Router(db, fstest.MapFS{}, nil, nil, vault)
	token := call(t, h, "POST", "login", `{"username":"admin","password":"test-password-3"}`, "", 200)["token"].(string)
	list := func(path string) []map[string]any {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/"+path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || strings.Contains(w.Body.String(), "PRIVATE") || strings.Contains(w.Body.String(), "TEST_ONLY") {
			t.Fatalf("%s: %d", path, w.Code)
		}
		var rows []map[string]any
		check(json.Unmarshal(w.Body.Bytes(), &rows))
		return rows
	}
	call(t, h, "GET", "services", "", "", 401)
	if list("providers")[1]["status"] != "unconfigured" {
		t.Fatal("missing initial state")
	}
	for _, provider := range list("providers") {
		if provider["writable"] != true || provider["service_writable"] != false {
			t.Fatal("static and service write permissions must be independent")
		}
	}
	id := strings.Repeat("a", 64)
	_, err = db.Exec(`INSERT INTO hosts(hostname) VALUES('host'); INSERT INTO agents(id,host_id,certificate_hash,last_seen) VALUES('agent',1,'hash',now())`)
	check(err)
	_, err = db.Exec(`INSERT INTO docker_environments(host_id,local_id,available,collected_at,containers) VALUES(1,'local',true,now(),$1)`, fmt.Sprintf(`[{"id":"%s","names":["/app"],"state":"running","labels":{"com.docker.compose.project":"web","com.docker.compose.service":"app"}}]`, id))
	check(err)
	service := fmt.Sprintf(`{"name":"App","domain":"APP.example","upstream":"http://[::1]:3000","docker_env_id":1,"docker_container_id":"%s"}`, id)
	call(t, h, "POST", "services", service, token, 200)
	call(t, h, "POST", "services", service, token, 409)
	call(t, h, "POST", "services", `{"name":"Remote","domain":"web.example","upstream":"https://up.example"}`, token, 200)
	call(t, h, "POST", "services", `{"name":"Bad","domain":"bad.example","upstream":"http://a:b@host"}`, token, 400)
	if list("services")[0]["container_state"] != "running" {
		t.Fatal("docker service")
	}
	_, err = db.Exec(`UPDATE docker_environments SET containers=jsonb_set(containers,'{0,id}',to_jsonb($1::text))`, strings.Repeat("b", 64))
	check(err)
	if list("services")[0]["docker_container_id"] == id {
		t.Fatal("lost association after recreation")
	}
	secret, err := vault.Apply(ctx, 1, "", "create", secrets.Change{Ref: "secret://npm/api", Value: "TEST_ONLY"})
	check(err)
	call(t, h, "PUT", "providers/npm", fmt.Sprintf(`{"secret_id":"%s"}`, secret), token, 200)
	call(t, h, "POST", "providers/npm/sync", "{}", token, 200)
	if list("providers")[1]["status"] != "ready" || len(list("resources/certs")) != 1 {
		t.Fatal("provider unavailable")
	}
	routes := list("resources/routes")
	if len(routes) != 2 || routes[0]["type"] != "external" || routes[0]["upstream"] != "http://[::1]:3000" {
		t.Fatal(routes)
	}
	bind := func(key, kind string, id int, want int) {
		call(t, h, "PUT", "resources/routes/binding", fmt.Sprintf(`{"key":%q,"revision":%q,"type":%q,"service_id":%d}`, key, routes[0]["revision"], kind, id), token, want)
	}
	bind("7/alias.example", "managed", 1, 404)
	bind("7/app.example", "managed", 1, 404)
	bind("7/alias.example", "static", 0, 404)
	_, err = db.Exec(`INSERT INTO resource_bindings(provider,kind,resource,service_id,desired)
 SELECT kind,'routes',r->>'key',CASE WHEN r->>'domain'='app.example' THEN 1 END,r FROM providers CROSS JOIN jsonb_array_elements(snapshot->'routes') r WHERE kind='npm'`)
	check(err)
	routes = list("resources/routes")
	if routes[0]["type"] != "managed" || routes[1]["type"] != "static" {
		t.Fatal(routes)
	}
	for _, row := range []struct{ kind, key, action string }{
		{"routes", "7/app.example", "delete"}, {"certs", "2/app.example", "renew"}, {"certs", "2/app.example", "delete"},
	} {
		call(t, h, "POST", "reconcile/resources/plan", fmt.Sprintf(`{"revision":%q,"kind":%q,"action":%q,"item":{"key":%q}}`, routes[0]["revision"], row.kind, row.action, row.key), token, 409)
	}
	call(t, h, "POST", "reconcile/plan", fmt.Sprintf(`{"revision":%q,"kind":"routes","key":"7/app.example"}`, routes[0]["revision"]), token, 403)
	call(t, h, "GET", "reconcile", "", "", 401)
	report := list("reconcile")[0]
	items := report["items"].([]any)
	if len(items) != 2 {
		t.Fatal(report)
	}
	edit := func(i int, value string, status int) {
		row := items[i].(map[string]any)
		prev := row["desired"].(map[string]any)
		body, _ := json.Marshal(map[string]any{"kind": "routes", "key": prev["key"], "revision": report["revision"], "previous": prev, "value": value})
		call(t, h, "PUT", "reconcile/static", string(body), token, status)
	}
	edit(1, "http://other.test", 409)
	edit(0, "http://user:pass@bad.test", 400)
	edit(0, "http://other.test", 200)
	edit(0, "http://stale.test", 409)
	bind("7/alias.example", "static", 0, 404)
	if list("reconcile")[0]["items"].([]any)[0].(map[string]any)["status"] != "conflict" {
		t.Fatal("shared proxy not protected")
	}
	_, err = vault.Apply(ctx, 1, secret, "rotate", secrets.Change{Revision: 1, Value: "TEST_ONLY"})
	check(err)
	if list("providers")[1]["status"] != "unknown" {
		t.Fatal("old token still considered current")
	}
	bind("7/app.example", "external", 0, 404)
	call(t, h, "GET", "resources/routes?cached=true", "", token, 409)
	refreshProvider(ctx, db, vault, "npm")
	if list("resources/routes")[0]["type"] != "managed" {
		t.Fatal("lost ownership after refresh")
	}
	// A provider write may hold this lock for several network round trips.
	// The catalog must continue serving the previous committed snapshot.
	locked, err := db.Begin()
	check(err)
	defer locked.Rollback()
	_, err = locked.Exec("SELECT kind FROM providers WHERE kind='npm' FOR UPDATE")
	check(err)
	readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	request := httptest.NewRequestWithContext(readCtx, "GET", "/api/resources/routes", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	check(locked.Rollback())
	if response.Code != 200 {
		t.Fatal("inventory blocked during publication", response.Code)
	}
	initial := list("providers")[1]
	refreshProvider(ctx, db, vault, "npm")
	if list("providers")[1]["checked_at"] != initial["checked_at"] {
		t.Fatal("unnecessary refresh")
	}
	_, err = db.Exec("UPDATE providers SET checked_at=now()-interval '4 minutes' WHERE kind='npm'")
	check(err)
	offline.Store(true)
	before := list("providers")[1]
	refreshProvider(ctx, db, vault, "npm")
	if p := list("providers")[1]; p["status"] != "ready" || p["checked_at"] != before["checked_at"] {
		t.Fatal("transient failure discarded or renewed valid data")
	}
	offline.Store(false)
	refreshProvider(ctx, db, vault, "npm")
	fresh := list("providers")[1]
	if fresh["revision"] != before["revision"] || fresh["checked_at"] == before["checked_at"] {
		t.Fatal("unchanged inventory should refresh without invalidating plans")
	}
	offline.Store(true)
	call(t, h, "POST", "providers/npm/sync", "{}", token, 200)
	if list("providers")[1]["status"] != "unknown" || len(list("activities")) == 0 {
		t.Fatal("partial status")
	}
	call(t, h, "GET", "resources/routes", "", token, 409)
	if p := list("providers")[1]; p["counts"] == nil || p["checked_at"] != fresh["checked_at"] || len(list("resources/routes?cached=true")) != 2 {
		t.Fatal("last valid inventory unavailable")
	}
	offline.Store(false)
	refreshProvider(ctx, db, vault, "npm")
	if list("providers")[1]["status"] != "ready" || len(list("resources/routes")) != 2 {
		t.Fatal("automatic recovery failed")
	}
	cert := list("resources/certs")[0]
	adopt := func(kind, key string, status int) {
		call(t, h, "POST", "resources/"+kind+"/adopt", fmt.Sprintf(`{"key":%q,"revision":%q}`, key, cert["revision"]), token, status)
	}
	adopt("routes", "7/app.example", 409)
	adopt("routes", "7/alias.example", 409)
	adopt("certs", "unknown", 409)
	adopt("unknown", "2/app.example", 404)
	call(t, h, "POST", "resources/certs/adopt", `{"key":"2/app.example","revision":"old"}`, token, 409)
	call(t, h, "POST", "resources/certs/adopt", `{"key":"2/app.example","revision":"old","service_id":1}`, token, 400)
	changed.Store(true)
	adopt("certs", "2/app.example", 409)
	changed.Store(false)
	offline.Store(true)
	adopt("certs", "2/app.example", 409)
	offline.Store(false)
	adopt("certs", "2/app.example", 200)
	adopt("certs", "2/app.example", 409)
	got := list("resources/certs")[0]
	if got["type"] != "static" || got["service_id"] != nil || got["dns01"] != false || got["desired"].(map[string]any)["expires_at"] != cert["expires_at"] {
		t.Fatal(got)
	}
	if list("resources/routes")[0]["type"] != "managed" {
		t.Fatal("service lost its route")
	}
	call(t, h, "DELETE", "services/1", "", token, 200)
}

type zoneTransport func(*http.Request) (*http.Response, error)

func (f zoneTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCloudflareZoneCache(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(Bootstrap(ctx, db, "test-password-3"))
	vault, err := secrets.Open(ctx, db, filepath.Join(t.TempDir(), "key"))
	check(err)
	secret, err := vault.Apply(ctx, 1, "", "create", secrets.Change{Ref: "secret://cloudflare/api", Value: "TEST_ONLY"})
	check(err)
	router := func() http.Handler { return Router(db, fstest.MapFS{}, nil, nil, vault) }
	h := router()
	token := call(t, h, "POST", "login", `{"username":"admin","password":"test-password-3"}`, "", 200)["token"].(string)
	id := strings.Repeat("a", 32)
	lookup, reads, legacy := 0, 0, 0
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = zoneTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer TEST_ONLY" {
			t.Fatal("unexpected provider request")
		}
		var body string
		switch r.URL.Scheme + "://" + r.URL.Host + r.URL.Path {
		case catalog.Cloudflare + "/zones":
			switch r.URL.Query().Get("name") {
			case "missing.example":
				body = `{"success":true,"result":[]}`
			case "ambiguous.example":
				body = `{"success":true,"result":[{},{}]}`
			case "example.com":
				lookup++
				body = fmt.Sprintf(`{"success":true,"result":[{"name":"example.com","id":"%s"}]}`, id)
			default:
				t.Fatal("wrong name")
			}
		case catalog.Cloudflare + "/zones/" + id + "/dns_records":
			reads++
			body = `{"success":true,"result":[{"id":"0123456789abcdef0123456789abcdef","type":"A","name":"app.example.com","content":"192.0.2.2","ttl":300}],"result_info":{"page":1,"total_count":1}}`
		case catalog.Cloudflare + "/zones/" + id:
			legacy++
			body = fmt.Sprintf(`{"success":true,"result":{"name":"example.com","id":"%s"}}`, id)
		default:
			t.Fatal("wrong endpoint")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	save := func(name string, status int) {
		call(t, h, "PUT", "providers/cloudflare", fmt.Sprintf(`{"secret_id":%q,"zone":%q}`, secret, name), token, status)
	}
	for _, invalid := range []string{id, "https://example.com", "192.0.2.1", "*.example.com", ""} {
		save(invalid, 400)
	}
	save("missing.example", 422)
	save("ambiguous.example", 422)
	save("  ExAmPle.COM. ", 200)
	var name, cached string
	check(db.QueryRow("SELECT zone,zone_id FROM providers WHERE kind='cloudflare'").Scan(&name, &cached))
	if name != "example.com" || cached != id {
		t.Fatal("missing cached zone")
	}
	sync := func() { call(t, router(), "POST", "providers/cloudflare/sync", "{}", token, 200) }
	sync()
	_, err = vault.Apply(ctx, 1, secret, "rotate", secrets.Change{Revision: 1, Value: "TEST_ONLY"})
	check(err)
	sync()
	if lookup != 1 || reads != 2 || legacy != 0 {
		t.Fatal(lookup, reads, legacy)
	}
	_, err = db.Exec("UPDATE providers SET zone='' WHERE kind='cloudflare'")
	check(err)
	sync()
	sync()
	check(db.QueryRow("SELECT zone FROM providers WHERE kind='cloudflare'").Scan(&name))
	if name != "example.com" || lookup != 1 || reads != 4 || legacy != 1 {
		t.Fatal("legacy backfill failed")
	}

	var rev string
	check(db.QueryRow("SELECT revision FROM providers WHERE kind='cloudflare'").Scan(&rev))
	call(t, h, "POST", "resources/records/adopt", fmt.Sprintf(`{"key":"0123456789abcdef0123456789abcdef","revision":%q}`, rev), token, 200)
	var target string
	check(db.QueryRow("SELECT desired->>'value' FROM resource_bindings WHERE provider='cloudflare' AND kind='records' AND service_id IS NULL AND NOT created_by_service").Scan(&target))
	if target != "192.0.2.2" {
		t.Fatal(target)
	}
}

func TestLegacyServiceImport(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	if err := Bootstrap(ctx, db, "test-password-3"); err != nil {
		t.Fatal(err)
	}
	vault, err := secrets.Open(ctx, db, filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	h := Router(db, fstest.MapFS{"pilot-old-import": {}}, nil, nil, vault)
	token := call(t, h, "POST", "login", `{"username":"admin","password":"test-password-3"}`, "", 200)["token"].(string)
	const data = `{"name":"old","domain":"Old.example.","upstream":"https://host:81","tls":true,"websocket":true}`
	const path = "services/import"
	call(t, h, "POST", path, data, "", 401)
	if _, err := db.Exec("UPDATE pilot_setup SET step=2"); err != nil {
		t.Fatal(err)
	}
	call(t, h, "POST", path, data, token, 409)
	if _, err := db.Exec("UPDATE pilot_setup SET step=7"); err != nil {
		t.Fatal(err)
	}
	call(t, h, "POST", path, strings.Replace(data, "{", `{"docker_env_id":1,"docker_container_id":"missing",`, 1), token, 409)
	call(t, h, "POST", path, data, token, 200)
	call(t, h, "POST", path, data, token, 409)
	var count int
	if err := db.QueryRow("SELECT count(*) FROM services WHERE domain='old.example' AND tls AND websocket AND upstream='https://host:81'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("imported %d, %v", count, err)
	}
	disabled := Router(db, fstest.MapFS{}, nil, nil, vault)
	rec := httptest.NewRecorder()
	disabled.ServeHTTP(rec, httptest.NewRequest("POST", "/api/"+path, strings.NewReader(data)))
	if rec.Code != 405 && rec.Code != 404 {
		t.Fatalf("import route still present: %d", rec.Code)
	}
}
