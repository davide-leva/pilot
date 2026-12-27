//go:build docker_integration

package operations

import (
	"context"
	"os/exec"
	"pilot/internal/inventory"
	"pilot/internal/testdb"
	"strings"
	"testing"
	"time"
)

func TestLiveStopTemporaryDocker(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	e, err := New(ctx, db)
	must(err)
	_, err = db.Exec(`INSERT INTO users(username,password_hash) VALUES ('admin','test');
 INSERT INTO hosts(hostname) VALUES('host');
 INSERT INTO agents(id,host_id,certificate_hash,version,last_seen,capabilities) VALUES('agent',1,'hash','1',now(),'{inventory.v1,docker.control.v1}')`)
	must(err)
	var collector inventory.Collector
	sample := func() { must(inventory.Save(ctx, db, 1, collector.Collect(ctx))) }
	for i := 0; i < 3; i++ {
		out, err := exec.Command("docker", "run", "--pull=never", "--rm", "--network", "none", "-d", "nginx:alpine").Output()
		must(err)
		cid := strings.TrimSpace(string(out))
		t.Cleanup(func() { exec.Command("docker", "stop", cid).Run() })
		sample()
		p, err := e.PrepareTarget(ctx, 1, 1, "docker.stop", Target{Container: cid})
		must(err)
		p, err = e.Decide(ctx, 1, p.ID, p.Version, false)
		must(err)
		if e.runDocker(ctx, p.ID, p.Job.Int64) == nil {
			t.Fatal("not pending")
		}
		cmd, err := Exchange(ctx, db, 1, "agent", nil)
		must(err)
		if cmd == nil || cmd.Id != cid || cmd.Action != "docker.stop" {
			t.Fatal("invalid command")
		}
		r := inventory.Execute(ctx, "/var/run/docker.sock", cmd)
		if !r.Success {
			t.Fatal("docker did not confirm stop")
		}
		for n := 0; n < 3; n++ {
			sample()
			next, err := Exchange(ctx, db, 1, "agent", r)
			must(err)
			if next != nil {
				t.Fatal("unexpected repeat")
			}
			r = nil
			var state, msg string
			must(db.QueryRow("select state,message from operations where id=$1", p.ID).Scan(&state, &msg))
			t.Log(cid[:12], state, msg)
			if state == "completed" && strings.Contains(msg, "rimozione") {
				break
			}
			if state != "running" || n == 2 {
				t.Fatal("removal not confirmed")
			}
			time.Sleep(time.Second)
		}
	}
}
