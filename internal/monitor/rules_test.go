package monitor

import (
	"testing"
	"time"
)

func TestPersistentThreshold(t *testing.T) {
	r := Rule{Group: "host", Duration: 20, Join: "all", Conditions: []Condition{{"disk", "gt", 90.0}}}
	var state State
	for _, tc := range []struct {
		sec   int
		disk  any
		event string
	}{
		{0, 95.0, ""}, {10, 95.0, ""}, {30, 95.0, ""}, {40, nil, ""}, {50, 95.0, ""}, {60, 95.0, ""}, {70, 95.0, "alert"}, {70, 95.0, ""}, {80, nil, ""}, {100, 95.0, ""}, {110, 90.0, "recovery"}, {120, 80.0, ""},
	} {
		at := time.Unix(int64(10000+tc.sec), 0)
		if got := state.observe(r, Resource{"disk": tc.disk, "sample": float64(at.UnixMilli())}, at); got != tc.event {
			t.Fatalf("at %d: %s (%+v)", tc.sec, got, state)
		}
	}
}
func TestUnknownAndMaintenance(t *testing.T) {
	r := Rule{Group: "service", Join: "any", Conditions: []Condition{{"status", "eq", "down"}, {"tls", "eq", "no"}}}
	var s State
	now := time.Now()
	if s.observe(r, Resource{"tls": "no"}, now) != "alert" {
		t.Fatal("decisive match missed")
	}
	if s.observe(r, Resource{"tls": "yes"}, now.Add(time.Second)) != "" || !s.Active {
		t.Fatal("unknown caused recovery")
	}
	if s.observe(r, Resource{"skip": true, "tls": "no"}, now.Add(2*time.Second)) != "" || s.Active {
		t.Fatal("maintenance did not reset state")
	}
}
