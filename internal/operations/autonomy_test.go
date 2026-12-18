package operations

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	pb "pilot/api/proto"
	"pilot/internal/inventory"
	"pilot/internal/testdb"
)

func TestRecovery(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	e, err := New(ctx, db)
	check(err)
	_, err = db.Exec(`INSERT INTO users(username,password_hash) VALUES ('admin','test');
 INSERT INTO hosts(hostname) VALUES('host');
 INSERT INTO agents(id,host_id,certificate_hash,version,last_seen,capabilities) VALUES('agent',1,'hash','1',now(),'{inventory.v1,docker.control.v1}')`)
	check(err)
	c := inventory.Container{ID: strings.Repeat("a", 64), State: "running", Mode: "bridge", Detail: &inventory.Inspection{}}
	c.Detail.Id = c.ID
	c.Detail.State.Status = c.State
	c.Detail.HostConfig.NetworkMode = c.Mode
	c.Labels.Project = "example"
	save := func(stamp string) {
		c.Detail.State.StartedAt = stamp
		data, err := json.Marshal([]inventory.Container{c})
		check(err)
		check(inventory.Save(ctx, db, 1, &pb.Snapshot{CollectedUnixMs: time.Now().UnixMilli(), DockerEnvironments: []*pb.DockerEnvironment{{LocalId: "local", Available: true, ContainersJson: data}}}))
	}
	save("original")
	exec := func(q string, args ...any) { t.Helper(); _, err := db.Exec(q, args...); check(err) }
	exec("INSERT INTO services(name,domain,upstream,tls,websocket,docker_env_id,docker_container_id) VALUES('web','web.example','http://web',false,false,1,$1)", c.ID)
	exec("INSERT INTO recovery_rules(id,actor_id,service_id,host_id,container,target,failures,cooldown,authorized_at) VALUES('a',1,1,1,$1,md5('http://web'),3,15,now()-interval '1 minute')", c.ID)
	exec(`INSERT INTO monitor_samples(service_id,sampled_at,status,http_target,http_code) SELECT 1,now()-i*interval '5 seconds','error',md5('http://web'),503 FROM generate_series(0,2)i`)
	count := func(want int) {
		t.Helper()
		check(e.RecoverOnce(ctx))
		var n int
		check(db.QueryRow("SELECT count(*) FROM operations").Scan(&n))
		if n != want {
			t.Fatalf("jobs %d want %d", n, want)
		}
	}
	t.Setenv("PILOT_MONITOR_URLS", "http://web")
	t.Setenv("PILOT_AUTONOMOUS_TARGETS", "")
	count(0)
	t.Setenv("PILOT_AUTONOMOUS_TARGETS", "1/"+c.ID)
	exec("UPDATE monitor_samples SET sampled_at=sampled_at-interval '30 seconds'")
	count(0)
	exec("UPDATE monitor_samples SET sampled_at=sampled_at+interval '30 seconds'")
	exec("UPDATE monitor_samples SET http_code=403")
	count(0)
	exec("UPDATE monitor_samples SET http_code=503; UPDATE services SET maintenance_until=now()+interval '1 hour'")
	count(0)
	exec("UPDATE services SET maintenance_until=NULL; UPDATE monitor_samples SET status='up' WHERE sampled_at=(SELECT min(sampled_at) FROM monitor_samples)")
	count(0)
	exec("UPDATE monitor_samples SET status='error'")
	count(1)
	count(1)
	exec("UPDATE operations SET state='running'; UPDATE recovery_rules SET enabled=false,paused_at=now()")
	cmd, err := Exchange(ctx, db, 1, "agent", nil)
	check(err)
	if cmd != nil {
		t.Fatal("paused dispatch")
	}
	count(1)
	var result string
	check(db.QueryRow("SELECT result FROM recovery_runs").Scan(&result))
	if result != "failed" {
		t.Fatal(result)
	}
	exec("UPDATE recovery_rules SET enabled=true,paused_at=NULL")
	count(1)
	exec("UPDATE recovery_runs SET created_at=now()-interval '16 minutes',finished_at=now()-interval '15 minutes'")
	count(1)
	exec("INSERT INTO monitor_samples(service_id,sampled_at,status,http_target) VALUES(1,now()-interval '2 minutes','up',md5('http://web'))")
	count(2)
	exec("UPDATE operations SET state='running' WHERE state='queued'")
	cmd, err = Exchange(ctx, db, 1, "agent", nil)
	check(err)
	if cmd == nil || cmd.Id != c.ID {
		t.Fatal("dispatch", cmd)
	}
	if cmd.Action != "docker.restart" {
		t.Fatal(cmd.Action)
	}
	save("restarted")
	next, err := Exchange(ctx, db, 1, "agent", &pb.DockerResult{Operation: cmd.Operation, Id: c.ID, Success: true})
	check(err)
	if next != nil {
		t.Fatal("replayed command")
	}
	exec("DELETE FROM monitor_samples")
	probe := func() {
		exec("INSERT INTO monitor_samples(service_id,sampled_at,status,http_target,http_code) VALUES(1,now(),'up',md5('http://web'),200)")
	}
	probe()
	count(2)
	var pending bool
	check(db.QueryRow("SELECT result IS NULL FROM recovery_runs WHERE operation_id=$1", cmd.Operation).Scan(&pending))
	if !pending {
		t.Fatal("one probe is insufficient")
	}
	probe()
	count(2)
	count(2)
	var n int
	check(db.QueryRow("SELECT count(*) FROM monitor_events WHERE kind='autonomous'").Scan(&n))
	if n != 2 {
		t.Fatal(n)
	}
	check(db.QueryRow("SELECT result FROM recovery_runs ORDER BY created_at DESC LIMIT 1").Scan(&result))
	if result != "recovered" {
		t.Fatal(result)
	}
}
