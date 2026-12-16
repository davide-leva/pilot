package operations

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	pb "pilot/api/proto"
	"pilot/internal/inventory"
	"pilot/internal/testdb"
)

func TestDockerDispatch(t *testing.T) {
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
	prepare := func() Plan {
		p, err := e.PrepareTarget(ctx, 1, 1, "docker.restart", Target{Stack: "example"})
		check(err)
		return p
	}
	p := prepare()
	save("changed")
	if _, err = e.Decide(ctx, 1, p.ID, p.Version, false); !errors.Is(err, ErrConflict) {
		t.Fatal("obsolete plan", err)
	}
	p = prepare()
	p, err = e.Decide(ctx, 1, p.ID, p.Version, false)
	check(err)
	if err = e.runDocker(ctx, p.ID, p.Job.Int64); err == nil {
		t.Fatal("expected pending job")
	}
	pull := func(agent string, r *pb.DockerResult) *pb.DockerCommand {
		cmd, err := Exchange(ctx, db, 1, agent, r)
		check(err)
		return cmd
	}
	if pull("wrong", nil) != nil {
		t.Fatal("wrong agent")
	}
	cmd := pull("agent", nil)
	if cmd == nil || cmd.Id != c.ID || cmd.Started != "changed" || cmd.Operation != p.ID {
		t.Fatal("wrong target", cmd)
	}
	if pull("agent", nil) != nil {
		t.Fatal("duplicate dispatch")
	}
	if _, err = e.Decide(ctx, 1, p.ID, p.Version, true); !errors.Is(err, ErrConflict) {
		t.Fatal("cancellation after dispatch")
	}
	save("restarted")
	receipt := &pb.DockerResult{Operation: p.ID, Id: c.ID, Success: true}
	if pull("agent", receipt) != nil || pull("agent", receipt) != nil {
		t.Fatal("replayed receipt")
	}
	var done bool
	check(db.QueryRow(`SELECT state='completed' AND results='["completed"]' AND verified_at IS NOT NULL FROM operations WHERE id=$1`, p.ID).Scan(&done))
	if !done {
		t.Fatal("missing verification")
	}
}
