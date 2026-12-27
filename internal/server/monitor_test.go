package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"pilot/internal/monitor"
	"pilot/internal/secrets"
	"pilot/internal/testdb"
)

func TestMonitorWorker(t *testing.T) {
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
	router := Router(db, fstest.MapFS{}, nil, nil, vault)
	call(t, router, "GET", "monitor", "", "", 401)
	token := call(t, router, "POST", "login", `{"username":"admin","password":"test-password-3"}`, "", 200)["token"].(string)
	var down atomic.Bool
	down.Store(true)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "HEAD" || r.Header.Get("Authorization") != "" {
			t.Error("bad probe")
		}
		if down.Load() {
			w.WriteHeader(503)
		}
	}))
	defer upstream.Close()
	t.Setenv("PILOT_MONITOR_URLS", upstream.URL)
	_, err = db.Exec("INSERT INTO services(name,domain,upstream,tls,websocket) VALUES('Studio','studio.test',$1,false,false)", upstream.URL)
	must(err)
	_, err = db.Exec(`INSERT INTO hosts(hostname) VALUES('test');
 INSERT INTO agents(id,host_id,certificate_hash,last_seen) VALUES('agent',1,'hash',now());
 INSERT INTO host_samples(host_id,collected_at,address,metrics) VALUES(1,now(),'192.0.2.1','{"cpu":{"usage_percent":98}}');
 INSERT INTO docker_environments(host_id,local_id,available,collected_at,containers) VALUES(1,'local',true,now(),'[{"id":"test","state":"running","names":["/web"]}]')`)
	must(err)
	save := func(body string, status int) { call(t, router, "PUT", "monitor", body, token, status) }
	body := `{"revision":1,"rules":[{"id":"test","group":"service","target":"","enabled":true,"name":"Studio","join":"all","channel":"Pannello","severity":"Alta","conditions":[{"key":"status","op":"eq","value":"error"}]}]}`
	save(body, 200)
	save(body, 409)
	save(`{"revision":2,"service_id":1}`, 400)
	step := func(want int) {
		t.Helper()
		_, e := db.Exec("UPDATE monitor_config SET sampled_at=now()-interval '10 seconds'")
		must(e)
		resources, e := monitor.Sample(ctx, db)
		must(e)
		if len(resources["container"]) != 1 || len(resources["host"]) != 1 {
			t.Fatal(resources)
		}
		var n int
		must(db.QueryRow("SELECT count(*) FROM monitor_events WHERE kind IN ('alert','recovery')").Scan(&n))
		if n != want {
			t.Fatalf("got %d transitions, want %d", n, want)
		}
	}
	step(1)
	step(1)
	down.Store(false)
	step(2)
	save(`{"revision":2,"service_id":1,"minutes":30}`, 200)
	down.Store(true)
	step(2)
	save(`{"revision":3,"service_id":1,"minutes":0}`, 200)
	step(3)
	report := call(t, router, "GET", "monitor", "", token, 200)
	if fmt.Sprint(report["revision"]) != "4" || len(report["history"].(map[string]any)) != 1 {
		t.Fatal(report)
	}
	status := func(report map[string]any) any {
		return report["services"].([]any)[0].(map[string]any)["status"].(map[string]any)["code"]
	}
	if status(report) != "error" {
		t.Fatal(status(report))
	}
	var revision string
	must(db.QueryRow("SELECT health_revision FROM services WHERE id=1").Scan(&revision))
	update := func(path string, want int) {
		call(t, router, "PUT", "services/1/health", fmt.Sprintf(`{"health_revision":"%s","health_config":{"path":"%s","codes":"200-299,401","interval":15,"public_interval":30,"timeout":3,"failures":3,"skip_origin_tls_verify":true}}`, revision, path), token, want)
	}
	update("//other.test", 400)
	update("/ready", 200)
	var skipped bool
	must(db.QueryRow("SELECT health_config->>'skip_origin_tls_verify' FROM services WHERE id=1").Scan(&skipped))
	if !skipped {
		t.Fatal("origin verification preference not saved")
	}
	update("/old", 409)
	if status(call(t, router, "GET", "monitor", "", token, 200)) != "unknown" {
		t.Fatal("old result survived configuration change")
	}
}
