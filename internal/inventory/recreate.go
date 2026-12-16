package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	pb "pilot/api/proto"
)

// The creation payload can contain secrets. It stays in the agent process and
// is never persisted, sent over gRPC or included in errors.
type localConfig struct {
	Id, Image, Name    string
	Config, HostConfig map[string]json.RawMessage
	State              struct {
		Pid    int
		Status string
		Health *struct{ Status string }
	}
	NetworkSettings struct {
		SandboxID string
		Networks  map[string]map[string]json.RawMessage
	}
	Mounts []struct{ Type, Name, Destination string }
}
type replacement struct {
	step      Step
	spec      localConfig
	image, id string
}

func (c localConfig) payload(owner string) []byte {
	host := c.HostConfig
	var volumesFrom []string
	if raw := host["VolumesFrom"]; raw != nil && json.Unmarshal(raw, &volumesFrom) != nil {
		return nil
	}
	if host == nil || c.Config == nil || string(host["AutoRemove"]) == "true" || len(volumesFrom) > 0 {
		return nil
	}
	// Anonymous volumes must never silently become empty volumes.
	var binds []string
	var mounts []struct{ Source, Target string }
	json.Unmarshal(host["Binds"], &binds)
	json.Unmarshal(host["Mounts"], &mounts)
	for _, m := range c.Mounts {
		if m.Type != "volume" {
			continue
		}
		found := false
		for _, bind := range binds {
			fields := strings.Split(bind, ":")
			if len(fields) >= 2 && fields[0] == m.Name && fields[1] == m.Destination {
				found = true
			}
		}
		for _, v := range mounts {
			if v.Source == m.Name && v.Target == m.Destination {
				found = true
			}
		}
		if !found {
			return nil
		}
	}
	endpoints := map[string]map[string]json.RawMessage{}
	if owner != "" {
		if !fullID.MatchString(owner) {
			return nil
		}
		host["NetworkMode"], _ = json.Marshal("container:" + owner)
		delete(c.Config, "Hostname")
		delete(c.Config, "Domainname")
		delete(c.Config, "MacAddress")
		// Image metadata can include EXPOSE even when this container owns no ports.
		delete(c.Config, "ExposedPorts")
	} else {
		for name, old := range c.NetworkSettings.Networks {
			if name == "bridge" || name == "none" || name == "host" {
				continue
			}
			// A static address cannot be reassigned while the old container is retained.
			if ip := string(old["IPAMConfig"]); ip != "" && ip != "null" && ip != "{}" {
				return nil
			}
			endpoint := map[string]json.RawMessage{}
			for _, k := range []string{"Aliases", "Links", "DriverOpts", "GwPriority"} {
				if v := old[k]; v != nil {
					endpoint[k] = v
				}
			}
			endpoints[name] = endpoint
		}
		if string(c.Config["Hostname"]) == fmt.Sprintf("%q", c.Id[:12]) {
			delete(c.Config, "Hostname")
		}
	}
	c.Config["HostConfig"], _ = json.Marshal(host)
	if len(endpoints) > 0 {
		c.Config["NetworkingConfig"], _ = json.Marshal(map[string]any{"EndpointsConfig": endpoints})
	}
	data, _ := json.Marshal(c.Config)
	return data
}

type updater struct {
	ctx    context.Context
	client *http.Client
	socket string
}

func (u updater) write(method, path string, data []byte, out any) bool {
	req, err := http.NewRequestWithContext(u.ctx, method, "http://docker"+path, bytes.NewReader(data))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := u.client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return false
	}
	if out == nil {
		return true
	}
	dec := json.NewDecoder(res.Body)
	return dec.Decode(out) == nil
}

func (u updater) pull(p UpdatePlan) string {
	repo, tag, ok := imageTag(p.Image)
	if !ok {
		return ""
	}
	req, err := http.NewRequestWithContext(u.ctx, "POST", "http://docker/images/create?fromImage="+url.QueryEscape(repo)+"&tag="+url.QueryEscape(tag), nil)
	if err != nil {
		return ""
	}
	res, err := u.client.Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return ""
	}
	dec := json.NewDecoder(res.Body)
	for {
		var event struct {
			Error       string
			ErrorDetail json.RawMessage
		}
		err = dec.Decode(&event)
		if err == io.EOF {
			break
		}
		if err != nil || event.Error != "" || event.ErrorDetail != nil {
			return ""
		}
	}
	var image imageInfo
	if read(u.ctx, u.client, "/images/"+p.Image+"/json", &image) != nil || !digestPattern.MatchString(image.Id) || image.digest(repo, p.Digest) != p.Digest {
		return ""
	}
	return image.Id
}

