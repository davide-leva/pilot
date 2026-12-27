package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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
		call(t, h, "POST", "assistant/messages", `{"mode":"copilot","message":"/stack 1 restart web"}`, token, 200)
		var id, v string
		check(db.QueryRow("SELECT id,version FROM operations WHERE proposed_by='chat' AND state='planned' AND job_id IS NULL ORDER BY created_at DESC LIMIT 1").Scan(&id, &v))
		return id, `{"version":"` + v + `"}`
	}
	id, v := prepare()
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/operations/history", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	h.ServeHTTP(recorder, req)
	if recorder.Code != 200 || !json.Valid(recorder.Body.Bytes()) {
		t.Fatal(recorder.Body.String())
	}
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
	_, err = db.Exec(`INSERT INTO monitor_samples VALUES(1,now()-interval '1 minute','up',10,md5('http://web')),(1,clock_timestamp(),'up',NULL,NULL)`)
	check(err)
	var status string
	check(db.QueryRow("SELECT status FROM operation_checks WHERE id=$1", id).Scan(&status))
	if status != "pending" {
		t.Fatal("Docker state reported as HTTP success", status)
	}
	_, err = db.Exec("INSERT INTO monitor_samples VALUES(1,clock_timestamp(),'down',NULL,md5('http://web'))")
	check(err)
	var conversation string
	check(db.QueryRow("SELECT conversation_id FROM operations WHERE id=$1", id).Scan(&conversation))
	o := observer{api: api{db: db}, engine: e}
	chat := principal{lang: "it", user: 1, client: "chat", conversation: conversation, allow: adminGrants()}
	history, err := o.read(ctx, chat, "service_history", json.RawMessage(`{"resource":"1"}`))
	check(err)
	if len(history.Items) != 1 || history.Items[0]["failed_http"] != float64(1) || history.Items[0]["http_samples"] != float64(2) {
		t.Fatal(history)
	}
	_, err = o.read(ctx, chat, "release_history", json.RawMessage(`{"resource":""}`))
	check(err)
	for _, user := range []int64{1, 2} {
		snapshot, err := o.planSnapshot(ctx, principal{user: user, conversation: conversation})
		check(err)
		if !json.Valid(snapshot) || strings.Contains(string(snapshot), "down") != (user == 1) {
			t.Fatal(string(snapshot))
		}
	}
	rows, err := e.List(ctx, 1)
	check(err)
	if !strings.Contains(string(rows), "down") {
		t.Fatal(string(rows))
	}
	check(collectOutcomes(ctx, db))
	check(db.QueryRow("SELECT count(*) FROM assistant_outcomes").Scan(&count))
	if count != 0 {
		t.Fatal("failure recorded before grace period")
	}
	_, err = db.Exec("UPDATE operations SET verified_at=now()-interval '21 seconds' WHERE id=$1", id)
	check(err)
	check(collectOutcomes(ctx, db))
	report, err := o.respond(ctx, chat, "/esito", nil)
	check(err)
	if !strings.Contains(report.Answer, "fallito per #1") {
		t.Fatal(report.Answer)
	}
	_, err = db.Exec("INSERT INTO monitor_samples VALUES(1,clock_timestamp(),'up',10,md5('http://web'))")
	check(err)
	check(collectOutcomes(ctx, db))
	snapshot, err := o.planSnapshot(ctx, chat)
	check(err)
	if !strings.Contains(string(snapshot), "fallito per #1") || !strings.Contains(string(snapshot), `"status":"up"`) {
		t.Fatal(string(snapshot))
	}
	other := chat
	other.user = 2
	if _, err = o.lastOutcome(ctx, other); err == nil {
		t.Fatal("outcome crossed owners")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "stack_plan") || strings.Contains(string(body), "host_console") {
			t.Error("wrong Copilot tools")
		}
		io.WriteString(w, `{"status":"completed","output":[{"type":"function_call","name":"stack_plan","call_id":"c","arguments":"{\"resource\":\"1\",\"action\":\"docker.restart\",\"container\":\"\",\"stack\":\"web\"}"}]}`)
	}))
	defer srv.Close()
	reply, err := o.complete(ctx, principal{client: "chat", conversation: conversation, user: 1, allow: grants{"docker:plan": {"1"}, "docker:read": {"1"}}}, "Riavvia web", nil, modelClient{provider: "openai", model: "test", client: srv.Client(), endpoint: srv.URL, remaining: 100000})
	check(err)
	c.State = "exited"
	c.Detail.State.Status = c.State
	data, _ = json.Marshal([]inventory.Container{c})
	_, err = db.Exec("UPDATE docker_environments SET containers=$1,collected_at=now() WHERE id=1", data)
	check(err)
	chat.allow["docker:plan"] = []string{"*"}
	diagnosis, err := o.respond(ctx, chat, "/diagnosi 1", nil)
	check(err)
	if len(diagnosis.Sources) != 2 || diagnosis.Sources[0].Recovery != "1" {
		t.Fatal(diagnosis)
	}
	start, err := o.respond(ctx, chat, "/ripristina 1", nil)
	check(err)
	if len(start.Sources) != 1 || start.Sources[0].Plan == "" {
		t.Fatal(start)
	}
	var version string
	check(db.QueryRow("SELECT version FROM operations WHERE id=$1 AND baseline#>>'{docker,service}'='1' AND action='docker.start'", start.Sources[0].Plan).Scan(&version))
	_, err = db.Exec("UPDATE services SET maintenance_until=now()+interval '1 hour' WHERE id=1")
	check(err)
	if _, err = e.Decide(ctx, 1, start.Sources[0].Plan, version, false); err != operations.ErrConflict {
		t.Fatal("maintenance must invalidate the plan", err)
	}
	blocked, err := o.respond(ctx, chat, "/ripristina 1", nil)
	check(err)
	if len(blocked.Sources) != 0 {
		t.Fatal("unsafe start", blocked)
	}
	if len(reply.Sources) != 1 || reply.Sources[0].Plan == "" || !strings.Contains(reply.Sources[0].Link, reply.Sources[0].Plan) {
		t.Fatal(reply)
	}

	snapshot, err = o.planSnapshot(ctx, chat)
	check(err)
	if !strings.Contains(string(snapshot), `"review":{`) {
		t.Fatal(string(snapshot))
	}
	chat.view = strings.Repeat("a", 32)
	chat.session = sha256.Sum256([]byte(token))
	chat.allow["console:session"] = []string{"*"}
	grantCtx, revoke := context.WithCancel(ctx)
	defer revoke()
	g := &consoleGrant{registry: &consoleRegistry{db: db}, user: 1, view: chat.view, conversation: conversation, session: chat.session, ctx: grantCtx, expires: time.Now().Add(time.Hour)}
	g.seen.Store(time.Now().UnixMilli())
	chat.terminal = g
	_, err = db.Exec("UPDATE services SET maintenance_until=NULL WHERE id=1")
	check(err)
	for _, want := range []string{"queued", "planned"} {
		result, err := o.respond(ctx, chat, "/stack 1 start web", nil)
		check(err)
		if len(result.Sources) != 1 || !result.Sources[0].Automatic {
			t.Fatal(result)
		}
		check(db.QueryRow("SELECT state FROM operations WHERE id=$1", result.Sources[0].Plan).Scan(&status))
		if status != want {
			t.Fatal(status, result)
		}
		revoke()
	}
	check(db.QueryRow("SELECT state FROM operations WHERE id=$1", reply.Sources[0].Plan).Scan(&status))
	if status != "planned" {
		t.Fatal("old proposal changed", status)
	}
}
