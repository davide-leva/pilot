package inventory

import (
	"errors"
	"strings"
	"testing"
)

func member(key, stack, mode string) Container {
	c := Container{ID: strings.Repeat(key, 64), Names: []string{"/" + key}, State: "running", Mode: mode, Detail: &Inspection{}}
	c.Labels.Project = stack
	c.Labels.Service = key
	c.Detail.Id = c.ID
	c.Detail.HostConfig.NetworkMode = mode
	c.Detail.State.Status = c.State
	c.Detail.State.StartedAt = "before"
	return c
}

func TestSharedNamespace(t *testing.T) {
	owner := member("a", "vpn", "bridge")
	owner.Labels.Service = "gluetun"
	owner.Names = []string{"/gluetun"}
	app := member("b", "vpn", "service:gluetun")
	other := member("c", "media", "container:gluetun")
	isolated := member("d", "other", "bridge")
	rows := []Container{owner, app, other, isolated}
	for _, tc := range []struct{ action, id, stack string }{
		{"docker.restart", owner.ID, ""}, {"docker.stop", "", "vpn"},
	} {
		if _, err := Steps(rows, tc.action, tc.id, tc.stack); !errors.Is(err, ErrDependency) {
			t.Fatalf("expected block for %v, got %v", tc, err)
		}
	}
	if steps, err := Steps(rows, "docker.restart", isolated.ID, ""); err != nil || len(steps) != 1 || steps[0].Owner != "" {
		t.Fatal(steps, err)
	}
	if _, err := Steps(rows, "docker.restart", app.ID, ""); !errors.Is(err, ErrHealth) {
		t.Fatal(err)
	}
	owner.Detail.State.Health = &struct{ Status string }{"healthy"}
	if steps, err := Steps(rows, "docker.restart", other.ID, ""); err != nil || steps[0].Owner != owner.ID {
		t.Fatal(steps, err)
	}
	if steps, err := Steps(rows[:2], "docker.stop", "", "vpn"); err != nil || len(steps) != 2 || steps[1].ID != owner.ID {
		t.Fatal(steps, err)
	}
	for _, mode := range []string{"container:missing", "container:c", "container:", "container:b"} {
		rows[2] = member("c", "media", mode)
		if _, err := Steps(rows, "docker.stop", owner.ID, ""); !errors.Is(err, ErrDependency) {
			t.Fatal(mode, err)
		}
	}
}

func TestDockerVerification(t *testing.T) {
	c := member("a", "web", "bridge")
	rows := []Container{c}
	steps, err := Steps(rows, "docker.restart", c.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if Verified("docker.restart", steps[0], rows) {
		t.Fatal("unchanged start time")
	}
	c.Detail.State.StartedAt = "after"
	if !Verified("docker.restart", steps[0], rows) {
		t.Fatal("restart not recognized")
	}
	rows[0].Mode = "host"
	if Verified("docker.restart", steps[0], rows) {
		t.Fatal("network changed")
	}
}
