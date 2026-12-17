package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"google.golang.org/protobuf/proto"
	"os/exec"
	pb "pilot/api/proto"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type pendingDeploy struct {
	command *pb.DeployCommand
	sent    bool
	done    chan bool
}
type dispatch struct {
	sync.Mutex
	pending map[string]*pendingDeploy
}

// A command is delivered once, only on the authenticated agent stream.
// A lost receipt leaves an uncertain outcome and requires inspection.
func (h *Hub) Deploy(ctx context.Context, agent string, c *pb.DeployCommand) error {
	d := &h.deployments
	d.Lock()
	if d.pending == nil {
		d.pending = make(map[string]*pendingDeploy)
	}
	if d.pending[agent] != nil {
		d.Unlock()
		return errors.New("agent occupato")
	}
	p := &pendingDeploy{command: c, done: make(chan bool, 1)}
	d.pending[agent] = p
	d.Unlock()
	defer func() { d.Lock(); delete(d.pending, agent); d.Unlock() }()
	select {
	case ok := <-p.done:
		if !ok {
			return errors.New("compose non riuscito")
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (d *dispatch) exchange(agent string, result *pb.DeployResult) *pb.DeployCommand {
	d.Lock()
	defer d.Unlock()
	p := d.pending[agent]
	if p == nil {
		return nil
	}
	if p.sent {
		if result != nil && result.Id == p.command.Id {
			select {
			case p.done <- result.Success:
			default:
			}
		}
		return nil
	}
	p.sent = true
	return proto.Clone(p.command).(*pb.DeployCommand)
}

var component = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,47}$")
var pinnedImage = regexp.MustCompile("^[a-z0-9][a-z0-9.-]*(:[0-9]{1,5})?(/[a-z0-9][a-z0-9._-]*)+@sha256:[a-f0-9]{64}$")
var envKey = regexp.MustCompile("^[A-Z_][A-Z0-9_]{0,127}$")

func composeInput(c *pb.DeployCommand) []byte {
	if !component.MatchString(c.Stack) || !component.MatchString(c.Service) || !pinnedImage.MatchString(c.Image) || c.Port < 0 || c.Port > 65535 || c.Publish < 0 || c.Publish > 65535 || c.Publish > 0 && c.Port == 0 {
		return nil
	}
	env := map[string]string{}
	for _, entry := range c.Environment {
		k, v, ok := bytes.Cut(entry, []byte("="))
		if !ok || !envKey.Match(k) || !utf8.Valid(v) || len(v) == 0 || bytes.IndexByte(v, 0) >= 0 || env[string(k)] != "" {
			return nil
		}
		env[string(k)] = strings.ReplaceAll(string(v), "$", "$$")
	}
	service := map[string]any{"image": c.Image, "environment": env}
	if c.Publish != 0 {
		service["ports"] = []string{fmt.Sprintf("%d:%d", c.Publish, c.Port)}
	}
	data, _ := json.Marshal(map[string]any{"services": map[string]any{c.Service: service}})
	return data
}
func compose(ctx context.Context, c *pb.DeployCommand) *pb.DeployResult {
	defer func() {
		for _, entry := range c.Environment {
			clear(entry)
		}
	}()
	result := &pb.DeployResult{Id: c.Id}
	deadline := time.Unix(c.Expires, 0)
	if time.Until(deadline) <= 0 || time.Until(deadline) > 2*time.Minute {
		return result
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	data := composeInput(c)
	if len(data) == 0 {
		return result
	}
	defer clear(data)
	// Compose reads only our reconstructed document. Never inherit a project
	// .env or inject application variables into the Docker CLI environment.
	cmd := exec.CommandContext(ctx, "docker", "--host=unix:///var/run/docker.sock", "compose", "--env-file", "/dev/null", "-p", c.Stack, "-f", "-", "up", "--no-build", "--pull", "missing", "--wait", "--wait-timeout", "45", c.Service)
	cmd.Dir = "/"
	cmd.Stdin = bytes.NewReader(data)
	result.Success = cmd.Run() == nil
	return result
}
