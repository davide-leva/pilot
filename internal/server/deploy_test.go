package server

import (
	"pilot/internal/projects"
	"testing"
)

func TestRollbackGuard(t *testing.T) {
	c := projects.Connector{Policy: projects.Policy{Rollback: true}}
	p := releasePlan{HostID: 5, Agent: "a", Scope: "scope", Before: "old"}
	old := p
	old.Target = p.Before
	if rollbackReason(c, p, &old) != "" {
		t.Fatal("valid rollback refused")
	}
	if rollbackReason(c, p, nil) == "" {
		t.Fatal("missing release")
	}
	p.Irreversible = true
	if rollbackReason(c, p, &old) == "" {
		t.Fatal("irreversible migration")
	}
	p.Irreversible = false
	old.Agent = "other"
	if rollbackReason(c, p, &old) == "" {
		t.Fatal("agent changed")
	}
}
