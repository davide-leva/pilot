package projects

import (
	"strings"
	"testing"
)

func TestPreviewPolicy(t *testing.T) {
	p := Policy{Name: "studio", Host: "lab", Stack: "studio", Branch: "main", Workflow: "build", Service: "studio", Image: "registry/studio", Secrets: map[string]string{"API_KEY": "secret://studio/api-key"}}
	const config = `version: 1
name: studio
deploy:
  host: lab
  stack: studio
  compose: compose.yml
  triggers: [{event: build.success, workflow: build, branch: main}]
secrets: {API_KEY: secret://studio/api-key}
`
	const stack = `services:
  studio:
    image: registry/studio
    environment:
      API_KEY: ${API_KEY}
`
	if issue := p.Check([]byte(config), []byte(stack)); issue != "" {
		t.Fatal(issue)
	}
	for _, tc := range []struct{ from, to string }{
		{"host: lab", "host: prod"}, {"stack: studio", "stack: prod"}, {"compose.yml", "../compose.yml"},
		{"main", "other"}, {"build.success", "push"}, {"workflow: build", "workflow: publish"},
		{"secret://studio/api-key", "secret://other/key"}, {"${API_KEY}", "SENSITIVE"},
		{"registry/studio", "registry/other"}, {"    image:", "    volumes: [/:/data]\n    image:"},
		{"    image:", "    privileged: true\n    image:"}, {"    image:", "    build: .\n    image:"},
		{"    image:", "    image: registry/other\n    image:"}, {"host: lab", "host: &anchor lab"},
		{"name: studio", "name: studio\n---\nname: studio"},
	} {
		issue := p.Check([]byte(strings.ReplaceAll(config, tc.from, tc.to)), []byte(strings.ReplaceAll(stack, tc.from, tc.to)))
		if issue == "" || strings.Contains(issue, "SENSITIVE") {
			t.Errorf("unsafe result for %q: %q", tc.to, issue)
		}
	}
}

func TestConfigurationAndResources(t *testing.T) {
	const raw = `[{"name":"studio","origin":"https://git.example.test","repo":"team/studio","repo_id":13,"workflow":"build","branch":"main","stack":"studio","host":"lab","service":"web","image":"registry.test/team/studio","domain":"studio.test","provider":"npm","monitor":true,"port":8080,"publish":18080,"secrets":{"DB":"secret://studio/db"}}]`
	configs, err := Configurations(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range [][2]string{{"https:", "http:"}, {"https://", "https://user:pass@"}, {"team/studio", "../foo"}, {"registry.test/team/studio", "registry.test/team/studio:latest"}, {"secret://studio/db", "secret://git-studio/reader"}, {"secret://studio/db", "inline"}, {"npm", "other"}, {"18080", "70000"}} {
		if _, err := Configurations(strings.ReplaceAll(raw, change[0], change[1])); err == nil {
			t.Error(change)
		}
	}
	p := configs[0]
	const proxy = `hosts: [{domain: studio.test, provider: npm, ssl: automatic, routes: [{path: /, service: web, port: 8080}]}]`
	const monitor = `url: https://studio.test/api/health
interval: 60s`
	if issue := p.CheckResources([]byte(proxy), []byte(monitor)); issue != "" {
		t.Fatal(issue)
	}
	for _, v := range []string{"studio.test", "npm", "8080", "web"} {
		if p.CheckResources([]byte(strings.ReplaceAll(proxy, v, "other")), []byte(monitor)) == "" {
			t.Error(v)
		}
	}
	if p.CheckResources([]byte(proxy), []byte("url: https://another.test")) == "" {
		t.Fatal("unapproved monitor")
	}
	digest := "sha256:" + strings.Repeat("a", 64)
	output := p.ResolvedCompose(digest)
	for _, value := range []string{"@" + digest, "${DB}", "18080:8080"} {
		if !strings.Contains(output, value) {
			t.Fatal(output)
		}
	}
	if p.ResolvedCompose("latest") != "" {
		t.Fatal("mutable image")
	}
}

func TestCanonicalProjectFiles(t *testing.T) {
	p := Policy{Name: "studio", Stack: "studio", Host: "lab", Service: "web", Domain: "studio.test", Provider: "npm", Healthcheck: true, Rollback: true, Monitor: true, Port: 8080, Publish: 18080, Branch: "main", Workflow: "build", Image: "registry.test/team/studio", Secrets: map[string]string{"API_KEY": "secret://studio/api-key"}}
	files := p.Files()
	if issue := p.Check([]byte(files["pilot.yml"]), []byte(files["compose.yml"])); issue != "" {
		t.Fatal(issue)
	}
	if issue := p.CheckResources([]byte(files["proxy.yml"]), []byte(files["monitoring.yml"])); issue != "" {
		t.Fatal(issue)
	}
}

func TestTargetDirectory(t *testing.T) {
	raw := `[{"name":"studio-stage","environment":"stage","origin":"https://git.example.test","repo":"team/studio","repo_id":13,"workflow":"build","branch":"main","stack":"studio","host":"lab","service":"web","image":"registry.test/team/studio"}]`
	cfg, e := Configurations(raw)
	if e != nil || cfg[0].Directory() != ".pilot/targets/stage/" || (Policy{}).Directory() != ".pilot/" {
		t.Fatal(e)
	}
	if _, e := Configurations(strings.Replace(raw, `"stage"`, `"../other"`, 1)); e == nil {
		t.Fatal("invalid environment")
	}
}

func TestHealthPath(t *testing.T) {
	c := Configuration{Policy: Policy{Name: "web", Domain: "web.example.org", Provider: "npm", Healthcheck: true, Monitor: true, Port: 8080, Publish: 18080, HealthPath: "/ready"}}
	files := c.Files()
	if !c.validResources() || !strings.Contains(files["monitoring.yml"], "https://web.example.org/ready") || !strings.Contains(files["pilot.yml"], "https://web.example.org/ready") {
		t.Fatal(files)
	}
	for _, p := range []string{"//host", "/a/../b", "/secret?token=x", "https://other"} {
		c.HealthPath = p
		if c.validResources() {
			t.Fatal(p)
		}
	}
}
