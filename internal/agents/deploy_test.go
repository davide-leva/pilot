package agents

import (
	"bytes"
	pb "pilot/api/proto"
	"strings"
	"testing"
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
	if d.exchange("other", nil) != nil || d.exchange("agent", nil) == nil || d.exchange("agent", nil) != nil {
		t.Fatal("unexpected dispatch")
	}
	d.exchange("agent", &pb.DeployResult{Id: "other"})
	d.exchange("agent", &pb.DeployResult{Id: "one", Success: true})
	select {
	case ok := <-p.done:
		if !ok {
			t.Fatal("wrong receipt")
		}
	default:
		t.Fatal("missing receipt")
	}
}
