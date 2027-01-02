package agents

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	pb "pilot/api/proto"
	"strings"
	"testing"
	"time"
)

func TestComposeInput(t *testing.T) {
	c := &pb.DeployCommand{Stack: "studio", Service: "api", Image: "registry:5000/test/api@sha256:" + strings.Repeat("a", 64), Environment: [][]byte{[]byte("DOCKER_HOST=$HOME=x")}}
	if data := composeInput(c); !bytes.Contains(data, []byte(`"DOCKER_HOST":"$$HOME=x"`)) {
		t.Fatal("interpolation")
	}
	c.Image = "registry:5000/test/api:latest"
	if composeInput(c) != nil {
		t.Fatal("mutable tag")
	}
}
func TestDeployExchange(t *testing.T) {
	p := &pendingDeploy{command: &pb.DeployCommand{Id: "one"}, done: make(chan bool, 1)}
	d := dispatch{pending: map[string]*pendingDeploy{"agent": p}}
	if d.exchange("other", nil, nil) != nil || d.exchange("agent", nil, nil) == nil || d.exchange("agent", nil, nil) != nil {
		t.Fatal("unexpected dispatch")
	}
	d.exchange("agent", &pb.DeployResult{Id: "other"}, nil)
	d.exchange("agent", &pb.DeployResult{Id: "one", Success: true}, nil)
	select {
	case ok := <-p.done:
		if !ok {
			t.Fatal("wrong receipt")
		}
	default:
		t.Fatal("missing receipt")
	}
}

func TestStackDeployment(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\n/bin/cat > runtime\n"), 0700); err != nil {
		t.Fatal(err)
	}
	img := "example.org/team/image@sha256:" + strings.Repeat("a", 64)
	c := &pb.DeployCommand{Stack: "bank", Expires: time.Now().Unix() + 60, Environment: [][]byte{[]byte("TOKEN=sensitive")}, Services: []*pb.DeployService{{Name: "api", Image: img, Variables: []string{"TOKEN"}}, {Name: "web", ContainerName: "search", Image: img, Publish: 8080, Port: 80}}}
	c.VolumesJson = []byte(`{"db":null,"existing":{"external":true}}`)
	c.Services[0].VolumesJson = []byte(`["db:/db","./data:/data","/mnt/other:/other:ro",{"type":"bind","source":"/srv/$HOME","target":"/config","read_only":true}]`)
	c.Services[1].VolumesJson = []byte(`["existing:/files"]`)
	if !compose(t.Context(), c, dir).Success {
		t.Fatal("deploy failed")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "bank", "compose.yml"))
	if err != nil || bytes.Contains(raw, []byte("sensitive")) || bytes.Count(raw, []byte("@sha256:")) != 2 || bytes.Count(raw, []byte("${TOKEN:")) != 1 {
		t.Fatal("unsafe stack", err)
	}
	runtime, err := os.ReadFile(filepath.Join(dir, "bank", "runtime"))
	if err != nil || bytes.Count(runtime, []byte("sensitive")) != 1 {
		t.Fatal("wrong secret scope", err)
	}
	for _, doc := range [][]byte{raw, runtime} {
		for _, fragment := range []string{`"container_name":"search"`, "./data:/data", "/mnt/other:/other:ro", "db:/db", "/srv/$$HOME", `"external":true`, `"read_only":true`, "existing:/files"} {
			if !bytes.Contains(doc, []byte(fragment)) {
				t.Fatalf("missing mount %q", fragment)
			}
		}
	}
	if _, err = stackDirectory(dir, "../escape"); err == nil {
		t.Fatal("escaped root")
	}
}

func TestDeployVolumesRequireCompatibleAgent(t *testing.T) {
	cmd := &pb.DeployCommand{Id: "one", Stack: "app", Services: []*pb.DeployService{{Name: "api", Image: "example.org/team/image@sha256:" + strings.Repeat("b", 64), VolumesJson: []byte(`["/mnt/share:/data:ro"]`)}}}
	p := &pendingDeploy{command: cmd, done: make(chan bool, 1)}
	d := dispatch{pending: map[string]*pendingDeploy{"agent": p}}
	if d.exchange("agent", nil, nil) != nil || <-p.done {
		t.Fatal("mounts silently dropped")
	}
	cmd.Services[0].ContainerName = "search"
	if supportsDeployment(cmd, []string{"compose.deploy.v3"}) || !supportsDeployment(cmd, []string{"compose.deploy.v3", "compose.deploy.v4"}) {
		t.Fatal("container name capability")
	}
	cmd.Services[0].ContainerName = "${NAME}"
	if composeInput(cmd) != nil {
		t.Fatal("accepted interpolated name")
	}
	cmd.Services[0].ContainerName = ""
	cmd.Services[0].VolumesJson = []byte(`{ "invalid": 2 }`)
	if composeInput(cmd) != nil {
		t.Fatal("invalid volume payload")
	}
}

// Validate the same stdin and working directory used by compose, without
// starting containers, creating Docker volumes or reading the host's .env.
func TestComposeMountResolution(t *testing.T) {
	if exec.Command("docker", "compose", "version").Run() != nil {
		t.Skip("Docker Compose unavailable")
	}
	dir := t.TempDir()
	cmd := exec.Command("docker", "compose", "--env-file", "/dev/null", "-p", "bank", "-f", "-", "config", "--format", "json")
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(composeInput(&pb.DeployCommand{Stack: "bank", VolumesJson: []byte(`{"cache":{}}`), Services: []*pb.DeployService{{Name: "api", Image: "example.org/team/image@sha256:" + strings.Repeat("b", 64), VolumesJson: []byte(`["./data:/data","/mnt/other:/other:ro","cache:/cache"]`)}}}))
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Services map[string]struct {
			Volumes []struct {
				Source, Target string
				ReadOnly       bool `json:"read_only"`
			}
		}
	}
	if json.Unmarshal(raw, &config) != nil {
		t.Fatal("invalid compose config")
	}
	mounts := config.Services["api"].Volumes
	if len(mounts) != 3 {
		t.Fatal(mounts)
	}
	for _, m := range mounts {
		if m.Source != map[string]string{"/data": filepath.Join(dir, "data"), "/other": "/mnt/other", "/cache": "cache"}[m.Target] || m.ReadOnly != (m.Target == "/other") {
			t.Fatal(m)
		}
	}
}
