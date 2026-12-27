package catalog

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
)

type ServicePath struct {
	Path     string `json:"path"`
	Upstream string `json:"upstream"`
}

type npmLocation struct {
	Path        string `json:"path"`
	Scheme      string `json:"forward_scheme"`
	Host        string `json:"forward_host"`
	Port        int    `json:"forward_port"`
	Advanced    string `json:"advanced_config"`
	ForwardPath string `json:"forward_path,omitempty"`
}

func (p Publication) locations() ([]npmLocation, error) {
	out := make([]npmLocation, 0, len(p.Paths))
	for i, r := range p.Paths {
		origin := ProxyOrigin(r.Upstream)
		u, err := url.Parse(origin)
		if !prefix.MatchString(r.Path) || strings.Contains(r.Path, "//") || err != nil || origin == "" || !hostname.MatchString(u.Hostname()) || u.Hostname() == p.Domain {
			return nil, errors.New("Controlla i percorsi e le destinazioni HTTP o HTTPS senza percorso.")
		}
		for _, other := range p.Paths[:i] {
			if strings.HasPrefix(other.Path, r.Path) || strings.HasPrefix(r.Path, other.Path) {
				return nil, errors.New("I percorsi del proxy non possono sovrapporsi.")
			}
		}
		port, _ := strconv.Atoi(u.Port())
		out = append(out, npmLocation{Path: r.Path, Scheme: u.Scheme, Host: u.Hostname(), Port: port})
	}
	return out, nil
}

func (p Publication) matchesPaths(s Snapshot, key string) bool {
	if len(p.Paths) == 0 {
		return true
	}
	want := map[string]string{}
	for _, r := range p.Paths {
		want[r.Path] = ProxyOrigin(r.Upstream)
	}
	for _, r := range s["locations"] {
		if r.Domain != p.Domain {
			continue
		}
		if r.Key != key+r.Path || want[r.Path] != r.Upstream || r.Custom {
			return false
		}
		delete(want, r.Path)
	}
	return len(want) == 0
}
