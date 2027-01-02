package projects

import (
	"errors"
	"maps"
	"strconv"
	"strings"
)

// Only the host side of an imported port mapping can reference a plain input.
func (s ServiceSpec) portVariable() string {
	if len(s.Ports) != 1 {
		return ""
	}
	host, _, ok := strings.Cut(s.Ports[0], ":")
	if !ok || !strings.HasPrefix(host, "${") || !strings.HasSuffix(host, "}") {
		return ""
	}
	return host[2 : len(host)-1]
}

// PublishedPorts pins variable bindings without changing the imported policy
// used for release verification and permission checks.
func (p Policy) PublishedPorts(values map[string]string) (map[string]int, error) {
	var resolved map[string]int
	seen := map[int]bool{}
	for name, s := range p.Services {
		pub, _ := s.Binding()
		if key := s.portVariable(); key != "" {
			raw := values[key]
			port, err := strconv.Atoi(raw)
			if _, ok := p.Variables[key]; !ok || err != nil || port < 1 || port > 65535 || strconv.Itoa(port) != raw {
				return nil, errors.New("Inserisci una porta da 1 a 65535 per " + key + ".")
			}
			if resolved == nil {
				resolved = map[string]int{}
			}
			resolved[name] = port
			pub = port
		}
		if pub != 0 {
			if seen[pub] {
				return nil, errors.New("La porta è già assegnata a un altro servizio dello stack.")
			}
			seen[pub] = true
		}
	}
	return resolved, nil
}

func (p Policy) WithPublishedPorts(ports map[string]int) Policy {
	if len(ports) == 0 {
		return p
	}
	p.Services = maps.Clone(p.Services)
	for name, port := range ports {
		spec := p.Services[name]
		_, internal := spec.Binding()
		spec.Ports = []string{strconv.Itoa(port) + ":" + strconv.Itoa(internal)}
		p.Services[name] = spec
		if name == p.Service {
			p.Publish = port
		}
	}
	return p
}
