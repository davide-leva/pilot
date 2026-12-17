package server

import (
	"context"
	"encoding/json"
	pb "pilot/api/proto"
	"pilot/internal/inventory"
	"pilot/internal/operations"
	"pilot/internal/testdb"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestAssistantCopilot(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	check(Bootstrap(ctx, db, "test-password"))
	e, err := operations.New(ctx, db)
	check(err)
	_, err = db.Exec(`INSERT INTO hosts(hostname) VALUES('host'); INSERT INTO agents(id,host_id,certificate_hash,version,last_seen,capabilities) VALUES('agent',1,'hash','1',now(),'{inventory.v1,docker.control.v1}')`)
	check(err)
	c := inventory.Container{ID: strings.Repeat("a", 64), State: "running", Mode: "bridge", Detail: &inventory.Inspection{}}
	c.Detail.Id = c.ID
	c.Detail.State.Status = c.State
	c.Detail.HostConfig.NetworkMode = c.Mode
	c.Detail.State.StartedAt = "original"
	c.Labels.Project = "web"
	data, _ := json.Marshal([]inventory.Container{c})
	check(inventory.Save(ctx, db, 1, &pb.Snapshot{CollectedUnixMs: time.Now().UnixMilli(), DockerEnvironments: []*pb.DockerEnvironment{{LocalId: "local", Available: true, ContainersJson: data}}}))
	_, err = db.Exec("INSERT INTO services(name,domain,upstream,tls,websocket,docker_env_id,docker_container_id) VALUES('site','site.test','http://web',false,false,1,$1)", c.ID)
	check(err)
	t.Setenv("PILOT_AI_ENABLED", "1")
	t.Setenv("PILOT_AI_PROVIDER", "guided")
	t.Setenv("PILOT_AI_MODE", "copilot")
	h := Router(db, fstest.MapFS{}, nil, e, nil)
	token := call(t, h, "POST", "login", `{"username":"admin","password":"test-password"}`, "", 200)["token"].(string)
	prepare := func() (string, string) {
		call(t, h, "POST", "assistant/messages", `{"message":"/stack 1 restart web"}`, token, 200)
		var id, v string
		check(db.QueryRow("SELECT id,version FROM operations WHERE proposed_by='chat' AND state='planned' AND job_id IS NULL ORDER BY created_at DESC LIMIT 1").Scan(&id, &v))
		return id, `{"version":"` + v + `"}`
	}
	id, v := prepare()
	call(t, h, "POST", "operations/"+id+"/cancel", v, token, 200)
	call(t, h, "POST", "operations/"+id+"/confirm", v, token, 409)
	id, v = prepare()
	t.Setenv("PILOT_AI_MODE", "observer")
	call(t, h, "POST", "operations/"+id+"/confirm", v, token, 403)
	t.Setenv("PILOT_AI_MODE", "copilot")
	_, err = db.Exec("UPDATE operations SET expires_at=now() WHERE id=$1", id)
	check(err)
	call(t, h, "POST", "operations/"+id+"/confirm", v, token, 409)
	id, v = prepare()
	for range 2 {
		call(t, h, "POST", "operations/"+id+"/confirm", v, token, 200)
	}
	var count int
	check(db.QueryRow("SELECT count(*) FROM river_job WHERE kind='pilot.operation'").Scan(&count))
	if count != 1 {
		t.Fatal(count)
	}
	_, err = db.Exec("UPDATE operations SET state='completed',verified_at=now() WHERE id=$1", id)
	check(err)
	_, err = db.Exec("INSERT INTO monitor_samples VALUES(1,now()-interval '1 minute','up',10),(1,clock_timestamp(),'down',NULL)")
	check(err)
	rows, err := e.List(ctx, 1)
	check(err)
	if !strings.Contains(string(rows), "down") {
		t.Fatal(string(rows))
	}
}
