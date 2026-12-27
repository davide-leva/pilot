package agents

import (
	"context"
	"database/sql"
	"testing"

	"pilot/internal/testdb"
)

func TestPeriodicImageScan(t *testing.T) {
	db := testdb.Open(t)
	h := Hub{db: db}
	run := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	run(`INSERT INTO hosts(hostname) VALUES('test');
 INSERT INTO docker_environments(host_id,local_id,available,containers)
 VALUES(1,'local',true,'[{"id":"a"},{"id":"b"}]')`)
	check := func(done int64, idle bool, want int64) {
		t.Helper()
		got, err := h.imageScan(context.Background(), 1, done, idle)
		if err != nil && err != sql.ErrNoRows || got != want {
			t.Fatalf("request %d, want %d: %v", got, want, err)
		}
	}
	check(0, false, 0)
	check(0, true, 1)
	check(0, true, 1)
	run(`UPDATE docker_environments SET containers='[{"id":"a","image_update":{"latest_version":"new"}},{"id":"b","image_update":{"latest_version":"old"}}]'`)
	check(1, true, 0)
	run(`UPDATE docker_environments SET scan_requested_at=now()-interval '9 minutes'`)
	check(1, true, 0)
	run(`UPDATE docker_environments SET scan_requested_at=now()-interval '10 minutes'`)
	check(1, true, 2)
	run(`UPDATE docker_environments SET containers='[{"id":"a","image_update":{"problem":"offline"}}]'`)
	check(2, true, 0)
	var valid bool
	if err := db.QueryRow(`SELECT last_image_checks#>>'{a,latest_version}'='new' AND NOT last_image_checks ? 'b' FROM docker_environments`).Scan(&valid); err != nil || !valid {
		t.Fatal("cache", err)
	}
	run(`UPDATE docker_environments SET scan_requested=3,scan_requested_at=now()-interval '3 minutes'`)
	check(2, true, 4)
	check(3, true, 4)
	check(4, true, 0)
	run(`UPDATE docker_environments SET available=false,scan_requested_at=now()-interval '20 minutes'`)
	check(4, true, 0)
}
