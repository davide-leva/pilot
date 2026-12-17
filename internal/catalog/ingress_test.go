package catalog

import (
	"encoding/json"
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

func TestLocationPatchPreservesOpaqueFields(t *testing.T) {
	var doc map[string]any
	raw := `{"advanced_config":"PRIVATE","locations":[{"path":"/api/","forward_port":9000,"forward_host":"studio","forward_scheme":"http","advanced_config":"PRIVATE"},{"path":"/other/","forward_port":9001,"advanced_config":"PRIVATE"}]}`
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatal(err)
	}
	c := Change{Comparison: Comparison{Desired: Resource{Path: "/api/", Upstream: "http://studio:9001"}}, fields: map[string]any{}}
	if err := c.locationFields(doc); err != nil {
		t.Fatal(err)
	}
	original := doc["locations"].([]any)
	updated := c.fields["locations"].([]any)
	if original[0].(map[string]any)["forward_port"] != float64(9000) || !reflect.DeepEqual(original[1], updated[1]) || updated[0].(map[string]any)["advanced_config"] != "PRIVATE" || updated[0].(map[string]any)["forward_port"] != float64(9001) {
		t.Fatal("unrelated field changed")
	}
	data, _ := json.Marshal(c)
	if strings.Contains(string(data), "PRIVATE") {
		t.Fatal("raw directives leaked")
	}
	doc["locations"] = append(original, original[0])
	if c.locationFields(doc) == nil {
		t.Fatal("duplicate path permitted")
	}
}

func TestIngressConflicts(t *testing.T) {
	enabled := true
	a := Resource{Key: "1/a.test", Domain: "a.test", Upstream: "https://b.test", Enabled: &enabled}
	b := Resource{Key: "2/b.test", Domain: "b.test", Upstream: "https://c.test", Enabled: &enabled}
	state := Snapshot{"redirects": {a, b}}
	if redirectCycle(state, a) {
		t.Fatal("acyclic chain rejected")
	}
	b.Upstream = "https://a.test"
	if !redirectCycle(state, b) {
		t.Fatal("cycle not detected")
	}
	loc := Resource{Domain: "studio.test", Path: "/api/"}
	if !overlaps(Snapshot{"locations": {loc, {Domain: loc.Domain, Path: "/api/private/"}}}, loc) {
		t.Fatal("ambiguous prefixes")
	}
	for _, target := range []string{"https://user:pass@studio.test", "https://studio.test/path", "https://evil.test?token=x", "file:///tmp"} {
		if RedirectTarget(target) != "" {
			t.Fatal(target)
		}
	}
	for _, target := range []string{"gitea:0", "gitea:65536", "gitea/a:22", "foo;bar:80"} {
		if StreamTarget(target) != "" {
			t.Fatal(target)
		}
	}
}
func TestStreamNamespaceAndBinding(t *testing.T) {
	want := Resource{Protocol: "tcp", Listen: "192.0.2.11:22"}
	host := netip.MustParseAddrPort(want.Listen)
	for _, tc := range []struct {
		ip, protocol string
		occupied     bool
	}{
		{"0.0.0.0", "tcp", true}, {"::", "tcp", true}, {"::ffff:192.0.2.11", "tcp", true}, {"192.0.2.10", "tcp", false}, {"192.0.2.11", "udp", false},
	} {
		if occupied([]socket{{tc.protocol, tc.ip, 22}}, want.Protocol, host) != tc.occupied {
			t.Fatal(tc)
		}
	}
	n := networkState{Addresses: []string{"192.0.2.11"}, Proxy: []socket{{"tcp", "0.0.0.0", 2222}}, Host: []socket{{"tcp", "0.0.0.0", 22}}}
	if err := n.check(want, 2222); err == nil || !strings.Contains(err.Error(), "occupato") {
		t.Fatal(err)
	}
	n.Published, n.Host = n.Host, nil
	if err := n.check(want, 2222); err == nil || !strings.Contains(err.Error(), "occupato") {
		t.Fatal(err)
	}
	n.Published = nil
	if err := n.check(want, 2222); err == nil || !strings.Contains(err.Error(), "non supporta") {
		t.Fatal(err)
	}
	want.Listen = "0.0.0.0:2223"
	if err := n.check(want, 2222); err != nil {
		t.Fatal(err)
	}
	n.Proxy = append(n.Proxy, socket{"tcp", "::", 2223})
	if n.check(want, 2222) == nil {
		t.Fatal("proxy collision allowed")
	}
	n.Proxy = nil
	if n.check(want, 2222) == nil {
		t.Fatal("missing socket allowed")
	}
}
