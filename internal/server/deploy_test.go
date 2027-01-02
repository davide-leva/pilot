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
	cfg := projects.Configuration{Policy: studioPolicy(), Origin: "https://git.example.test", Repo: testRepo, RepoID: 21}
	cfg.Secrets = nil
	config, _ := json.Marshal([]projects.Configuration{cfg})
	t.Setenv("PILOT_PROJECTS", string(config))
	x := executor{api: api{db: db}}
	c, err := x.project(ctx, "studio")
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO hosts(hostname) VALUES('test-agent');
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

func TestAutomaticComposeChange(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t)
	e, err := operations.New(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	x := executor{api: api{db: db}}
	cfg := projects.Configuration{Policy: studioPolicy(), Origin: "https://git.example.test", Repo: testRepo, RepoID: 21}
	cfg.Imported = true
	cfg.Environment = "prod"
	cfg.Secrets = nil
	cfg.Variables = map[string]projects.Variable{"MODE": {Label: "Mode"}, "DEPLOY_PORT": {}}
	ports := []string{"${DEPLOY_PORT}:8080"}
	env := map[string]string{"MODE": "${MODE}"}
	cfg.Services = map[string]projects.ServiceSpec{"studio": {Image: cfg.Image, Ports: ports, Environment: env}}
	raw, _ := json.Marshal(cfg)
	if _, err = db.Exec("INSERT INTO project_configs(name,config) VALUES('studio',$1)", raw); err != nil {
		t.Fatal(err)
	}
	c, err := x.project(ctx, "studio")
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO hosts(hostname) VALUES('test-agent');
 INSERT INTO agents(id,host_id,certificate_hash,last_seen,capabilities) VALUES('agent',1,'hash',now(),ARRAY['compose.deploy.v3']);
 INSERT INTO host_samples(host_id,collected_at,address,metrics) VALUES(1,now(),'192.0.2.1','{"network":{"listeners_available":true,"listeners":[]}}');
 INSERT INTO docker_environments(host_id,local_id,available,collected_at,containers) VALUES(1,'local',true,now(),'[]')`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO project_settings(scope,project,allowed,automatic,variable_values) VALUES($1,'studio',true,true,'{"MODE":"prod","DEPLOY_PORT":"9080"}')`, scopeOf(c)); err != nil {
		t.Fatal(err)
	}
	cfg.Services["studio"] = projects.ServiceSpec{Image: c.Image, Ports: ports, Environment: env, Volumes: []any{"./data:/data"}}
	digest := "sha256:" + strings.Repeat("b", 64)
	delivery := func(run int64, policy projects.Policy) {
		t.Helper()
		err := x.storeBuild(ctx, c, projects.Run{ID: run, Attempt: 1, SHA: strings.Repeat("a", 40)}, projects.Result{Status: "verified", Digest: digest, Digests: map[string]string{"studio": digest}, Candidate: &policy}, projectSettings{Revision: 1, Allowed: true, Automatic: true})
		if err != nil {
			t.Fatal(err)
		}
	}
	delivery(5, cfg.Policy)
	if err = x.schedule(ctx, e); err != nil {
		t.Fatal(err)
	}
	updated, err := x.project(ctx, c.Name)
	if err != nil || len(updated.Services["studio"].Volumes) != 1 {
		t.Fatal(updated, err)
	}
	grants, err := settings(ctx, db, updated)
	if err != nil || !grants.Automatic || !grants.Allowed || grants.Values["MODE"] != "prod" {
		t.Fatal(grants, err)
	}
	// A second delivery started verification before the first activation.
	delivery(6, cfg.Policy)
	if err = x.schedule(ctx, e); err != nil {
		t.Fatal(err)
	}
	if err = x.schedule(ctx, e); err != nil {
		t.Fatal(err)
	}
	var state, msg string
	if err = db.QueryRow("SELECT state,message FROM deployments WHERE project='studio' AND plan->>'run_id'='6' AND plan->'published_ports'->>'studio'='9080'").Scan(&state, &msg); err != nil || state != "queued" {
		t.Fatal(err, state, msg)
	}
	if err = x.schedule(ctx, e); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}