func (u updater) inspect(id string) *localConfig {
	var c localConfig
	if !fullID.MatchString(id) || read(u.ctx, u.client, "/containers/"+id+"/json", &c) != nil || c.Id != id {
		return nil
	}
	return &c
}

func (u updater) matches(p UpdatePlan, checkRegistry bool) bool {
	env := new(Collector).inspectDocker(u.ctx, u.socket, false)
	var rows []Container
	if !env.Available || json.Unmarshal(env.ContainersJson, &rows) != nil {
		return false
	}
	for i, c := range rows {
		if c.ID != p.Target.ID {
			continue
		}
		update := ImageUpdate{Current: p.Current, Latest: p.Digest, Available: true, Checked: time.Now()}
		if checkRegistry {
			update = checkImage(u.ctx, u.client, c.Detail)
		}
		rows[i].Update = &update
	}
	current, err := PlanUpdate(rows, p.Target.ID)
	return err == nil && reflect.DeepEqual(*current, p)
}

func namespace(pid int) string {
	if pid <= 0 {
		return ""
	}
	ns, _ := os.Readlink(fmt.Sprintf("/proc/%d/ns/net", pid))
	return ns
}

// Docker reports an empty SandboxID on consumers. The full container:<id>
// binding and a stable owner sandbox are mandatory. Cross-check namespace
// inodes as well when the process has permission to read both links.
func sameNetwork(child, parent *localConfig) bool {
	a, b := namespace(child.State.Pid), namespace(parent.State.Pid)
	return a == "" || b == "" || a == b
}
func tunnel(pid int) bool {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/net/dev", pid))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		name, _, ok := strings.Cut(strings.TrimSpace(line), ":")
		if ok && (strings.HasPrefix(name, "tun") || strings.HasPrefix(name, "wg")) {
			return true
		}
	}
	return false
}
func (u updater) network(id, old string) string {
	c := u.inspect(id)
	if c == nil || c.State.Status != "running" || c.State.Health == nil || c.State.Health.Status != "healthy" {
		return ""
	}
	ns := c.NetworkSettings.SandboxID
	var mode string
	var ref string
	if json.Unmarshal(c.Config["Image"], &ref) != nil || json.Unmarshal(c.HostConfig["NetworkMode"], &mode) != nil || mode == "host" || mode == "none" || !fullID.MatchString(ns) || ns == old || isVPN(ref) && !tunnel(c.State.Pid) {
		return ""
	}
	return ns
}

func (u updater) ready(id string) bool {
	deadline := time.Now().Add(75 * time.Second)
	for time.Now().Before(deadline) {
		c := u.inspect(id)
		if c == nil || c.State.Status != "running" {
			return false
		}
		if c.State.Health == nil || c.State.Health.Status == "healthy" {
			return true
		}
		select {
		case <-u.ctx.Done():
			return false
		case <-time.After(time.Second):
		}
	}
	return false
}

func (u updater) create(r *replacement, owner, ns string) bool {
	data := r.spec.payload(owner)
	var created struct{ Id string }
	if data == nil || !u.write("POST", "/containers/create?name="+url.QueryEscape(r.step.Name), data, &created) || !fullID.MatchString(created.Id) {
		return false
	}
	r.id = created.Id
	c := u.inspect(r.id)
	if c == nil || c.Image != r.image {
		return false
	}
	var mode string
	if json.Unmarshal(c.HostConfig["NetworkMode"], &mode) != nil {
		return false
	}
	if owner != "" {
		if mode != "container:"+owner || ns == "" || u.network(owner, "") != ns {
			return false
		}
	} else if mode != r.step.Mode {
		return false
	}
	if r.step.State != "running" {
		return true
	}
	if !u.write("POST", "/containers/"+r.id+"/start", nil, nil) {
		return false
	}
	if !u.ready(r.id) {
		if owner != "" {
			u.write("POST", "/containers/"+r.id+"/stop?t=10", nil, nil)
		}
		return false
	}
	if owner != "" {
		c = u.inspect(r.id)
		parent := u.inspect(owner)
		if c == nil || parent == nil || json.Unmarshal(c.HostConfig["NetworkMode"], &mode) != nil || mode != "container:"+owner || u.network(owner, "") != ns || !sameNetwork(c, parent) {
			u.write("POST", "/containers/"+r.id+"/stop?t=10", nil, nil)
			return false
		}
	}
	return true
}

