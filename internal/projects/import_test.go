package projects

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestImportMonorepo(t *testing.T) {
	sha := strings.Repeat("a", 40)
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/repos/team/bank/")
		if path == "branches" {
			fmt.Fprintf(w, `[{"name":"master","commit":{"id":"%s"}}]`, sha)
			return
		}
		if r.URL.Query().Get("ref") != sha {
			t.Error("mutable read")
		}
		if path == "contents/.pilot" {
			fmt.Fprint(w, `[{"name":"production","type":"dir"},{"name":"pilot.yml","type":"file"},{"name":"..","type":"dir"}]`)
			return
		}
		path = strings.TrimPrefix(path, "contents/")
		data, err := os.ReadFile("../../docs/examples/bank/" + path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"path": path, "type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString(data)})
	}))
	defer fixture.Close()
	old := http.DefaultTransport
	http.DefaultTransport = fixture.Client().Transport
	defer func() { http.DefaultTransport = old }()
	c := Connector{Origin: fixture.URL, Repository: Repository{ID: 1, Name: "team/bank"}}
	branches, err := c.Branches(t.Context())
	if err != nil || len(branches) != 1 {
		t.Fatal(err)
	}
	envs, err := c.Environments(t.Context(), sha)
	if err != nil || len(envs) != 1 {
		t.Fatal(envs, err)
	}
	cfg, err := c.Import(t.Context(), branches[0], envs[0])
	if err != nil || cfg.Stack != "bank" || cfg.Host != "thinkpad" || len(cfg.Services) != 2 {
		t.Fatal(cfg, err)
	}
	if cfg.DeployCapability() != "compose.deploy.v3" || len(cfg.Services["backend"].Volumes) != 3 || len(cfg.Volumes) != 1 {
		t.Fatal("missing volumes")
	}
	c.Policy = cfg.Policy
	c.Services = map[string]ServiceSpec{"backend": {Image: cfg.Image}}
	changed, _, issue := c.update(t.Context(), sha)
	if issue != "" || len(changed.Services["backend"].Volumes) != 3 {
		t.Fatal(issue)
	}
	c.Host = "another"
	if c.InspectUpdate(t.Context(), sha) == "" {
		t.Fatal("host changed without approval")
	}
	c.Policy = cfg.Policy
	files := cfg.Files()
	if cfg.Check([]byte(files["pilot.yml"]), []byte(strings.ReplaceAll(files["compose.yml"], "/mnt/shared", "/mnt/other"))) == "" {
		t.Fatal("mount drift")
	}

	if reason := cfg.Check([]byte(files["pilot.yml"]), []byte(files["compose.yml"])); reason != "" {
		t.Fatal(reason)
	}
	if cfg.Check([]byte(files["pilot.yml"]), []byte(strings.ReplaceAll(files["compose.yml"], "bank-web", "other"))) == "" {
		t.Fatal("image drift")
	}
	pins := map[string]string{"frontend": "sha256:" + strings.Repeat("a", 64)}
	if cfg.StackCompose(pins) != "" {
		t.Fatal("missing digest")
	}
	pins["backend"] = "sha256:" + strings.Repeat("b", 64)
	if strings.Count(cfg.StackCompose(pins), "@sha256:") != 2 {
		t.Fatal("missing service")
	}
	branches[0].Name = "dev"
	if _, err = c.Import(t.Context(), branches[0], "production"); err == nil {
		t.Fatal("wrong branch")
	}
}

func TestStackReceipts(t *testing.T) {
	c := Connector{Policy: Policy{Imported: true, Service: "api", Image: "reg/team/api", Services: map[string]ServiceSpec{"api": {Image: "reg/team/api"}, "web": {Image: "reg/team/web"}}}}
	var b receipt
	digest := "sha256:" + strings.Repeat("a", 64)
	if err := json.Unmarshal([]byte(fmt.Sprintf(`{"images":[{"service":"api","image":"reg/team/api","digest":"%s"},{"service":"web","image":"reg/team/web","digest":"%s"}]}`, digest, digest)), &b); err != nil {
		t.Fatal(err)
	}
	if len(c.receiptPins(b)) != 2 {
		t.Fatal("valid release")
	}
	b.Images[1].Image = "reg/team/other"
	if c.receiptPins(b) != nil {
		t.Fatal("substituted image")
	}
	b.Images[1] = b.Images[0]
	if c.receiptPins(b) != nil {
		t.Fatal("duplicate service")
	}
	b.Images = b.Images[:1]
	if c.receiptPins(b) != nil {
		t.Fatal("partial release")
	}
}

