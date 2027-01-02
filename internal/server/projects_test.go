package server

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"pilot/internal/projects"
	"pilot/internal/secrets"
	"pilot/internal/testdb"
)

const testRepo = "team/studio"

func studioPolicy() projects.Policy {
	return projects.Policy{Name: "studio", Host: "test-agent", Stack: "studio", Branch: "main", Workflow: "build", Service: "studio", Image: "registry:5000/team/studio", Secrets: map[string]string{"API_KEY": "secret://studio/api-key"}}
}

func TestVerifiedBuild(t *testing.T) {
	db := testdb.Open(t)
	a := api{db: db}
	sha := strings.Repeat("a", 40)
	key := bytes.Repeat([]byte("k"), 32)
	repo := projects.Repository{ID: 1, Name: "team/studio"}
	run := projects.Run{ID: 7, SHA: sha, Branch: "main", Repository: repo, Path: "build.yml@refs/heads/main", Event: "push", Status: "completed", Conclusion: "success"}
	event := projects.Event{Repository: repo, Action: "completed", Run: run}
	event.Workflow.Path = ".gitea/workflows/build.yml"
	c := projects.Connector{Policy: studioPolicy(), Repository: repo, Token: "read-only"}
	hash := func(s string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(s))) }
	config := `{"config":{"Labels":{"org.opencontainers.image.revision":"` + sha + `"}}}`
	manifest := `{"schemaVersion":2,"config":{"digest":"` + hash(config) + `"},"layers":[{"digest":"` + hash("layer") + `"}]}`
	digest := hash(manifest)
	bad := false
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v2/") {
			if r.Header.Get("Authorization") != "" {
				t.Error("Git token in registry")
			}
			switch r.URL.Path {
			case "/v2/team/studio/manifests/" + digest:
				if !bad {
					fmt.Fprint(w, manifest)
				}
			case "/v2/team/studio/blobs/" + hash(config):
				fmt.Fprint(w, config)
			default:
				t.Error(r.URL.Path)
			}
			return
		}
		if r.Header.Get("Authorization") != "token read-only" {
			t.Error("missing access token")
		}
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/repos/"+repo.Name)
		out := json.NewEncoder(w)
		switch path {
		case "":
			out.Encode(repo)
		case "/actions/runs/7", "/actions/runs/8", "/actions/runs/9":
			out.Encode(event.Run)
		case "/git/commits/" + sha:
			out.Encode(map[string]string{"sha": sha})
		case "/contents/.pilot/pilot.yml", "/contents/.pilot/compose.yml":
			if r.URL.Query().Get("ref") != sha {
				t.Error("read mutable branch")
			}
			body := "version: 1\nname: studio\ndeploy: {host: test-agent, stack: studio, compose: compose.yml, triggers: [{event: build.success, workflow: build, branch: main}]}\nsecrets: {API_KEY: secret://studio/api-key}"
			if strings.HasSuffix(path, "compose.yml") {
				body = "services:\n  studio:\n    image: " + c.Image + "\n    environment:\n      API_KEY: ${API_KEY}"
			}
			out.Encode(map[string]string{"path": strings.TrimPrefix(path, "/contents/"), "type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(body))})
		case "/actions/runs/7/artifacts", "/actions/runs/8/artifacts":
			fmt.Fprintf(w, `{"total_count":1,"artifacts":[{"id":11,"name":"pilot-release","workflow_run":{"repository_id":1,"id":%d,"head_sha":"%s"}}]}`, event.Run.ID, sha)
		case "/actions/artifacts/11/zip":
			z := zip.NewWriter(w)
			f, _ := z.Create("release.json")
			fmt.Fprintf(f, `{"sha":"%s","run_id":%d,"image":"%s","digest":"%s"}`, sha, event.Run.ID, c.Image, digest)
			z.Close()
		default:
			t.Error(path)
		}
	}))
	defer fixture.Close()
	previous := http.DefaultTransport
	http.DefaultTransport = fixture.Client().Transport
	defer func() { http.DefaultTransport = previous }()
	c.Origin = fixture.URL
	c.Image = strings.TrimPrefix(c.Origin, "https://") + "/team/studio"
	send := func(kind string, code int, status string) {
		t.Helper()
		body, _ := json.Marshal(event)
		mac := hmac.New(sha256.New, key)
		mac.Write(body)
		req := httptest.NewRequest("POST", "/", bytes.NewReader(body))
		req.Header.Set("X-Gitea-Signature", hex.EncodeToString(mac.Sum(nil)))
		req.Header.Set("X-Gitea-Event", kind)
		w := httptest.NewRecorder()
		a.workflow(w, req, c, key)
		if w.Code != code || !strings.Contains(w.Body.String(), status) {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	send("workflow_job", 400, "")
	event.Run.Branch = "other"
	send("workflow_run", 409, "")
	event.Run = run
	send("workflow_run", 200, "verified")
	bad = true
	send("workflow_run", 200, "verified")
	event.Run.ID = 8
	send("workflow_run", 200, "blocked")
	event.Run.ID = 9
	event.Run.Conclusion = "failure"
	send("workflow_run", 200, "failed")
	var total, verified int
	if err := db.QueryRow("SELECT count(*),count(*) FILTER(WHERE digest=$1 AND sha=$2) FROM project_builds", digest, sha).Scan(&total, &verified); err != nil || total != 3 || verified != 1 {
		t.Fatal(err, total, verified)
	}
}

func TestReleasePreview(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	a := api{db: db}
	c := projects.Connector{Policy: studioPolicy(), Origin: "https://git.test", Repository: projects.Repository{ID: 1, Name: testRepo}}
	c.Port = 9000
	c.Publish = 19000
	policy, _ := json.Marshal(c.Policy)
	digest := "sha256:" + strings.Repeat("b", 64)
	_, err := db.Exec(`INSERT INTO project_builds(project,origin,repo_id,run_id,attempt,sha,policy,status,digest)
 VALUES('studio','https://git.test',1,5,0,repeat('a',40),$1,'verified',$2)`, policy, digest)
	if err != nil {
		t.Fatal(err)
	}
	view, err := a.projectView(ctx, c)
	if err != nil || len(view["blockers"].([]string)) != 2 {
		t.Fatal(view, err)
	}
	_, err = db.Exec(`INSERT INTO hosts(hostname) VALUES('test-agent');
 INSERT INTO agents(id,host_id,certificate_hash,last_seen) VALUES('agent',1,'hash',now());
 INSERT INTO host_samples(host_id,collected_at,address,metrics) VALUES(1,now(),'192.0.2.1','{"network":{"listeners_available":true,"listeners":[{"port":19000,"protocol":"tcp"}]}}');
 INSERT INTO docker_environments(host_id,local_id,available,collected_at,containers) VALUES(1,'local',true,now(),'[]');
 INSERT INTO secrets(id,ref,ciphertext,version) VALUES('key','secret://studio/api-key','PRIVATE',4)`)
	if err != nil {
		t.Fatal(err)
	}
	view, err = a.projectView(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(view)
	if !strings.Contains(string(raw), "The requested TCP port is already in use.") || !strings.Contains(string(raw), "@"+digest) || !strings.Contains(string(raw), `"API_KEY":4`) || strings.Contains(string(raw), "PRIVATE") {
		t.Fatal(string(raw))
	}
	c.Stack = "different"
	view, err = a.projectView(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(view)
	if strings.Contains(string(raw), `"compose":`) || !strings.Contains(string(raw), `"current_policy":false`) {
		t.Fatal(string(raw))
	}
}

func TestConfiguredRepository(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	if err := Bootstrap(ctx, db, "test-password-3"); err != nil {
		t.Fatal(err)
	}
	v, err := secrets.Open(ctx, db, filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PILOT_PROJECTS", `[{"name":"web","origin":"https://git.example.test","repo":"team/web","repo_id":13,"workflow":"build","branch":"main","stack":"web","host":"dc1","service":"web","image":"registry.test/team/web","secrets":{"DB":"secret://web/db"}}]`)
	router := Router(db, fstest.MapFS{}, nil, nil, v)
	call(t, router, "GET", "projects", "", "", 401)
	token := call(t, router, "POST", "login", `{"username":"admin","password":"test-password-3"}`, "", 200)["token"].(string)
	view := func() string {
		req := httptest.NewRequest("GET", "/api/projects", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != 200 || strings.Contains(w.Body.String(), "SENSITIVE") {
			t.Fatal("invalid preview", w.Code)
		}
		return w.Body.String()
	}
	if !strings.Contains(view(), "credenziali") {
		t.Fatal("missing connector credentials")
	}
	for _, ref := range []string{"git-web/hook", "git-web/reader", "web/db"} {
		_, err = v.Apply(ctx, 1, "", "create", secrets.Change{Ref: "secret://" + ref, Value: strings.Repeat("SENSITIVE", 5)})
		if err != nil {
			t.Fatal(err)
		}
	}
	if raw := view(); !strings.Contains(raw, `"DB":1`) || strings.Contains(raw, "credenziali") {
		t.Fatal(raw)
	}
	call(t, router, "POST", "projects/web/gitea", "{}", "", 403)
	call(t, router, "POST", "projects/other/gitea", "{}", "", 404)
	if _, err = v.ProjectCredential(ctx, "web", "db"); err == nil {
		t.Fatal("read application secret via connector")
	}
}

func TestProjectInjection(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	a := api{db: db}
	if err := Bootstrap(ctx, db, "test-password-3"); err != nil {
		t.Fatal(err)
	}
	v, err := secrets.Open(ctx, db, filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PILOT_PROJECTS", "[]")
	router := Router(db, fstest.MapFS{}, nil, nil, v)
	token := call(t, router, "POST", "login", `{"username":"admin","password":"test-password-3"}`, "", 200)["token"].(string)
	config := projects.Configuration{Policy: studioPolicy(), Origin: "https://git.example.test", Repo: testRepo, RepoID: 13}
	config.Name = "sample"
	config.Secrets["API_KEY"] = "secret://sample/api-key"
	config.Image = "registry.example.test/team/studio"
	raw, _ := json.Marshal(config)
	call(t, router, "POST", "projects", string(raw), token, 400)
	if _, err = db.Exec("INSERT INTO project_configs(name,config) VALUES($1,$2)", config.Name, raw); err != nil {
		t.Fatal(err)
	}
	call(t, router, "PUT", "projects/sample", `{"allowed":true}`, token, 200)
	call(t, router, "PUT", "projects/sample", `{"allowed":true}`, token, 409)
	c, err := a.project(ctx, "sample")
	if err != nil {
		t.Fatal(err)
	}
	policy, _ := json.Marshal(c.Policy)
	plan := injectionPlan{Run: 3, Revision: 1, SHA: strings.Repeat("a", 40), Digest: "sha256:" + strings.Repeat("b", 64)}
	_, err = db.Exec(`INSERT INTO project_builds(project,origin,repo_id,run_id,attempt,sha,policy,status,digest)
 VALUES('sample','https://git.example.test',13,3,0,$1,$2,'verified',$3)`, plan.SHA, policy, plan.Digest)
	if err != nil {
		t.Fatal(err)
	}
	const value = "literal $HOME = 'spaces'\nsecond line"
	id, err := v.Apply(ctx, 1, "", "create", secrets.Change{Ref: "secret://sample/api-key", Value: value})
	if err != nil {
		t.Fatal(err)
	}
	plan.Pins, err = projectPins(ctx, db, c, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(plan)
	call(t, router, "POST", "projects/sample/injection", string(raw), "", 401)
	result := call(t, router, "POST", "projects/sample/injection", string(raw), token, 200)
	if len(result) != 2 || result["verified"] != true {
		t.Fatal("unexpected response")
	}
	var retained []byte
	err = a.withReleaseEnvironment(ctx, v, c, plan, func(env [][]byte) error {
		retained = env[0]
		if os.Getenv("PILOT_TEST_INJECTION_DOCKER") == "1" {
			cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--pull=never", "--network=none", "--read-only", "--cap-drop=ALL", "--user=node", "--env", "API_KEY", "-i", "node:24-bookworm-slim", "node", "-e", `process.exit(process.env.API_KEY===require("fs").readFileSync(0,"utf8")?0:1)`)
			cmd.Env = append(os.Environ(), string(env[0]))
			cmd.Stdin = strings.NewReader(value)
			if err := cmd.Run(); err != nil {
				return err
			}
		}
		cmd := exec.Command("/bin/sh", "-c", `test "$API_KEY" = "$EXPECTED"`)
		cmd.Env = []string{string(env[0]), "EXPECTED=" + value}
		return cmd.Run()
	})
	if err != nil || !bytes.Equal(retained, make([]byte, len(retained))) {
		t.Fatal("injection or cleanup failed", err)
	}
	_, err = v.Apply(ctx, 1, id, "rotate", secrets.Change{Revision: 1, Value: "new"})
	if err != nil {
		t.Fatal(err)
	}
	call(t, router, "POST", "projects/sample/injection", string(raw), token, 409)
	plan.Pins["API_KEY"] = secrets.Pin{ID: id, Ref: "secret://other/key", Version: 2}
	raw, _ = json.Marshal(plan)
	call(t, router, "POST", "projects/sample/injection", string(raw), token, 409)
	call(t, router, "PUT", "projects/sample", `{"revision":1,"variable":"API_KEY","secret_id":"other"}`, token, 403)
	_, err = db.Exec(`INSERT INTO hosts(hostname) VALUES('test-agent'),('test-agent');
 INSERT INTO agents(id,host_id,certificate_hash) VALUES('current',1,'hash');
 INSERT INTO docker_environments(host_id,local_id,available,collected_at,containers) VALUES(1,'local',true,now(),'[]')`)
	if err != nil {
		t.Fatal(err)
	}
	other, err := v.Apply(ctx, 1, "", "create", secrets.Change{Ref: "secret://shared/api", Value: "shared"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("INSERT INTO secret_bindings(secret_id,env_id,stack,service,variable) VALUES($1,1,'studio','studio','SOURCE')", other)
	if err != nil {
		t.Fatal(err)
	}
	call(t, router, "PUT", "projects/sample", `{"revision":1,"variable":"API_KEY","secret_id":"`+other+`"}`, token, 200)
	choices, err := sources(ctx, db, c)
	if err != nil {
		t.Fatal(err)
	}
	plan.Pins, err = projectPins(ctx, db, c, choices)
	if err != nil || plan.Pins["API_KEY"].ID != other {
		t.Fatal("source not updated", err)
	}
	plan.Revision = 2
	raw, _ = json.Marshal(plan)
	call(t, router, "POST", "projects/sample/injection", string(raw), token, 200)
	// A replacement with the same hostname must not inherit the removed agent's bindings.
	if _, err = db.Exec("DELETE FROM agents WHERE id='current'; INSERT INTO agents(id,host_id,certificate_hash) VALUES('replacement',2,'new-hash')"); err != nil {
		t.Fatal(err)
	}
	call(t, router, "POST", "projects/sample/injection", string(raw), token, 409)
	if _, err = db.Exec("DELETE FROM agents WHERE id='replacement'; INSERT INTO agents(id,host_id,certificate_hash) VALUES('current',1,'hash')"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("DELETE FROM secret_bindings"); err != nil {
		t.Fatal(err)
	}
	call(t, router, "POST", "projects/sample/injection", string(raw), token, 409)
}

func TestImportFromRepository(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t)
	t.Setenv("PILOT_PROJECTS", "")
	if err := Bootstrap(ctx, db, "test-password-3"); err != nil {
		t.Fatal(err)
	}
	v, err := secrets.Open(ctx, db, filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 40)
	var remote []map[string]any
	var signing string
	var creates, updates int
	denied := false
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token fixture-token" {
			t.Error("wrong credential")
		}
		switch r.URL.Path {
		case "/api/v1/repos/team/bank":
			fmt.Fprint(w, `{"id":7,"full_name":"team/bank"}`)
		case "/api/v1/repos/team/bank/hooks", "/api/v1/repos/team/bank/hooks/19":
			if denied {
				w.WriteHeader(403)
				return
			}
			switch r.Method {
			case "GET":
				if strings.HasSuffix(r.URL.Path, "/19") && len(remote) == 1 {
					json.NewEncoder(w).Encode(remote[0])
					return
				}
				if len(remote) == 0 {
					fmt.Fprint(w, "[]")
				} else {
					json.NewEncoder(w).Encode(remote)
				}
				return
			case "DELETE":
				if !strings.HasSuffix(r.URL.Path, "/19") {
					t.Error("wrong hook")
				}
				remote = nil
				w.WriteHeader(204)
				return
			case "POST":
				creates++
			case "PATCH":
				if !strings.HasSuffix(r.URL.Path, "/19") {
					t.Error("wrong hook")
				}
				updates++
			default:
				t.Errorf("unexpected method %s", r.Method)
				return
			}
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil {
				t.Error("invalid webhook")
				return
			}
			cfg := body["config"].(map[string]any)
			key := cfg["secret"].(string)
			if len(key) < 32 || key == "fixture-token" || signing != "" && signing != key {
				t.Error("invalid signing key")
			}
			signing = key
			delete(cfg, "secret")
			body["type"] = "gitea"
			body["id"] = 19
			remote = []map[string]any{body}
			if r.Method == "POST" {
				w.WriteHeader(201)
			}
			json.NewEncoder(w).Encode(body)
		case "/api/v1/user/repos":
			fmt.Fprint(w, `[{"id":7,"full_name":"team/bank","default_branch":"master"}]`)
		case "/api/v1/repos/team/bank/branches":
			fmt.Fprintf(w, `[{"name":"master","commit":{"id":"%s"}}]`, sha)
		case "/api/v1/repos/team/bank/contents/.pilot":
			fmt.Fprint(w, `[{"name":"production","type":"dir"},{"name":"broken","type":"dir"}]`)
		default:
			path := strings.TrimPrefix(r.URL.Path, "/api/v1/repos/team/bank/contents/")
			data, err := os.ReadFile("../../docs/examples/bank/" + path)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			if strings.HasSuffix(path, "/pilot.yml") {
				data = append(data, []byte("\nvariables:\n  LOG_LEVEL: {label: Livello di log}\n  TZ: {}\n")...)
			}
			if strings.HasSuffix(path, "/compose.yml") {
				data = bytes.Replace(data, []byte("    environment:"), []byte("    environment:\n      TZ: ${TZ}\n      LOG_LEVEL: ${LOG_LEVEL}"), 1)
			}
			if sha[0] == 'b' {
				data = bytes.ReplaceAll(data, []byte("thinkpad"), []byte("other"))
			}
			json.NewEncoder(w).Encode(map[string]string{"path": path, "type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString(data)})
		}
	}))
	defer fixture.Close()
	old := http.DefaultTransport
	http.DefaultTransport = fixture.Client().Transport
	defer func() { http.DefaultTransport = old }()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = v.SaveIntegration(ctx, tx, 1, secrets.GiteaRef, "fixture-token"); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("UPDATE pilot_setup SET settings=jsonb_build_object('PILOT_GITEA_URL',$1::text,'url','https://pilot.example.org/')", fixture.URL); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	router := Router(db, fstest.MapFS{}, nil, nil, v)
	call(t, router, "GET", "schemas/pilot.json", "", "", 200)
	token := call(t, router, "POST", "login", `{"username":"admin","password":"test-password-3"}`, "", 200)["token"].(string)
	inspect := call(t, router, "POST", "repositories/inspect", `{"repo_id":7,"branch":"master"}`, token, 200)
	if len(inspect["choices"].([]any)) != 1 {
		t.Fatal(inspect)
	}
	body := func() string {
		return fmt.Sprintf(`{"repo_id":7,"branch":"master","environment":"production","sha":"%s"}`, sha)
	}
	before := body()
	created := call(t, router, "POST", "projects", strings.Replace(before, "{", `{"automatic":true,`, 1), token, 200)
	imported, err := (api{db: db}).project(ctx, "bank")
	if err != nil {
		t.Fatal(err)
	}
	initial, err := settings(ctx, db, imported)
	if err != nil || !initial.Allowed || !initial.Automatic {
		t.Fatal(initial, err)
	}
	hook := created["webhook"].(map[string]any)
	if hook["registered"] != true || hook["url"] != "https://pilot.example.org/api/projects/bank/gitea" || creates != 1 {
		t.Fatal(hook)
	}
	if strings.Contains(fmt.Sprint(created), signing) {
		t.Fatal("exposed signing key")
	}
	if _, err := v.ProjectCredential(ctx, "bank", "reader"); err == nil {
		t.Fatal("copied token")
	}
	call(t, router, "POST", "projects/bank/gitea", "{}", "", 403)
	req := httptest.NewRequest("POST", "/api/projects/bank/gitea", strings.NewReader(`{"action":"requested","repository":{"id":7,"full_name":"team/bank"}}`))
	mac := hmac.New(sha256.New, []byte(signing))
	mac.Write([]byte(`{"action":"requested","repository":{"id":7,"full_name":"team/bank"}}`))
	req.Header.Set("X-Gitea-Signature", hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("X-Gitea-Event", "workflow_run")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != 204 {
		t.Fatal("signed webhook", res.Code)
	}

	call(t, router, "POST", "projects", before, token, 409)
	if imported.Variables["LOG_LEVEL"].Label != "Livello di log" || len(imported.Variables) != 2 {
		t.Fatal(imported.Variables)
	}
	call(t, router, "PUT", "projects/bank", `{"revision":1,"variables":{"DATABASE_URL":"oops","TZ":"UTC"}}`, token, 400)
	call(t, router, "PUT", "projects/bank", `{"revision":1,"variables":{"LOG_LEVEL":"","TZ":"UTC"}}`, token, 400)
	call(t, router, "PUT", "projects/bank", `{"revision":1,"variables":{"LOG_LEVEL":"info","TZ":"Europe/Rome"}}`, token, 200)
	call(t, router, "PUT", "projects/bank", `{"allowed":true,"revision":1}`, token, 409)
	call(t, router, "PUT", "projects/bank", `{"allowed":true,"revision":2}`, token, 200)
	sha = strings.Repeat("b", 40)
	call(t, router, "POST", "projects", before, token, 409)
	call(t, router, "POST", "projects", body(), token, 200)
	if creates != 1 || updates != 1 {
		t.Fatal("duplicate webhook")
	}
	denied = true
	failed := call(t, router, "POST", "projects/bank/webhook", "{}", token, 200)
	if failed["registered"] != false || !strings.Contains(fmt.Sprint(failed["issue"]), "write:repository") {
		t.Fatal(failed)
	}
	denied = false
	if _, err = db.Exec(`UPDATE pilot_setup SET settings=settings||'{"url":"https://new.example.org"}'::jsonb`); err != nil {
		t.Fatal(err)
	}
	moved := call(t, router, "POST", "projects/bank/webhook", "{}", token, 200)
	if moved["url"] != "https://new.example.org/api/projects/bank/gitea" || moved["registered"] != true || creates != 1 || updates != 2 {
		t.Fatal(moved)
	}

	c, err := (api{db: db}).project(ctx, "bank")
	if err != nil || len(c.Services) != 2 || c.Host != "other" {
		t.Fatal(c, err)
	}
	if grants, err := settings(ctx, db, c); err != nil || grants.Allowed || grants.Values["LOG_LEVEL"] != "info" || grants.Values["TZ"] != "Europe/Rome" {
		t.Fatal("unexpected grants")
	}
	// Even with automatic deployment enabled, manual recovery is idempotent and never schedules a deployment.
	call(t, router, "PUT", "projects/bank", `{"revision":1,"allowed":true,"automatic":true}`, token, 200)
	digest := "sha256:" + strings.Repeat("c", 64)
	result := projects.Result{Status: "verified", Digest: digest, Digests: map[string]string{"backend": digest, "frontend": digest}}
	run := projects.Run{ID: 40, Attempt: 1, SHA: sha}
	for range 2 {
		if err := (api{db: db}).saveCheckedBuild(ctx, c, run, result); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM project_builds WHERE project='bank' AND auto_revision IS NULL AND status='verified'").Scan(&count); err != nil || count != 1 {
		t.Fatal(err, count)
	}
	if _, err := v.Apply(ctx, 1, "", "create", secrets.Change{Ref: "secret://bank/database-url", Value: "private"}); err != nil {
		t.Fatal(err)
	}
	a := api{db: db}
	view, err := a.projectView(ctx, c)
	if err != nil || view["variable_values"].(map[string]string)["TZ"] != "Europe/Rome" {
		t.Fatal(err)
	}
	plan := injectionPlan{Run: 40, Attempt: 1, SHA: run.SHA, Digest: digest, Revision: 2, Pins: view["pins"].(map[string]secrets.Pin)}
	for range 2 {
		err = a.withReleaseEnvironment(ctx, v, c, plan, func(env [][]byte) error {
			values := map[string]bool{}
			for _, pair := range env {
				values[string(pair)] = true
			}
			if len(values) != 3 || !values["DATABASE_URL=private"] || !values["TZ=Europe/Rome"] || !values["LOG_LEVEL=info"] {
				t.Fatal("missing variable or secret")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	call(t, router, "PUT", "projects/bank", `{"revision":2,"variables":{"LOG_LEVEL":"debug","TZ":"UTC"}}`, token, 200)
	if err = a.withReleaseEnvironment(ctx, v, c, plan, func([][]byte) error { return nil }); err != secrets.ErrStale {
		t.Fatal("stale plan accepted", err)
	}
	run.SHA = strings.Repeat("f", 40)
	if (api{db: db}).saveCheckedBuild(ctx, c, run, result) == nil {
		t.Fatal("conflicting release accepted")
	}

	index := call(t, router, "GET", "repositories", "", token, 200)
	row := index["projects"].([]any)[0].(map[string]any)
	if row["scope"] != scopeOf(c) || row["environment"] != "production" {
		t.Fatal(row)
	}
	unlink := func(scope string, expected int) {
		t.Helper()
		req := httptest.NewRequest("DELETE", "/api/projects/bank", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("If-Match", scope)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != expected {
			t.Fatal(res.Code, res.Body.String())
		}
	}
	unlink("stale", 409)
	if _, err = db.Exec(`WITH target AS (INSERT INTO hosts(hostname) VALUES('other') RETURNING id)
 INSERT INTO deployments(id,project,scope,host_id,stack,plan,state)
 SELECT gen_random_uuid(),'bank',$1,id,'bank','{}','running' FROM target`, scopeOf(c)); err != nil {
		t.Fatal(err)
	}
	unlink(scopeOf(c), 409)
	if len(remote) != 1 {
		t.Fatal("hook removed prematurely")
	}
	if _, err = db.Exec("UPDATE deployments SET state='healthy' WHERE project='bank'"); err != nil {
		t.Fatal(err)
	}
	unlink(scopeOf(c), 200)
	if len(remote) != 0 {
		t.Fatal("hook retained")
	}
	for _, table := range []string{"project_configs", "project_webhooks", "project_builds", "deployments", "project_settings"} {
		if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Errorf("%s still has %d records: %v", table, count, err)
		}
	}
	if _, err := v.GiteaToken(ctx); err != nil {
		t.Fatal(err)
	}
	unlink(scopeOf(c), 409)

}
