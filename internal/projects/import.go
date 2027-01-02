package projects

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"sort"
	"strings"
)

type Branch struct {
	Name   string `json:"name"`
	Commit struct {
		ID string `json:"id"`
	} `json:"commit"`
}

func (c Connector) Branches(ctx context.Context) ([]Branch, error) {
	var all []Branch
	for page := 1; page <= 20; page++ {
		var batch []Branch
		var data []byte
		if c.GitLab {
			data = c.gitLab(ctx, fmt.Sprintf("/repository/branches?per_page=50&page=%d", page))
		} else {
			data = c.git(ctx, fmt.Sprintf("/branches?limit=50&page=%d", page))
		}
		if json.Unmarshal(data, &batch) != nil || batch == nil {
			return nil, invalidConfig
		}
		for _, b := range batch {
			if validBranch(b.Name) && commitPattern.MatchString(b.Commit.ID) {
				all = append(all, b)
			}
		}
		if len(batch) < 50 {
			return all, nil
		}
	}
	return all, nil
}

func validBranch(name string) bool {
	if len(name) > 240 || strings.Contains(name, "..") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if !slug.MatchString(part) {
			return false
		}
	}
	return true
}

func (c Connector) Environments(ctx context.Context, sha string) ([]string, error) {
	var entries []struct{ Type, Name string }
	if !commitPattern.MatchString(sha) {
		return nil, invalidConfig
	}
	if c.GitLab {
		for page := 1; page <= 20; page++ {
			var batch []struct{ Type, Name string }
			if json.Unmarshal(c.gitLab(ctx, fmt.Sprintf("/repository/tree?path=.pilot&ref=%s&per_page=100&page=%d", sha, page)), &batch) != nil {
				return nil, invalidConfig
			}
			entries = append(entries, batch...)
			if len(batch) < 100 {
				break
			}
		}
	} else if json.Unmarshal(c.git(ctx, "/contents/.pilot?ref="+sha), &entries) != nil {
		return nil, invalidConfig
	}
	var names []string
	for _, e := range entries {
		if (e.Type == "dir" || c.GitLab && e.Type == "tree") && identifier.MatchString(e.Name) {
			names = append(names, e.Name)
		}
	}
	return names, nil
}

// Import derives a candidate from one immutable commit. Existing release checks
// remain authoritative, including strict YAML, resource and secret validation.
func (c Connector) Import(ctx context.Context, b Branch, env string) (Configuration, error) {
	cfg, _, err := c.readImport(ctx, b, env)
	return cfg, err
}

