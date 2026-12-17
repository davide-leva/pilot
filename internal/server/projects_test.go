package server

import (
	"archive/zip"
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pilot/internal/projects"
	"pilot/internal/testdb"
)

func TestVerifiedBuild(t *testing.T) {
	db := testdb.Open(t)
	a := api{db: db}
	sha := strings.Repeat("a", 40)
	key := bytes.Repeat([]byte("k"), 32)
	repo := projects.Repository{ID: 1, Name: "pilotlab/studio"}
	run := projects.Run{ID: 7, SHA: sha, Branch: "main", Repository: repo, Path: "build.yml@refs/heads/main", Event: "push", Status: "completed", Conclusion: "success"}
	event := projects.Event{Repository: repo, Action: "completed", Run: run}
	event.Workflow.Path = ".gitea/workflows/build.yml"
	c := projects.Connector{Policy: studioPolicy(), Repository: repo, Token: "read-only", InsecureLab: true}
	hash := func(s string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(s))) }
	config := `{"config":{"Labels":{"org.opencontainers.image.revision":"` + sha + `"}}}`
	manifest := `{"schemaVersion":2,"config":{"digest":"` + hash(config) + `"},"layers":[{"digest":"` + hash("layer") + `"}]}`
	digest := hash(manifest)
	bad := false
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v2/") {
			if r.Header.Get("Authorization") != "" {
				t.Error("Git token in registry")
			}
			switch r.URL.Path {
			case "/v2/pilotlab/studio/manifests/" + digest:
				if !bad {
					fmt.Fprint(w, manifest)
				}
			case "/v2/pilotlab/studio/blobs/" + hash(config):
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
			body := "version: 1\nname: studio\ndeploy: {host: pilot-lab-agent, stack: studio, compose: compose.yml, triggers: [{event: build.success, workflow: build, branch: main}]}\nsecrets: {API_KEY: secret://studio/api-key}"
			if strings.HasSuffix(path, "compose.yml") {
				body = "services:\n  studio:\n    image: " + c.Image + "\n    environment:\n      API_KEY: ${API_KEY}"
			}
			out.Encode(map[string]string{"path": strings.TrimPrefix(path, "/contents/"), "type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(body))})
		case "/actions/runs/7/artifacts", "/actions/runs/8/artifacts":
			fmt.Fprintf(w, `{"artifacts":[{"id":11,"name":"pilot-release","workflow_run":{"id":%d,"head_sha":"%s"}}]}`, event.Run.ID, sha)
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
	c.Origin = fixture.URL
	c.Image = strings.TrimPrefix(c.Origin, "http://") + "/pilotlab/studio"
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
