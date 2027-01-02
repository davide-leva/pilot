package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"go.yaml.in/yaml/v3"
	"pilot/internal/secrets"
	"pilot/internal/testdb"
)

func TestGitLabIntegration(t *testing.T) {
	ctx := t.Context()
	db := testdb.Open(t)
	t.Setenv("PILOT_PROJECTS", "")
	if err := Bootstrap(ctx, db, "test-password-3"); err != nil {
		t.Fatal(err)
	}
	v, err := secrets.Open(ctx, db, t.TempDir()+"/key")
	if err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 40)
	config := fmt.Sprintf(`{"config":{"Labels":{"org.opencontainers.image.revision":"%s"}}}`, sha)
	hash := func(s string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(s))) }
	manifest := fmt.Sprintf(`{"schemaVersion":2,"config":{"digest":"%s"},"layers":[{"digest":"%s"}]}`, hash(config), hash("layer"))
	var hook object
	var key string
	const repo = "org/team/app"
	const project = `{"id":7,"path_with_namespace":"org/team/app"}`
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if strings.HasPrefix(r.URL.Path, "/api/v4/") && auth != "Bearer gl-fixture" {
			t.Error("wrong GitLab auth")
			w.WriteHeader(401)
			return
		}
		image := r.Host + "/" + repo
		switch path := strings.TrimPrefix(r.URL.Path, "/api/v4/projects/7"); path {
		case "/api/v4/user":
			fmt.Fprint(w, `{"id":1,"username":"admin"}`)
		case "/api/v4/projects":
			fmt.Fprint(w, `[{"id":7,"path_with_namespace":"org/team/app","default_branch":"main","visibility":"private"}]`)
		case "":
			fmt.Fprintf(w, `{"id":7,"path_with_namespace":"org/team/app","container_registry_image_prefix":"%s"}`, image)
		case "/repository/branches":
			fmt.Fprintf(w, `[{"name":"main","commit":{"id":"%s"}}]`, sha)
		case "/repository/branches/main":
			fmt.Fprintf(w, `{"name":"main","commit":{"id":"%s"}}`, sha)
		case "/repository/commits/" + sha:
			fmt.Fprintf(w, `{"id":"%s"}`, sha)
		case "/repository/tree":
			fmt.Fprint(w, `[{"type":"tree","name":"prod"}]`)
		case "/repository/files/.pilot/prod/pilot.yml/raw":
			if r.URL.Query().Get("ref") != sha || !strings.Contains(r.URL.EscapedPath(), "%2F") {
				t.Error("unbound file read")
			}
			fmt.Fprint(w, "version: 1\nname: app\nprivate_registry: true\ndeploy:\n  host: apps\n  stack: app\n  compose: compose.yml\n  triggers:\n    - event: build.success\n      workflow: build\n      branch: main\n")
		case "/repository/files/.pilot/prod/compose.yml/raw":
			fmt.Fprintf(w, "services:\n  web:\n    image: %s\n", image)
		case "/hooks", "/hooks/42":
			switch r.Method {
			case "GET":
				if hook == nil {
					fmt.Fprint(w, "[]")
				} else if path == "/hooks" {
					json.NewEncoder(w).Encode([]object{hook})
				} else {
					json.NewEncoder(w).Encode(hook)
				}
			case "POST", "PUT":
				if err := json.NewDecoder(r.Body).Decode(&hook); err != nil {
					t.Error(err)
					return
				}
				if r.Method == "POST" {
					w.WriteHeader(201)
				} else if key != hook["token"] {
					t.Error("key changed")
				}
				key = hook["token"].(string)
				delete(hook, "token")
				hook["id"] = 42
				json.NewEncoder(w).Encode(hook)
			case "DELETE":
				hook = nil
				w.WriteHeader(204)
			}
		case "/pipelines":
			fmt.Fprintf(w, `[{"id":15,"ref":"main","sha":"%s","status":"success","source":"push"}]`, sha)
		case "/pipelines/15":
			fmt.Fprintf(w, `{"id":15,"project_id":7,"ref":"main","sha":"%s","status":"success","source":"push"}`, sha)
		case "/pipelines/15/jobs":
			fmt.Fprintf(w, `[{"id":99,"ref":"main","name":"build","status":"success","pipeline":{"id":15},"commit":{"id":"%s"}}]`, sha)
		case "/jobs/99/artifacts/release.json":
			http.NotFound(w, r)
		case "/jobs/99/artifacts/pilot-artifact/release.json":
			fmt.Fprintf(w, `{"run_id":15,"sha":"%s","image":"%s","digest":"%s"}`, sha, image, hash(manifest))
		case "/jwt/auth":
			if auth == "" {
				w.WriteHeader(401)
				return
			}
			user, password, ok := r.BasicAuth()
			if !ok || user != "admin" || password != "gl-fixture" || r.URL.Query().Get("scope") != "repository:"+repo+":pull" {
				t.Error("wrong registry exchange")
			}

			fmt.Fprint(w, `{"token":"pull"}`)
		case "/v2/" + repo + "/manifests/" + hash(manifest):
			if auth == "" {
				w.WriteHeader(401)
				return
			}
			if auth != "Bearer pull" {
				t.Error("leaked token")
			}
			fmt.Fprint(w, manifest)
		case "/v2/" + repo + "/blobs/" + hash(config):
			fmt.Fprint(w, config)
		case "/repository/files/.gitlab-ci.yml":
			w.WriteHeader(404)
		case "/repository/commits":
			var req struct{ Actions []struct{ Content string } }
			if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Actions) != 1 || !strings.Contains(req.Actions[0].Content, "CI_PIPELINE_ID") || strings.Contains(req.Actions[0].Content, "gl-fixture") {
				t.Error("bad workflow")
			}
			w.WriteHeader(201)
		case "/merge_requests":
			w.WriteHeader(201)
			fmt.Fprintf(w, `{"web_url":"https://%s/org/team/app/-/merge_requests/3"}`, r.Host)
		default:
			t.Error(r.Method, path)
			http.NotFound(w, r)
		}
	}))
	defer fixture.Close()
	old := http.DefaultTransport
	http.DefaultTransport = fixture.Client().Transport
	defer func() { http.DefaultTransport = old }()
	if _, err := db.Exec(`UPDATE pilot_setup SET settings='{"url":"https://pilot.example.org"}'`); err != nil {
		t.Fatal(err)
	}
	router := Router(db, fstest.MapFS{}, nil, nil, v)
	token := call(t, router, "POST", "login", `{"username":"admin","password":"test-password-3"}`, "", 200)["token"].(string)
	post := func(path, body string) map[string]any { return call(t, router, "POST", path, body, token, 200) }
	rev := call(t, router, "GET", "setup", "", token, 200)["revision"]
	setup := post("setup/options", fmt.Sprintf(`{"section":"gitlab","url":"%s","token":"gl-fixture","revision":%v}`, fixture.URL, rev))
	if strings.Contains(fmt.Sprint(setup), "gl-fixture") {
		t.Fatal("token exposed")
	}
	idx := call(t, router, "GET", "repositories", "", token, 200)
	if idx["gitlab"] != true || !strings.Contains(fmt.Sprint(idx), repo) {
		t.Fatal(idx)
	}
	pipeline := fmt.Sprintf(`{"GitLab":true,"Origin":"%s","Repo":"org/team/app","RepoID":7,"Workflow":"build","Branch":"main","Package":"api","Checks":"go","Platform":"linux/amd64","Dockerfile":"Dockerfile","Context":"."}`, fixture.URL)
	call(t, router, "POST", "repositories/pipeline/preview", strings.Replace(pipeline, "org/team/app", "other/app", 1), token, 422)
	call(t, router, "POST", "repositories/inspect", `{"repo_id":7,"gitlab":false}`, token, 409)
	preview := post("repositories/pipeline/preview", pipeline)
	var workflow map[string]any
	if yaml.Unmarshal([]byte(preview["workflow"].(string)), &workflow) != nil || workflow["build"] == nil {
		t.Fatal("invalid CI configuration")
	}
	post("repositories/pipeline", pipeline)
	post("repositories/inspect", `{"repo_id":7,"branch":"main"}`)
	result := post("projects", fmt.Sprintf(`{"repo_id":7,"branch":"main","sha":"%s","environment":"prod"}`, sha))
	if len(key) < 32 || hook["url"] != "https://pilot.example.org/api/projects/app/gitlab" || strings.Contains(fmt.Sprint(result), key) {
		t.Fatal(result)
	}
	post("projects/app/webhook", "{}")
	call(t, router, "POST", "projects/app/gitlab", "{}", "", 403)
	call(t, router, "POST", "projects/app/gitea", "{}", "", 404)
	send := func(kind, body string, want int) {
		req := httptest.NewRequest("POST", "/api/projects/app/gitlab", strings.NewReader(body))
		req.Header.Set("X-Gitlab-Event", kind)
		req.Header.Set("X-Gitlab-Token", key)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != want || want == 200 && !strings.Contains(res.Body.String(), "verified") {
			t.Fatal(res.Code, res.Body.String())
		}
	}
	send("Push Hook", fmt.Sprintf(`{"object_kind":"push","ref":"refs/heads/main","after":"%s","project":%s}`, sha, project), 204)
	event := fmt.Sprintf(`{"object_kind":"pipeline","project":%s,"object_attributes":{"id":15,"ref":"main","status":"success","source":"push","sha":"%s"}}`, project, sha)
	send("Pipeline Hook", strings.Replace(event, sha, strings.Repeat("b", 40), 1), 409)
	send("Pipeline Hook", event, 200)
	send("Pipeline Hook", event, 200)
	if checked := post("projects/app/check-build", "{}"); checked["release"] != "verified" {
		t.Fatal(checked)
	}
	a := api{db: db}
	c, err := a.project(ctx, "app")
	if err != nil || !c.GitLab {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE pilot_setup SET settings=settings||'{"PILOT_GIT_PROVIDER":"gitea"}'::jsonb`); err != nil {
		t.Fatal(err)
	}
	call(t, router, "POST", "projects/app/check-build", "{}", token, 422)
	if _, err := db.Exec(`UPDATE pilot_setup SET settings=settings||'{"PILOT_GIT_PROVIDER":"gitlab"}'::jsonb`); err != nil {
		t.Fatal(err)
	}
	if !a.removeProjectHook(ctx, v, c, 42, hook["url"].(string)) || hook != nil {
		t.Fatal("hook not removed")
	}
}
