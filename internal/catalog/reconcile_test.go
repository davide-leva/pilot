package catalog

import "testing"

func TestCompare(t *testing.T) {
	route := Resource{Key: "2/app.test", Domain: "app.test", Upstream: "https://up.test:443", TLS: true}
	rule := Binding{Kind: "routes", Desired: route, Service: "Studio", Upstream: "https://up.test", TLS: true}
	snap := Snapshot{"routes": {route}}
	check := func(expected string, ready bool) {
		t.Helper()
		got := Compare(snap, []Binding{rule}, ready)
		if len(got) != 1 || got[0].Status != expected {
			t.Fatalf("expected %s, got %+v", expected, got)
		}
	}
	check("aligned", true)
	check("unknown", false)
	rule.Websocket = true
	check("changed", true)
	snap["routes"] = append(snap["routes"], Resource{Key: "2/another.test", Domain: "another.test"})
	check("conflict", true)
	snap["routes"] = nil
	check("missing", true)
	route.Key = "3/app.test"
	snap["routes"] = []Resource{route}
	check("conflict", true)
	rule = Binding{Kind: "records", Desired: Resource{Key: "abc", Name: "app.test", RecordType: "A", Value: "192.0.2.1"}}
	snap["records"] = []Resource{rule.Desired}
	check("aligned", true)
	rule.Desired.Value = "192.0.2.2"
	check("changed", true)
	rule.Desired.Name = "new.test"
	check("conflict", true)
	if len(Compare(snap, nil, true)) != 0 {
		t.Fatal("external objects must be excluded")
	}
}
