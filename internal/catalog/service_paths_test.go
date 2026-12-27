package catalog

import "testing"

func TestServicePaths(t *testing.T) {
	p := Publication{Domain: "app.example.org", Target: "10.0.0.1", Upstream: "http://backend:80"}
	for _, r := range []ServicePath{{"/api/v2", "http://host"}, {"/api", "http://host"}, {"/", "http://host"}, {"/other", "http://app.example.org"}, {"/auth", "http://user:password@backend"}, {"/x", "http://backend/extra"}, {"/foo;", "http://host"}} {
		p.Paths = []ServicePath{{"/api", "http://backend"}, r}
		if p.Inspect(nil, nil) == nil {
			t.Errorf("accepted %+v", r)
		}
	}
	p.Paths = []ServicePath{{"/api", "http://backend"}}
	on := true
	key := "1/" + p.Domain
	state := Snapshot{"routes": {{Key: key, Domain: p.Domain, Upstream: p.Upstream, Enabled: &on}}}
	if p.Inspect(nil, state) == nil {
		t.Fatal("missing location")
	}
	state["locations"] = []Resource{{Key: key + "/api", Path: "/api", Domain: p.Domain, Upstream: "http://backend:80"}}
	if err := p.Inspect(nil, state); err != nil {
		t.Fatal(err)
	}
	state["locations"][0].Custom = true
	if p.Inspect(nil, state) == nil {
		t.Fatal("unexpected directives")
	}
}