// Keep the manifest from the exact read used to derive the stack.
func (c Connector) readImport(ctx context.Context, b Branch, env string) (Configuration, []byte, error) {
	var empty Configuration
	if !identifier.MatchString(env) {
		return empty, nil, invalidConfig
	}
	p := Policy{GitLab: c.GitLab, Imported: true, Environment: env, Branch: b.Name}
	read := func(name string) []byte { return c.File(ctx, b.Commit.ID, p.Directory()+name+".yml") }
	raw, stack := read("pilot"), read("compose")
	var m manifest
	var doc compose
	if !decode(raw, &m) || !decodeCompose(stack, &doc) || len(m.Deploy.Triggers) != 1 || len(doc.Services) == 0 || len(doc.Services) > 32 {
		return empty, nil, invalidConfig
	}
	p.Name, p.Stack, p.Host, p.Workflow, p.Secrets = m.Name, m.Deploy.Stack, m.Deploy.Host, m.Deploy.Triggers[0].Workflow, m.Secrets
	p.Variables = m.Variables
	p.RegistryPrivate = m.PrivateRegistry
	p.Services = doc.Services
	p.Volumes = doc.Volumes
	var names []string
	ports := map[string]bool{}
	used := map[string]bool{}
	for name, s := range doc.Services {
		if !identifier.MatchString(name) || !imageName.MatchString(s.Image) || len(s.Ports) > 1 {
			return empty, nil, invalidConfig
		}
		if len(s.Ports) > 0 {
			pub, port := s.Binding()
			host := fmt.Sprint(pub)
			if key := s.portVariable(); key != "" {
				if _, ok := p.Variables[key]; !ok {
					return empty, nil, invalidConfig
				}
				used[key] = true
				host = "${" + key + "}"
			} else if pub < 1 || pub > 65535 {
				return empty, nil, invalidConfig
			}
			if port < 1 || port > 65535 || ports[host] || s.Ports[0] != fmt.Sprintf("%s:%d", host, port) {
				return empty, nil, invalidConfig
			}
			ports[host] = true
		}
		for key, value := range s.Environment {
			if !p.Declares(key) || value != "${"+key+"}" {
				return empty, nil, invalidConfig
			}
			used[key] = true
		}
		names = append(names, name)
	}
	if len(used) != len(p.Secrets)+len(p.Variables) {
		return empty, nil, invalidConfig
	}
	sort.Strings(names)
	p.Service = names[0]
	var proxy, monitor []byte
	if m.Resources.Proxy != "" {
		proxy = read("proxy")
		var f struct {
			Hosts []struct {
				Domain, Provider, SSL string
				Routes                []struct {
					Path, Service string
					Port          int
					Websocket     bool
				}
			}
		}
		if !decode(proxy, &f) || len(f.Hosts) != 1 || len(f.Hosts[0].Routes) != 1 {
			return empty, nil, invalidConfig
		}
		h := f.Hosts[0]
		p.Domain, p.Provider, p.Service = h.Domain, h.Provider, h.Routes[0].Service
		if p.Domain == "" {
			return empty, nil, invalidConfig
		}
	}
	primary := p.Services[p.Service]
	p.Image = primary.Image
	if p.RegistryPrivate {
		for _, service := range p.Services {
			if strings.Split(service.Image, "/")[0] != strings.Split(p.Image, "/")[0] {
				return empty, nil, invalidConfig
			}
		}
	}
	p.Publish, p.Port = primary.Binding()
	p.Healthcheck = m.Deploy.Healthcheck != nil
	p.Rollback = m.Deploy.Rollback != nil
	p.Monitor = m.Resources.Monitoring != ""
	var endpoint string
	if p.Monitor {
		monitor = read("monitoring")
		var f struct{ URL, Interval string }
		if !decode(monitor, &f) {
			return empty, nil, invalidConfig
		}
		endpoint = f.URL
	}
	if p.Healthcheck {
		endpoint = m.Deploy.Healthcheck.URL
	}
	if endpoint != "" {
		p.HealthPath = strings.TrimPrefix(endpoint, "https://"+p.Domain)
	}
	for _, ref := range p.Secrets {
		if !strings.HasPrefix(ref, "secret://"+p.Name+"/") {
			return empty, nil, invalidConfig
		}
	}
	if p.Check(raw, stack) != "" || p.CheckResources(proxy, monitor) != "" {
		return empty, nil, invalidConfig
	}
	cfg := Configuration{Policy: p, Origin: c.Origin, Repo: c.Repository.Name, RepoID: c.Repository.ID, PrivateRegistry: m.PrivateRegistry}
	data, _ := json.Marshal([]Configuration{cfg})
	if _, err := Configurations(string(data)); err != nil {
		return empty, nil, err
	}
	return cfg, raw, nil
}

func validRepoName(name string, gitlab bool) bool {
	parts := strings.Split(name, "/")
	if len(parts) < 2 || (!gitlab && len(parts) != 2) {
		return false
	}
	for _, part := range parts {
		if !slug.MatchString(part) {
			return false
		}
	}
	return true
}

func (c Connector) ValidSource() bool {
	return validRepoName(c.Repository.Name, c.GitLab) && strings.HasPrefix(c.Origin, "https://")
}

// Follows accepts changes inside the authorized deployment boundary.
// Credentials and infrastructure permissions cannot be expanded by a push.
func (p Policy) Follows(old Policy) bool {
	if len(old.Variables) != len(p.Variables) {
		return false
	}
	for key := range old.Variables {
		if _, ok := p.Variables[key]; !ok {
			return false
		}
	}
	return old.GitLab == p.GitLab && old.Imported && p.Imported && old.Name == p.Name && old.Environment == p.Environment &&
		old.Branch == p.Branch && old.Workflow == p.Workflow && old.Stack == p.Stack && old.Host == p.Host &&
		old.Domain == p.Domain && old.Provider == p.Provider && maps.Equal(old.Secrets, p.Secrets) &&
		old.RegistryPrivate == p.RegistryPrivate && (!p.RegistryPrivate || strings.Split(old.Image, "/")[0] == strings.Split(p.Image, "/")[0])
}