func executeUpdate(ctx context.Context, socket string, cmd *pb.DockerCommand, result *pb.DockerResult) *pb.DockerResult {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	u := updater{ctx, dockerClient(socket), socket}
	defer u.client.CloseIdleConnections()
	var p UpdatePlan
	if time.Now().Unix() >= cmd.Expires || json.Unmarshal(cmd.UpdatePlan, &p) != nil || p.Target.ID != cmd.Id || !u.matches(p, true) {
		return result
	}
	group := make([]replacement, 0, len(p.Dependents)+1)
	for _, s := range append([]Step{p.Target}, p.Dependents...) {
		c := u.inspect(s.ID)
		if c == nil || c.Name != "/"+s.Name || c.payload(s.Owner) == nil {
			return result
		}
		group = append(group, replacement{step: s, spec: *c, image: c.Image})
	}
	oldNS := group[0].spec.NetworkSettings.SandboxID
	if len(p.Dependents) > 0 && (oldNS == "" || u.network(cmd.Id, "") != oldNS) {
		result.FailureStage = "network"
		return result
	}
	result.FailureStage = "pull"
	group[0].image = u.pull(p)
	if group[0].image == "" || !u.matches(p, false) {
		return result
	}
	// Do not accidentally upgrade consumers whose local tag has moved.
	for _, child := range group[1:] {
		var ref string
		var img imageInfo
		if json.Unmarshal(child.spec.Config["Image"], &ref) != nil || strings.ContainsAny(ref, "?#") || strings.Contains(ref, "..") || read(ctx, u.client, "/images/"+ref+"/json", &img) != nil || img.Id != child.image {
			return result
		}
	}
	result.FailureStage = "network"
	ns := ""
	if p.Target.Owner != "" {
		ns = u.network(p.Target.Owner, "")
		if ns == "" {
			return result
		}
	}
	// Preserve stopped originals until every replacement has been checked.
	// Never remove volumes and never try a different network on failure.
	result.FailureStage = "recreate"
	for _, r := range slices.Backward(group) {
		path := "/containers/" + r.step.ID
		if r.step.State == "running" && !u.write("POST", path+"/stop?t=10", nil, nil) {
			return result
		}
		if !u.write("POST", path+"/rename?name=pilot-old-"+r.step.ID, nil, nil) {
			return result
		}
	}
	if !u.create(&group[0], p.Target.Owner, ns) {
		return result
	}
	result.Replacement = group[0].id
	if len(p.Dependents) > 0 {
		result.FailureStage = "network"
		ns = u.network(result.Replacement, oldNS)
		if ns == "" {
			return result
		}
		for i := 1; i < len(group); i++ {
			if !u.create(&group[i], result.Replacement, ns) {
				if u.network(result.Replacement, oldNS) != ns {
					for _, child := range group[1:i] {
						if child.step.State == "running" {
							u.write("POST", "/containers/"+child.id+"/stop?t=10", nil, nil)
						}
					}
				}
				return result
			}
		}
	}
	result.FailureStage = "recreate"
	final := u.inspect(result.Replacement)
	var local imageInfo
	repo, _, _ := imageTag(p.Image)
	if final == nil || final.State.Status != "running" || final.Image != group[0].image || read(ctx, u.client, "/images/"+final.Image+"/json", &local) != nil || local.Id != final.Image || local.digest(repo, p.Digest) != p.Digest {
		return result
	}
	for _, r := range slices.Backward(group) {
		if !u.write("DELETE", "/containers/"+r.step.ID, nil, nil) {
			return result
		}
	}
	result.FailureStage = ""
	result.Success = true
	return result
}
