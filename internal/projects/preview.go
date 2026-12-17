// Package projects inspects declarations without running Compose or resolving secrets.
package projects

import (
	"bytes"
	"io"

	"go.yaml.in/yaml/v3"
)

// Policy is supplied by Pilot, independently of the repository.
type Policy struct {
	Name, Host, Stack, Workflow, Branch, Image, Service, Variable, Ref string
}

type manifest struct {
	Version int
	Name    string
	Deploy  struct {
		Host, Stack, Compose string
		Triggers             []struct{ Event, Workflow, Branch string }
	}
	Secrets map[string]string
}

type compose struct {
	Services map[string]struct {
		Image       string
		Environment map[string]string
	}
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
	if len(m.Secrets) != 1 || m.Secrets[p.Variable] != p.Ref {
		return "Il riferimento al secret non è autorizzato."
	}
	var c compose
	if !decode(stack, &c) || len(c.Services) != 1 {
		return "Compose contiene servizi o opzioni non autorizzati."
	}
	s, ok := c.Services[p.Service]
	if !ok || s.Image != p.Image {
		return "Il servizio o l’immagine non sono autorizzati."
	}
	if len(s.Environment) != 1 || s.Environment[p.Variable] != "${"+p.Variable+"}" {
		return "Le variabili del servizio non corrispondono ai riferimenti autorizzati."
	}
	return ""
}
