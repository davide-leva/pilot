package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pressly/goose/v3"
	"pilot"
	pb "pilot/api/proto"
	"pilot/internal/inventory"
)

func TestInventory(t *testing.T) {
	url := os.Getenv("PILOT_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires temporary PostgreSQL")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("pgx", url)
	check(err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec("CREATE TEMP TABLE anchor(id int); SET search_path TO pg_temp")
	check(err)
	goose.SetBaseFS(pilot.Assets)
	check(goose.SetDialect("postgres"))
	check(goose.Up(db, "migrations"))
	ctx := context.Background()
	check(Bootstrap(ctx, db, "test-password-3"))
	h := Router(db, fstest.MapFS{}, nil)
	token := call(t, h, "POST", "login", `{"username":"admin","password":"test-password-3"}`, "", 200)["token"].(string)
	list := func(path string) []map[string]any {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/"+path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d", path, w.Code)
		}
		var rows []map[string]any
		check(json.Unmarshal(w.Body.Bytes(), &rows))
		return rows
	}
	if len(list("network/nodes")) != 0 || len(list("docker-envs")) != 0 {
		t.Fatal("unexpected inventory")
	}
	_, err = db.Exec(`INSERT INTO hosts(hostname) VALUES('host'); INSERT INTO agents(id,host_id,certificate_hash,last_seen) VALUES('agent',1,'hash',now())`)
	check(err)
	id := strings.Repeat("b", 64)
	env := &pb.DockerEnvironment{LocalId: "local", Available: true, ContainersJson: []byte(fmt.Sprintf(`[{"id":"%s","inspection":{"Id":"%s","Config":{"Env":["PRIVATE"]}}}]`, id, id))}
	snap := &pb.Snapshot{CollectedUnixMs: time.Now().Add(-10 * time.Second).UnixMilli(), Interfaces: []*pb.NetworkInterface{{Name: "eth0", Addresses: []string{"192.0.2.1/24"}}, {Name: "eth1", Addresses: []string{"192.0.2.2/24"}}}, DockerEnvironments: []*pb.DockerEnvironment{env}}
	check(inventory.Save(ctx, db, 1, snap))
	nodes := list("network/nodes")
	if len(nodes) != 1 || nodes[0]["address"] != "192.0.2.1" || len(list("agents/metrics")) != 1 {
		t.Fatal("host duplicated")
	}
	first := list("docker-envs")[0]
	base := "docker-envs/1/containers"
	if list(base)[0]["inspection"] != nil {
		t.Fatal("list leaks details")
	}
	detail := call(t, h, "GET", base+"/"+id, "", token, 200)
	if detail["Config"].(map[string]any)["Env"] != nil {
		t.Fatal("unfiltered detail")
	}
	call(t, h, "GET", base+"/bad", "", token, 404)
	env.Available = false
	snap.CollectedUnixMs += 1000
	check(inventory.Save(ctx, db, 1, snap))
	stale := list("docker-envs")[0]
	if first["collected_at"] != stale["collected_at"] || stale["stats"].(map[string]any)["reachable"] != false || len(list(base)) != 1 || len(list("network/nodes/1/metrics/history")) != 2 {
		t.Fatal("unavailable Docker lost inventory or stopped metrics")
	}
	env.Available = true
	env.ContainersJson = []byte("[]")
	snap.CollectedUnixMs += 1000
	check(inventory.Save(ctx, db, 1, snap))
	if len(list(base)) != 0 {
		t.Fatal("empty inventory not applied")
	}
	_, err = db.Exec("UPDATE agents SET last_seen=now()-interval '31 seconds'")
	check(err)
	if list("network/nodes")[0]["online"] != false || list("docker-envs")[0]["stats"].(map[string]any)["reachable"] != false {
		t.Fatal("stale host shown online")
	}
}
