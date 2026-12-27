package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	pb "pilot/api/proto"
)

var (
	ErrDependency = errors.New("dipendenze di rete non verificabili o ancora attive: controlla Docker → Dipendenze di rete")
	ErrHealth     = errors.New("il proprietario della rete deve essere attivo con healthcheck Docker healthy prima di avviare o riavviare gli utilizzatori")
	ErrTarget     = errors.New("destinazione Docker assente, cambiata o senza container nello stato richiesto")
)

type Step struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Stack   string `json:"stack"`
	State   string `json:"state"`
	Started string `json:"started"`
	Mode    string `json:"mode"`
	Owner   string `json:"owner,omitempty"`
}

func DockerAction(action string) bool {
	return action == UpdateAction || action == "docker.start" || action == "docker.stop" || action == "docker.restart"
}

// Resolve references across the entire daemon, including stopped containers.
// Bridge membership alone never implies a dependency.
func Steps(rows []Container, action, id, stack string) ([]Step, error) {
	if action == UpdateAction && id == "" || !DockerAction(action) || (id == "") == (stack == "") {
		return nil, ErrTarget
	}
	index := map[string]Container{}
	owners := map[string]string{}
	selected := map[string]bool{}
	for _, c := range rows {
		if !fullID.MatchString(c.ID) || index[c.ID].ID != "" || c.Detail == nil || c.Detail.Id != c.ID || c.Mode == "" || c.Mode != c.Detail.HostConfig.NetworkMode || c.State != c.Detail.State.Status {
			return nil, ErrDependency
		}
		index[c.ID] = c
		if c.ID == id || stack != "" && c.Labels.Project == stack {
			switch c.State {
			case "created", "exited":
				selected[c.ID] = action == "docker.start"
			case "running":
				selected[c.ID] = action != "docker.start"
			default:
				return nil, ErrTarget
			}
		}
	}
	for _, c := range rows {
		kind, ref, ok := strings.Cut(c.Mode, ":")
		if kind != "container" && kind != "service" {
			continue
		}
		if !ok || ref == "" {
			return nil, ErrDependency
		}
		for _, o := range rows {
			match := strings.HasPrefix(o.ID, ref)
			for _, name := range o.Names {
				match = match || strings.TrimPrefix(name, "/") == ref
			}
			if kind == "service" {
				match = c.Labels.Project != "" && c.Labels.Project == o.Labels.Project && o.Labels.Service == ref
			}
			if match {
				if o.ID == c.ID || owners[c.ID] != "" {
					return nil, ErrDependency
				}
				owners[c.ID] = o.ID
			}
		}
		if owners[c.ID] == "" {
			return nil, ErrDependency
		}
	}
	for child, parent := range owners {
		if owners[parent] != "" {
			return nil, ErrDependency
		}
		c, o := index[child], index[parent]
		if selected[parent] && action == UpdateAction {
			if c.State != "running" && c.State != "exited" && c.State != "created" || o.Mode == "host" || o.Mode == "none" {
				return nil, ErrDependency
			}
			selected[child] = true
		}
		if action != UpdateAction && selected[parent] && c.State != "exited" && c.State != "created" && !(action == "docker.stop" && selected[child]) {
			return nil, ErrDependency
		}
		if selected[child] && action != "docker.stop" {
			health := o.Detail.State.Health
			if o.State != "running" || health == nil || health.Status != "healthy" {
				return nil, ErrHealth
			}
		}
	}
	steps := []Step{}
	for _, c := range rows {
		if !selected[c.ID] {
			continue
		}
		name := c.ID[:12]
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		steps = append(steps, Step{c.ID, name, c.Labels.Project, c.State, c.Detail.State.StartedAt, c.Mode, owners[c.ID]})
	}
	if len(steps) == 0 {
		return nil, ErrTarget
	}
	sort.Slice(steps, func(i, j int) bool {
		a, b := steps[i], steps[j]
		if (a.Owner == "") != (b.Owner == "") {
			if action == UpdateAction {
				return a.Owner == ""
			}
			return a.Owner != ""
		}
		return a.ID < b.ID
	})
	return steps, nil
}

func Verified(action string, step Step, rows []Container) bool {
	for _, c := range rows {
		if c.ID != step.ID || c.Detail == nil || c.Detail.Id != step.ID || c.Mode != step.Mode || c.Detail.HostConfig.NetworkMode != step.Mode || c.Detail.State.Status != c.State {
			continue
		}
		if action == "docker.stop" {
			return c.State == "exited"
		}
		return c.State == "running" && c.Detail.State.StartedAt != "" && c.Detail.State.StartedAt != step.Started
	}
	return false
}

// Only accept a single typed command on the local Unix socket. Re-read the
// graph immediately before writing, independently of the server's inventory.
func Execute(ctx context.Context, socket string, cmd *pb.DockerCommand) *pb.DockerResult {
	result := &pb.DockerResult{Operation: cmd.Operation, Id: cmd.Id}
	if !fullID.MatchString(cmd.Id) || !DockerAction(cmd.Action) || cmd.Operation == "" {
		return result
	}
	if cmd.Action == UpdateAction {
		return executeUpdate(ctx, socket, cmd, result)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var rows []Container
	env := new(Collector).inspectDocker(ctx, socket, false)
	if !env.Available || json.Unmarshal(env.ContainersJson, &rows) != nil {
		return result
	}
	steps, err := Steps(rows, cmd.Action, cmd.Id, "")
	if err != nil || steps[0].Started != cmd.Started || steps[0].Mode != cmd.Mode || steps[0].Owner != cmd.Owner || time.Now().Unix() >= cmd.Expires {
		return result
	}
	client := dockerClient(socket)
	defer client.CloseIdleConnections()
	path := "http://docker/containers/" + cmd.Id + "/" + strings.TrimPrefix(cmd.Action, "docker.")
	if cmd.Action != "docker.start" {
		path += "?t=10"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, path, nil)
	if err != nil {
		return result
	}
	res, err := client.Do(req)
	if err != nil {
		return result
	}
	defer res.Body.Close()
	result.Success = res.StatusCode == http.StatusNoContent
	return result
}
