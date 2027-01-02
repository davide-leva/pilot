package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"google.golang.org/protobuf/proto"
	"os"
	"os/exec"
	"path/filepath"
	pb "pilot/api/proto"
	"regexp"
	"slices"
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
func (d *dispatch) exchange(agent string, result *pb.DeployResult, capabilities []string) *pb.DeployCommand {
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
	// An agent can reconnect with an older binary between review and dispatch.
	if !supportsDeployment(p.command, capabilities) {
		p.sent = true
		p.done <- false
		return nil
	}
	p.sent = true
	return proto.Clone(p.command).(*pb.DeployCommand)
}

func supportsDeployment(c *pb.DeployCommand, caps []string) bool {
	volumes := len(c.VolumesJson) > 0
	for _, s := range c.Services {
		if s.GetContainerName() != "" && !slices.Contains(caps, "compose.deploy.v4") {
			return false
		}
		volumes = volumes || len(s.GetVolumesJson()) > 0
	}
	return !volumes || slices.Contains(caps, "compose.deploy.v3")
}

// Compose interpolates even JSON strings. Treat paths and driver options as
// literals, independently of the environment of the systemd service.
func volumeJSON(raw []byte, start byte) (json.RawMessage, bool) {
	if len(raw) == 0 || raw[0] != start || !json.Valid(raw) {
		return nil, false
	}
	return bytes.ReplaceAll(raw, []byte("$"), []byte("$$")), true
}

var component = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,47}$")
var pinnedImage = regexp.MustCompile("^[a-z0-9][a-z0-9.-]*(:[0-9]{1,5})?(/[a-z0-9][a-z0-9._-]*)+@sha256:[a-f0-9]{64}$")
var envKey = regexp.MustCompile("^[A-Z_][A-Z0-9_]{0,127}$")

func composeInput(c *pb.DeployCommand) []byte { return renderCompose(c, false) }
func renderCompose(c *pb.DeployCommand, template bool) []byte {
	if !component.MatchString(c.Stack) || len(c.Services) > 32 {
		return nil
	}
	env := map[string]string{}
	for _, entry := range c.Environment {
		k, v, ok := bytes.Cut(entry, []byte("="))
		if !ok || !envKey.Match(k) || !utf8.Valid(v) || len(v) == 0 || bytes.IndexByte(v, 0) >= 0 || env[string(k)] != "" {
			return nil
		}
		if template {
			env[string(k)] = "${" + string(k) + ":?secret richiesto}"
		} else {
			env[string(k)] = strings.ReplaceAll(string(v), "$", "$$")
		}
	}
	items := c.Services
	if len(items) == 0 {
		item := &pb.DeployService{Name: c.Service, Image: c.Image, Port: c.Port, Publish: c.Publish}
		for key := range env {
			item.Variables = append(item.Variables, key)
		}
		items = []*pb.DeployService{item}
	}
	services := map[string]any{}
	containers := map[string]bool{}
	for _, s := range items {
		if s == nil || !component.MatchString(s.Name) || services[s.Name] != nil || !pinnedImage.MatchString(s.Image) || s.Port < 0 || s.Port > 65535 || s.Publish < 0 || s.Publish > 65535 || s.Publish > 0 && s.Port == 0 {
			return nil
		}
		vars := map[string]string{}
		for _, key := range s.Variables {
			if env[key] == "" {
				return nil
			}
			vars[key] = env[key]
		}
		service := map[string]any{"image": s.Image, "environment": vars}
		if name := s.ContainerName; name != "" {
			if !component.MatchString(name) || containers[name] {
				return nil
			}
			containers[name] = true
			service["container_name"] = name
		}
		if s.Publish != 0 {
			service["ports"] = []string{fmt.Sprintf("%d:%d", s.Publish, s.Port)}
		}
		if len(s.VolumesJson) > 0 {
			mounts, ok := volumeJSON(s.VolumesJson, '[')
			if !ok {
				return nil
			}
			service["volumes"] = mounts
		}
		services[s.Name] = service
	}
	doc := map[string]any{"services": services}
	if len(c.VolumesJson) > 0 {
		defs, ok := volumeJSON(c.VolumesJson, '{')
		if !ok {
			return nil
		}
		doc["volumes"] = defs
	}
	data, _ := json.Marshal(doc)
	return data
}
func ValidDeployRoot(root string) bool {
	return filepath.IsAbs(root) && root != "/" && filepath.Clean(root) == root && !strings.ContainsAny(root, "\x00\n\r")
}

func stackDirectory(root, stack string) (string, error) {
	if root == "" {
		root = "/docker"
	}
	if !ValidDeployRoot(root) || !component.MatchString(stack) {
		return "", errors.New("percorso non valido")
	}
	dir := filepath.Join(root, stack)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	actual, err := filepath.EvalSymlinks(dir)
	if err != nil || actual != dir {
		return "", errors.New("directory non valida")
	}
	return dir, nil
}

func compose(ctx context.Context, c *pb.DeployCommand, root string) *pb.DeployResult {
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
	cmd := exec.CommandContext(ctx, "docker", "--host=unix:///var/run/docker.sock", "compose", "--env-file", "/dev/null", "-p", c.Stack, "-f", "-", "up", "--no-build", "--pull", "missing", "--wait", "--wait-timeout", "45")
	dir, err := stackDirectory(root, c.Stack)
	if err != nil {
		return result
	}
	target := filepath.Join(dir, "compose.yml")
	const header = "# Managed by Pilot\n"
	if info, e := os.Lstat(target); e == nil {
		if !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return result
		}
		current, e := os.ReadFile(target)
		if e != nil || !bytes.HasPrefix(current, []byte(header)) {
			return result
		}
	} else if !os.IsNotExist(e) {
		return result
	}
	f, err := os.CreateTemp(dir, ".pilot-*")
	if err != nil {
		return result
	}
	defer os.Remove(f.Name())
	_, err = f.Write(append([]byte(header), renderCompose(c, true)...))
	if e := f.Close(); err != nil || e != nil {
		return result
	}
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(data)
	result.Success = cmd.Run() == nil && os.Rename(f.Name(), target) == nil
	return result
}
