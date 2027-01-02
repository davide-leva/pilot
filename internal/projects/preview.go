// Package projects inspects declarations without running Compose or resolving secrets.
package projects

import (
	"bytes"
	"io"
	"maps"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Policy records the imported snapshot. Deployment grants are scoped separately.
type Policy struct {
	Variables                                           map[string]Variable       `json:"variables,omitempty"`
	GitLab                                              bool                      `json:"gitlab,omitempty"`
	Volumes                                             map[string]map[string]any `json:"volumes,omitempty"`
	Services                                            map[string]ServiceSpec    `json:"services,omitempty"`
	Imported                                            bool                      `json:"imported,omitempty"`
	RegistryPrivate                                     bool                      `json:"registry_private,omitempty"`
	HealthPath                                          string                    `json:"health_path,omitempty"`
	Environment                                         string                    `json:"environment,omitempty"`
	Name, Host, Stack, Workflow, Branch, Image, Service string
	Secrets                                             map[string]string
	Domain, Provider                                    string
	Port, Publish                                       int
	Monitor, Healthcheck, Rollback                      bool
}

func (p Policy) ProbePath() string {
	if p.HealthPath == "" {
		return "/api/health"
	}
	return p.HealthPath
}
func (p Policy) Directory() string {
	if p.Environment == "" {
		return ".pilot/"
	}
	if p.Imported {
		return ".pilot/" + p.Environment + "/"
	}
	return ".pilot/targets/" + p.Environment + "/"
}

// Variable describes a plain input. Its value belongs to the project settings.
type Variable struct {
	Label string `yaml:"label,omitempty" json:"label,omitempty"`
}

type manifest struct {
	Variables       map[string]Variable
	PrivateRegistry bool `yaml:"private_registry"`
	Version         int
	Name            string
	Deploy          struct {
		Host, Stack, Compose string
		Irreversible         bool
		Healthcheck          *struct {
			URL, Timeout string
			Retries      int
		}
		Rollback *struct {
			Enabled   bool
			OnFailure bool `yaml:"on_failure"`
		}
		Triggers []struct{ Event, Workflow, Branch string }
	}
	Secrets   map[string]string
	Resources struct{ Proxy, Monitoring string }
}

type ServiceSpec struct {
	ContainerName string `yaml:"container_name,omitempty" json:"container_name,omitempty"`
	Volumes       []any  `yaml:"volumes,omitempty" json:"volumes,omitempty"`
	Image         string
	Environment   map[string]string `yaml:"environment,omitempty"`
	Ports         []string          `yaml:"ports,omitempty"`
}
type compose struct {
	Services map[string]ServiceSpec
	Volumes  map[string]map[string]any `yaml:"volumes,omitempty" json:"volumes,omitempty"`
}

func (s ServiceSpec) Binding() (int, int) {
	if len(s.Ports) != 1 {
		return 0, 0
	}
	a, b, _ := strings.Cut(s.Ports[0], ":")
	pub, _ := strconv.Atoi(a)
	port, _ := strconv.Atoi(b)
	return pub, port
}

// Reject aliases, merge keys, custom tags and additional documents before
// decoding the allowlisted subset. Parser errors may contain secrets.
func plain(n *yaml.Node, depth int) bool {
	if depth > 12 || n.Anchor != "" || n.Kind == yaml.AliasNode || n.Style&yaml.TaggedStyle != 0 || n.ShortTag() == "!!merge" {
		return false
	}
	for _, child := range n.Content {
		if !plain(child, depth+1) {
			return false
		}
	}
	return true
}

func decode(raw []byte, out any) bool {
	if len(raw) > 65536 {
		return false
	}
	var root yaml.Node
	d := yaml.NewDecoder(bytes.NewReader(raw))
	if d.Decode(&root) != nil || !plain(&root, 0) || d.Decode(&yaml.Node{}) != io.EOF {
		return false
	}
	d = yaml.NewDecoder(bytes.NewReader(raw))
	d.KnownFields(true)
	return d.Decode(out) == nil
}

// Check returns only fixed diagnostics. A successful preview never implies a
// verified build, an approved digest or permission to deploy.
func (p Policy) Check(config, stack []byte) string {
	var m manifest
	if !decode(config, &m) || m.Version != 1 || m.Name != p.Name || m.Deploy.Compose != "compose.yml" {
		return "Il manifest non rispetta lo schema v1 del progetto."
	}
	if p.Imported && m.PrivateRegistry != p.RegistryPrivate {
		return "Opzioni di deploy non autorizzate."
	}
	if m.Deploy.Host != p.Host || m.Deploy.Stack != p.Stack {
		return "Host o stack fuori dai permessi del progetto."
	}
	if len(m.Deploy.Triggers) != 1 {
		return "Serve un solo trigger di build."
	}
	t := m.Deploy.Triggers[0]
	if t.Event != "build.success" || t.Workflow != p.Workflow || t.Branch != p.Branch {
		return "Il workflow o il ramo non corrispondono alla regola di Pilot."
	}
	if !maps.Equal(m.Variables, p.Variables) || !p.validVariables() {
		return "Le variabili non corrispondono al manifest autorizzato."
	}
	if !maps.Equal(m.Secrets, p.Secrets) {
		return "Il riferimento al secret non è autorizzato."
	}
	if p.Domain != "" && m.Resources.Proxy != "proxy.yml" || p.Domain == "" && m.Resources.Proxy != "" || p.Monitor && m.Resources.Monitoring != "monitoring.yml" || !p.Monitor && m.Resources.Monitoring != "" {
		return "I file delle risorse non corrispondono ai permessi del progetto."
	}
	if (m.Deploy.Healthcheck != nil) != p.Healthcheck || (m.Deploy.Rollback != nil) != p.Rollback || p.Rollback && (!m.Deploy.Rollback.Enabled || !m.Deploy.Rollback.OnFailure) {
		return "Le regole di verifica o ripristino non sono autorizzate."
	}
	if h := m.Deploy.Healthcheck; h != nil && (p.Domain == "" || h.URL != "https://"+p.Domain+p.ProbePath() || h.Timeout != "60s" || h.Retries != 5) {
		return "Controllo di salute non autorizzato."
	}
	var c compose
	if p.Imported {
		if !decodeCompose(stack, &c) || !p.matchesCompose(c) {
			return "Servizi Compose diversi da quelli importati."
		}
		return ""
	}
	if !decodeCompose(stack, &c) || len(c.Services) != 1 || len(c.Volumes) > 0 {
		return "Compose contiene servizi o opzioni non autorizzati."
	}
	s, ok := c.Services[p.Service]
	if !ok || len(s.Volumes) > 0 || s.Image != p.Image {
		return "Il servizio o l’immagine non sono autorizzati."
	}
	if len(s.Environment) != len(p.Secrets)+len(p.Variables) {
		return "Il numero di variabili non corrisponde al manifest."
	}
	for name := range s.Environment {
		if !p.Declares(name) || s.Environment[name] != "${"+name+"}" {
			return "Le variabili del servizio non corrispondono ai riferimenti autorizzati."
		}
	}
	if p.Publish == 0 && len(s.Ports) != 0 || p.Publish > 0 && (len(s.Ports) != 1 || s.Ports[0] != strconv.Itoa(p.Publish)+":"+strconv.Itoa(p.Port)) {
		return "Pubblicazione di porta non autorizzata."
	}
	return ""
}

func (p Policy) CheckResources(proxy, monitor []byte) string {
	if p.Domain != "" {
		var routes struct {
			Hosts []struct {
				Domain, Provider, SSL string
				Routes                []struct {
					Path, Service string
					Port          int
					Websocket     bool
				}
			}
		}
		if !decode(proxy, &routes) || len(routes.Hosts) != 1 {
			return "Configurazione del proxy non valida."
		}
		h := routes.Hosts[0]
		if h.Domain != p.Domain || h.Provider != p.Provider || h.SSL != "automatic" || len(h.Routes) != 1 {
			return "Dominio, provider o TLS non autorizzati."
		}
		r := h.Routes[0]
		if r.Path != "/" || r.Service != p.Service || r.Port != p.Port || r.Websocket {
			return "Percorso o destinazione del proxy non autorizzati."
		}
	}
	if p.Monitor {
		var m struct {
			URL      string
			Interval string
		}
		if !decode(monitor, &m) || m.URL != "https://"+p.Domain+p.ProbePath() || m.Interval != "60s" {
			return "Controllo di monitoraggio non autorizzato."
		}
	}
	return ""
}

// ResolvedCompose is reconstructed from grants already matched to the files
// at the workflow SHA. It never interpolates runtime secret values.
func (p Policy) ResolvedCompose(digest string) string {
	if !digestPattern.MatchString(digest) {
		return ""
	}
	return p.compose(p.Image + "@" + digest)
}
func (p Policy) StackCompose(digests map[string]string) string {
	services := maps.Clone(p.Services)
	for name, s := range services {
		if digests != nil {
			if !digestPattern.MatchString(digests[name]) {
				return ""
			}
			s.Image += "@" + digests[name]
		}
		services[name] = s
	}
	data, _ := yaml.Marshal(compose{Services: services, Volumes: p.Volumes})
	return string(data)
}
func (p Policy) compose(image string) string {
	if p.Imported {
		return p.StackCompose(nil)
	}
	env := map[string]string{}
	for name := range p.Secrets {
		env[name] = "${" + name + "}"
	}
	for name := range p.Variables {
		env[name] = "${" + name + "}"
	}
	service := map[string]any{"image": image}
	if len(env) > 0 {
		service["environment"] = env
	}
	if p.Publish > 0 {
		service["ports"] = []string{strconv.Itoa(p.Publish) + ":" + strconv.Itoa(p.Port)}
	}
	data, err := yaml.Marshal(map[string]any{"services": map[string]any{p.Service: service}})
	if err != nil {
		return ""
	}
	return string(data)
}

// Files contains canonical declarations only. Never return untrusted YAML,
// comments or environment values from the repository to the browser.
func (p Policy) Files() map[string]string {
	files := map[string]string{}
	put := func(name string, v any) {
		if data, err := yaml.Marshal(v); err == nil {
			files[name] = string(data)
		}
	}
	type object = map[string]any
	deploy := object{"host": p.Host, "stack": p.Stack, "compose": "compose.yml", "triggers": []object{{"event": "build.success", "branch": p.Branch, "workflow": p.Workflow}}}
	root := object{"version": 1, "name": p.Name, "deploy": deploy}
	if p.RegistryPrivate {
		root["private_registry"] = true
	}
	if len(p.Variables) > 0 {
		root["variables"] = p.Variables
	}
	if len(p.Secrets) > 0 {
		root["secrets"] = p.Secrets
	}
	if p.Domain != "" {
		resources := object{"proxy": "proxy.yml"}
		root["resources"] = resources
		url := "https://" + p.Domain + p.ProbePath()
		if p.Healthcheck {
			deploy["healthcheck"] = object{"url": url, "timeout": "60s", "retries": 5}
		}
		if p.Rollback {
			deploy["rollback"] = object{"enabled": true, "on_failure": true}
		}
		if p.Monitor {
			resources["monitoring"] = "monitoring.yml"
			put("monitoring.yml", object{"url": url, "interval": "60s"})
		}
		put("proxy.yml", object{"hosts": []object{{"domain": p.Domain, "provider": p.Provider, "ssl": "automatic", "routes": []object{{"path": "/", "service": p.Service, "port": p.Port}}}}})
	}
	put("pilot.yml", root)
	files["compose.yml"] = p.compose(p.Image)
	return files
}
