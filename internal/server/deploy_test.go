package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"pilot/internal/operations"
	"pilot/internal/projects"
	"pilot/internal/secrets"
	"pilot/internal/testdb"
	"reflect"
	"strings"
	"testing"
)

func TestRollbackGuard(t *testing.T) {
	c := projects.Connector{Policy: projects.Policy{Rollback: true}}
	p := releasePlan{HostID: 5, Agent: "a", Scope: "scope", Before: "old"}
	old := p
	old.Target = p.Before
	if rollbackReason(c, p, &old) != "" {
		t.Fatal("valid rollback refused")
	}
	if rollbackReason(c, p, nil) == "" {
		t.Fatal("missing release")
	}
	p.Irreversible = true
	if rollbackReason(c, p, &old) == "" {
		t.Fatal("irreversible migration")
	}
	p.Irreversible = false
	old.Agent = "other"
	if rollbackReason(c, p, &old) == "" {
		t.Fatal("agent changed")
	}
}

func TestDeploymentOrderingAndQueue(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	e, err := operations.New(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	cfg := projects.Configuration{Policy: studioPolicy(), Origin: "https://git.example.test", Repo: labRepo, RepoID: 21}
	cfg.Secrets = nil
	config, _ := json.Marshal([]projects.Configuration{cfg})
	t.Setenv("PILOT_PROJECTS", string(config))
	x := executor{api: api{db: db}}
	c, err := x.project(ctx, "studio")
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO hosts(hostname) VALUES('pilot-lab-agent');
 INSERT INTO agents(id,host_id,certificate_hash,last_seen,capabilities) VALUES('agent',1,'hash',now(),ARRAY['compose.deploy.v1']);
 INSERT INTO docker_environments(host_id,local_id,available,collected_at,containers) VALUES(1,'local',true,now(),'[]')`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO project_settings(scope,allowed,automatic) VALUES($1,true,true)", scopeOf(c)); err != nil {
		t.Fatal(err)
	}
	policy, _ := json.Marshal(c.Policy)
	insert := func(run int64) {
		t.Helper()
		_, err = db.Exec(`INSERT INTO project_builds(project,origin,repo_id,run_id,attempt,sha,policy,status,digest,auto_revision,auto_scope,received_at)
 VALUES('studio',$1,21,$2,1,repeat('a',40),$3,'verified','sha256:'||repeat('b',64),1,$4,now()+$2::bigint*interval '1 second')`, c.Origin, run, policy, scopeOf(c))
		if err != nil {
			t.Fatal(err)
		}
	}
	insert(1)
	if _, err = db.Exec("INSERT INTO users(username,password_hash) VALUES('admin','unused')"); err != nil {
		t.Fatal(err)
	}
	o := observer{api: x.api, engine: e}
	principal := principal{user: 1, client: "chat", allow: grants{"deploy:plan": {"studio"}, "projects:read": {"studio"}}}
	review, err := o.read(ctx, principal, "deploy_plan", json.RawMessage(`{"resource":"studio"}`))
	if err != nil || len(review.Items) != 1 {
		t.Fatal(review, err)
	}
	var status string
	if err = db.QueryRow("SELECT state FROM assistant_review_status WHERE id=$1", review.Items[0]["resource"]).Scan(&status); err != nil || status != "planned" {
		t.Fatal(status, err)
	}
	if _, err = db.Exec("DELETE FROM assistant_reviews; DELETE FROM deployments WHERE state='planned'"); err != nil {
		t.Fatal(err)
	}
	first, err := x.review(ctx, c, injectionPlan{Run: 1, Attempt: 1, SHA: strings.Repeat("a", 40), Digest: "sha256:" + strings.Repeat("b", 64), Revision: 1, Pins: map[string]secrets.Pin{}})
	if err != nil {
		t.Fatal(err)
	}
	insert(2)
	again, err := x.review(ctx, c, first.injectionPlan)
	if err != nil || !reflect.DeepEqual(first, again) {
		t.Fatal("later build invalidated manual selection", err)
	}
	for range 2 {
		if err = x.schedule(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	var older, newer string
	var jobs int
	if err = db.QueryRow(`SELECT (SELECT state FROM deployments WHERE plan->>'run_id'='1'),(SELECT state FROM deployments WHERE plan->>'run_id'='2'),(SELECT count(*) FROM river_job WHERE kind='pilot.deploy')`).Scan(&older, &newer, &jobs); err != nil || older != "superseded" || newer != "queued" || jobs != 1 {
		t.Fatal(err, older, newer, jobs)
	}
	insert(3)
	if err = x.schedule(ctx, e); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("host lock", err)
	}
	if _, err = db.Exec("UPDATE deployments SET state='healthy' WHERE state='queued';UPDATE project_settings SET automatic=false,revision=2"); err != nil {
		t.Fatal(err)
	}
	if err = x.schedule(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err = db.QueryRow("SELECT state FROM deployments WHERE plan->>'run_id'='3'").Scan(&newer); err != nil || newer != "blocked" {
		t.Fatal("revocation", err, newer)
	}
}
