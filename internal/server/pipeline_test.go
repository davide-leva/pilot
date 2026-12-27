package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func samplePipeline() pipelineInput {
	return pipelineInput{Origin: "https://git.example.org", Repo: "team/studio", RepoID: 7, Branch: "main", Workflow: "build", Runner: "ubuntu-latest", Dockerfile: "Dockerfile", Context: ".", Platform: "linux/amd64", Checks: "npm", Org: "Releases", Package: "studio", User: "robot", Password: "fixture-password", AdminToken: "fixture-admin", Visibility: "private"}
}
func TestPipelineWorkflow(t *testing.T) {
	for _, test := range []string{"go", "make", "npm", "none"} {
		p := samplePipeline()
		p.Checks = test
		workflow, image, err := p.render("PILOT_PUSH_TEST")
		if err != nil || image != "git.example.org/releases/studio" {
			t.Fatal(image, err)
		}
		var y map[string]any
		if err = yaml.Unmarshal([]byte(workflow), &y); err != nil {
			t.Fatal(err)
		}
		for _, part := range []string{"${{ secrets.PILOT_PUSH_TEST }}", "org.opencontainers.image.revision", "pilot-release", "release.json", "--provenance=false", "$IMAGE:$GITHUB_SHA"} {
			if !strings.Contains(workflow, part) {
				t.Fatal(part)
			}
		}
		for _, part := range []string{p.Password, p.AdminToken, ":latest"} {
			if strings.Contains(workflow, part) {
				t.Fatal("unexpected workflow content")
			}
		}
	}
	for _, path := range []string{"../Dockerfile", "$(id)", "x'\nrun: bad", "-f", "/Dockerfile"} {
		p := samplePipeline()
		p.Dockerfile = path
		if _, _, err := p.render("TEST"); err == nil {
			t.Fatal(path)
		}
	}
}
func TestPublishPipeline(t *testing.T) {
	for _, scenario := range []string{"existing", "create", "secret failure", "workflow conflict", "wrong repo", "pull failure"} {
		t.Run(scenario, func(t *testing.T) {
			p := samplePipeline()
			p.CreateOrg = scenario == "create"
			const key = "PILOT_PUSH_TEST"
			workflow, _, _ := p.render(key)
			var org, revoked, issued, stored, pull, branch bool
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path := strings.TrimPrefix(r.URL.Path, "/api/v1")
				if strings.HasPrefix(path, "/repos/") {
					if r.Header.Get("Authorization") != "token fixture-admin" {
						t.Error("wrong admin auth")
					}
				} else if u, pw, ok := r.BasicAuth(); !ok || u != "robot" || pw != "fixture-password" {
					t.Error("wrong publisher auth")
				}
				var body map[string]any
				if r.Method != "GET" && r.Method != "DELETE" {
					if json.NewDecoder(r.Body).Decode(&body) != nil {
						t.Error("invalid JSON")
					}
				}
				switch r.Method + " " + path {
				case "GET /repos/team/studio":
					fmt.Fprint(w, `{"id":7,"full_name":"team/studio","permissions":{"admin":true}}`)
				case "GET /user":
					fmt.Fprint(w, `{"login":"robot"}`)
				case "GET /repos/team/studio/contents/Dockerfile":
					fmt.Fprint(w, `{"type":"file"}`)
				case "GET /repos/team/studio/contents/.gitea/workflows/build.yml":
					if scenario != "workflow conflict" {
						w.WriteHeader(404)
					}
				case "GET /repos/team/studio/actions/secrets":
					fmt.Fprint(w, "[]")
				case "GET /orgs/Releases/members/robot":
					w.WriteHeader(204)
				case "POST /orgs":
					org = true
					if body["visibility"] != "private" {
						t.Error(body)
					}
					w.WriteHeader(201)
				case "POST /repos/team/studio/contents/.gitea/workflows/build.yml":
					branch = true
					if body["content"] != base64.StdEncoding.EncodeToString([]byte(workflow)) || body["new_branch"] != "pilot-studio-test" {
						t.Error("wrong workflow commit")
					}
					w.WriteHeader(201)
				case "POST /users/robot/tokens":
					issued = true
					if fmt.Sprint(body["scopes"]) != "[write:package]" {
						t.Error("wrong scope")
					}
					w.WriteHeader(201)
					fmt.Fprint(w, `{"id":9,"sha1":"issued-value"}`)
				case "PUT /repos/team/studio/actions/secrets/PILOT_PUSH_TEST":
					if body["data"] != "issued-value" {
						t.Error("wrong secret")
					}
					if scenario == "secret failure" {
						w.WriteHeader(403)
						return
					}
					stored = true
					w.WriteHeader(204)
				case "DELETE /users/robot/tokens/9":
					revoked = true
					w.WriteHeader(204)
				case "POST /repos/team/studio/pulls":
					if scenario == "pull failure" {
						w.WriteHeader(422)
						return
					}
					pull = true
					w.WriteHeader(201)
					fmt.Fprint(w, `{"number":12}`)
				default:
					t.Error(path)
					w.WriteHeader(500)
				}
			}))
			defer srv.Close()
			p.Origin = srv.URL
			if scenario == "wrong repo" {
				p.RepoID = 8
			}
			result, err := p.publish(t.Context(), srv.Client(), key, workflow)
			if strings.Contains(fmt.Sprint(result, err), "issued-value") {
				t.Fatal("token exposed")
			}
			switch scenario {
			case "secret failure":
				if err == nil || !revoked || pull {
					t.Fatal(err)
				}
			case "workflow conflict", "wrong repo":
				if err == nil || branch || issued || org {
					t.Fatal(err)
				}
			case "pull failure":
				if err == nil || !strings.Contains(err.Error(), key) || !stored {
					t.Fatal(err)
				}
			default:
				if err != nil || !issued || !stored || !pull || !branch || org != p.CreateOrg || result["pull"] != srv.URL+"/team/studio/pulls/12" {
					t.Fatal(result, err)
				}
			}
		})
	}
}