func TestComposeLongMounts(t *testing.T) {
	const stack = `services:
  db:
    image: registry.example.org/team/db
    volumes:
      - type: bind
        source: /srv/app
        target: /data
        read_only: true
        bind:
          create_host_path: false
      - existing:/cache
      - scratch:/scratch
volumes:
  existing:
    external: true
    name: db-cache
  scratch:
`
	var doc compose
	if !decodeCompose([]byte(stack), &doc) {
		t.Fatal("volume syntax")
	}
	p := Policy{Imported: true, Services: doc.Services, Volumes: doc.Volumes}
	raw, err := json.Marshal(p)
	var stored Policy
	if err != nil || json.Unmarshal(raw, &stored) != nil || !stored.matchesCompose(doc) {
		t.Fatal("storage changed mounts")
	}
	var rendered compose
	if !decodeCompose([]byte(stored.StackCompose(nil)), &rendered) || !stored.matchesCompose(rendered) {
		t.Fatal("preview changed mounts", stored.StackCompose(nil))
	}
}

func TestVariableDeclarations(t *testing.T) {
	p := Policy{Name: "app", Host: "apps", Stack: "app", Service: "web", Branch: "main", Workflow: "build", Image: "registry.example.org/org/app", Secrets: map[string]string{"KEY": "secret://app/key"}, Variables: map[string]Variable{"TZ": {}, "LOG_LEVEL": {Label: "Livello di log"}}}
	files := p.Files()
	check := func() string { return p.Check([]byte(files["pilot.yml"]), []byte(files["compose.yml"])) }
	if issue := check(); issue != "" || !strings.Contains(files["compose.yml"], "${TZ}") {
		t.Fatal(issue, files)
	}
	files["compose.yml"] = strings.ReplaceAll(files["compose.yml"], "${TZ}", "UTC")
	if check() == "" {
		t.Fatal("inline value accepted")
	}
	for _, key := range []string{"KEY", "bad-name"} {
		p.Variables[key] = Variable{}
		files = p.Files()
		if check() == "" {
			t.Fatal("invalid variable accepted", key)
		}
		delete(p.Variables, key)
	}
}

func TestImportPublishedPort(t *testing.T) {
	manifest := `version: 1
name: sample
private_registry: true
variables:
  DEPLOY_PORT:
    label: Porta di deploy
deploy:
  host: thinkpad
  stack: sample
  compose: compose.yml
  triggers:
    - event: build.success
      workflow: build-image
      branch: master
`
	compose := `services:
  homepage:
    container_name: search
    image: registry.example.org/team/sample
    ports:
      - "${DEPLOY_PORT}:8080"
`
	checkPublishedPort(t, manifest, compose)
}

func checkPublishedPort(t *testing.T, manifest, compose string) {
	fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v4/projects/7/repository/files/.pilot/production/pilot.yml/raw":
			fmt.Fprint(w, manifest)
		case "/api/v4/projects/7/repository/files/.pilot/production/compose.yml/raw":
			fmt.Fprint(w, compose)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fixture.Close()
	old := http.DefaultTransport
	http.DefaultTransport = fixture.Client().Transport
	defer func() { http.DefaultTransport = old }()
	c := Connector{Origin: fixture.URL, Policy: Policy{GitLab: true}, Repository: Repository{ID: 7, Name: "team/sample"}}
	branch := Branch{Name: "master"}
	branch.Commit.ID = strings.Repeat("a", 40)
	cfg, err := c.Import(t.Context(), branch, "production")
	if err != nil || cfg.Variables["DEPLOY_PORT"].Label != "Porta di deploy" {
		t.Fatal(cfg, err)
	}
	for _, raw := range []string{"", "0", "65536", "1:80", "-1", "09090"} {
		if _, err := cfg.PublishedPorts(map[string]string{"DEPLOY_PORT": raw}); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	if cfg.DeployCapability() != "compose.deploy.v4" || !strings.Contains(cfg.StackCompose(nil), "container_name: search") {
		t.Fatal(cfg.StackCompose(nil))
	}
	values := map[string]string{"DEPLOY_PORT": "9090"}
	ports, err := cfg.PublishedPorts(values)
	if err != nil {
		t.Fatal(err)
	}
	resolved := cfg.WithPublishedPorts(ports)
	if resolved.Publish != 9090 || resolved.Port != 8080 || !strings.Contains(resolved.StackCompose(nil), "9090:8080") || cfg.Services["homepage"].Ports[0] != "${DEPLOY_PORT}:8080" {
		t.Fatal(resolved.StackCompose(nil))
	}
	cfg.Services["other"] = ServiceSpec{Ports: []string{"9090:80"}}
	if _, err := cfg.PublishedPorts(values); err == nil {
		t.Fatal("port collision accepted")
	}
	compose = strings.ReplaceAll(compose, "DEPLOY_PORT", "UNKNOWN")
	if _, err := c.Import(t.Context(), branch, "production"); err == nil {
		t.Fatal("undeclared port accepted")
	}
}
