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
	_, err = db.Exec(`INSERT INTO services(name,domain,upstream,tls,websocket,docker_env_id,docker_container_id)
      SELECT 'Test','app.example.org','http://web:80',false,false,id,$1 FROM docker_environments`, c.ID)
	check(err)
	maintenance := func(expected string) {
		t.Helper()
		var auto string
		check(db.QueryRow("SELECT coalesce(automatic,'') FROM service_maintenance WHERE id=1").Scan(&auto))
		if auto != expected {
			t.Fatalf("automatic maintenance %q, want %q", auto, expected)
		}
	}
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
	maintenance("")
	cmd := pull("agent", nil)
	maintenance("docker.restart")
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
	maintenance("")
	var done bool
	check(db.QueryRow(`SELECT state='completed' AND results='["completed"]' AND verified_at IS NOT NULL FROM operations WHERE id=$1`, p.ID).Scan(&done))
	if !done {
		t.Fatal("missing verification")
	}

	_, err = db.Exec("UPDATE agents SET capabilities=array_append(capabilities,'docker.update.v1')")
	check(err)
	c.Names = []string{"/test"}
	c.Detail.Config.Image = "example:v1"
	c.Update = &inventory.ImageUpdate{Available: true, Current: "sha256:" + strings.Repeat("a", 64), Latest: "sha256:" + strings.Repeat("b", 64), Checked: time.Now()}
	save("running")
	prepareUpdate := func() Plan {
		p, err := e.PrepareTarget(ctx, 1, 1, inventory.UpdateAction, Target{Container: c.ID})
		check(err)
		if p.Update == nil || p.Update.Digest != c.Update.Latest {
			t.Fatal("missing preview")
		}
		return p
	}
	p = prepareUpdate()
	c.Update.Latest = "sha256:" + strings.Repeat("c", 64)
	save("running")
	if _, err = e.Decide(ctx, 1, p.ID, p.Version, false); !errors.Is(err, ErrConflict) {
		t.Fatal("changed digest", err)
	}
	p = prepareUpdate()
	p, err = e.Decide(ctx, 1, p.ID, p.Version, false)
	check(err)
	if e.runDocker(ctx, p.ID, p.Job.Int64) == nil {
		t.Fatal("job not pending")
	}
	cmd = pull("agent", nil)
	maintenance("docker.update")
	if cmd == nil || len(cmd.UpdatePlan) == 0 || pull("agent", nil) != nil {
		t.Fatal("invalid update dispatch")
	}
	c.ID = strings.Repeat("d", 64)
	c.Detail.Id = c.ID
	c.Update.Current = c.Update.Latest
	c.Update.Available = false
	save("replacement")
	pull("agent", &pb.DockerResult{Operation: p.ID, Id: cmd.Id, Success: true, Replacement: c.ID})
	check(db.QueryRow("SELECT state='completed' AND verified_at IS NOT NULL FROM operations WHERE id=$1", p.ID).Scan(&done))
	maintenance("")
	if !done {
		t.Fatal("replacement not verified")
	}

	// Verify the result against the complete post-command inventory. A
	// same-name replacement must not be mistaken for the original container.
	for _, tc := range []struct {
		name, state, outcome string
		success              bool
	}{
		{"empty", "completed", "removed", true},
		{"replacement", "completed", "removed", true},
		{"exited", "completed", "completed", true},
		{"removing", "completed", "removed", true},
		{"inspect missing", "completed", "removed", true},
		{"exited then removed", "completed", "removed", true},
		{"running", "failed", "failed", true},
		{"no receipt success", "failed", "failed", false},
		{"unavailable", "failed", "failed", true},
	} {

		save("before-stop")
		plan, err := e.PrepareTarget(ctx, 1, 1, "docker.stop", Target{Container: c.ID})
		check(err)
		plan, err = e.Decide(ctx, 1, plan.ID, plan.Version, false)
		check(err)
		if e.runDocker(ctx, plan.ID, plan.Job.Int64) == nil {
			t.Fatal("expected pending job")
		}
		command := pull("agent", nil)
		if command == nil || command.Id != c.ID {
			t.Fatal("expected stop command")
		}
		after := []inventory.Container{}
		switch tc.name {
		case "replacement", "exited", "running", "removing", "inspect missing", "exited then removed":
			row := c
			detail := *c.Detail
			row.Detail = &detail
			if tc.name == "replacement" {
				row.ID = strings.Repeat("e", 64)
				detail.Id = row.ID
			}
			if tc.name == "inspect missing" {
				row.Detail = nil
			}
			if tc.name == "removing" {
				row.State = "removing"
				detail.State.Status = row.State
			}
			if tc.name == "exited" || tc.name == "exited then removed" {
				row.State = "exited"
				detail.State.Status = row.State
			}
			after = append(after, row)
		}
		raw, err := json.Marshal(after)
		check(err)
		check(inventory.Save(ctx, db, 1, &pb.Snapshot{CollectedUnixMs: time.Now().UnixMilli(), DockerEnvironments: []*pb.DockerEnvironment{{LocalId: "local", Available: tc.name != "unavailable", ContainersJson: raw}}}))
		if tc.name == "empty" {
			pull("agent", &pb.DockerResult{Operation: plan.ID, Id: "wrong", Success: true})
			var pending bool
			check(db.QueryRow("SELECT state='running' AND results='[]' FROM operations WHERE id=$1", plan.ID).Scan(&pending))
			if !pending {
				t.Fatal("wrong receipt accepted")
			}
		}
		pull("agent", &pb.DockerResult{Operation: plan.ID, Id: c.ID, Success: tc.success})
		if len(after) > 0 && after[0].ID == c.ID {
			if pull("agent", nil) != nil {
				t.Fatal("stop dispatched twice")
			}
			var waiting bool
			check(db.QueryRow("SELECT state='running' AND results='[]' AND dispatched_at IS NOT NULL AND stop_receipt_sample IS NOT NULL FROM operations WHERE id=$1", plan.ID).Scan(&waiting))
			if !waiting {
				t.Fatal(tc.name, "first sample was treated as final")
			}
			if tc.outcome == "removed" {
				raw = []byte("[]")
			}
			time.Sleep(2 * time.Millisecond)
			check(inventory.Save(ctx, db, 1, &pb.Snapshot{CollectedUnixMs: time.Now().UnixMilli(), DockerEnvironments: []*pb.DockerEnvironment{{LocalId: "local", Available: true, ContainersJson: raw}}}))
			if pull("agent", nil) != nil {
				t.Fatal("unexpected command after verification")
			}
		}
		var state, outcome, message string
		var verified bool
		check(db.QueryRow("SELECT state,results->>0,message,verified_at IS NOT NULL AND progress=100 FROM operations WHERE id=$1", plan.ID).Scan(&state, &outcome, &message, &verified))
		if state != tc.state || outcome != tc.outcome || verified != (state == "completed") || outcome == "removed" && message != "test · Stop and removal verified" {
			t.Fatal(tc.name, state, outcome, message, verified)
		}
		maintenance("")
	}
}
