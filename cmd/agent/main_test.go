package main

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pilot/internal/agents"
)

func TestRegisterIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "identity.json")
	register := func(cert string) error {
		_, err := registerIdentity(path, func() (agents.KeyPair, error) {
			return agents.KeyPair{DER: []byte(cert), Key: make(ed25519.PrivateKey, ed25519.PrivateKeySize)}, nil
		})
		return err
	}
	check := func(file, cert string) {
		t.Helper()
		pair, err := agents.Load(file)
		if err != nil || !bytes.Equal(pair.DER, []byte(cert)) {
			t.Fatalf("unexpected identity in %s: %v", file, err)
		}
		if info, err := os.Stat(file); err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatal("identity permissions")
		}
	}
	if err := register("original"); err != nil {
		t.Fatal(err)
	}
	denied := errors.New("invalid invitation")
	_, err := registerIdentity(path, func() (agents.KeyPair, error) { return agents.KeyPair{}, denied })
	if !errors.Is(err, denied) {
		t.Fatal("invitation ignored")
	}
	check(path, "original")
	if err := register("replacement"); err != nil {
		t.Fatal(err)
	}
	check(path, "replacement")
	backups, err := filepath.Glob(path + ".bak-*")
	if err != nil || len(backups) != 1 {
		t.Fatal("expected one backup")
	}
	check(backups[0], "original")
}

func TestServiceRegistration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "identity.json")
	config := agents.ServiceConfig{Server: "pilot.example.org:8091", Console: true, AssistantConsole: true, AssistantShell: "pilot-ai"}
	_, err := registerIdentity(path, func() (agents.KeyPair, error) {
		return agents.KeyPair{Service: &config, DeployRoot: "/srv/stacks", DER: []byte("cert"), Key: make(ed25519.PrivateKey, ed25519.PrivateKeySize)}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := agents.Load(path)
	if err != nil || loaded.Service == nil || *loaded.Service != config || loaded.DeployRoot != "/srv/stacks" {
		t.Fatalf("service settings not preserved: %v", err)
	}
	var calls []string
	err = activateService(func(args ...string) error {
		calls = append(calls, strings.Join(args, " "))
		return nil
	})
	if err != nil || strings.Join(calls, ",") != "enable pilot-agent.service,restart pilot-agent.service" {
		t.Fatal(calls, err)
	}
	denied := errors.New("disabled")
	if err := activateService(func(args ...string) error {
		if args[0] != "enable" {
			t.Fatal("restart after enable failure")
		}
		return denied
	}); !errors.Is(err, denied) {
		t.Fatal(err)
	}
}

func TestValidateServiceCommand(t *testing.T) {
	const service = "{ path=/usr/bin/pilot-agent ; argv[]=/usr/bin/pilot-agent --systemd ; ignore_errors=no ; }"
	if err := validateServiceCommand(service); err != nil {
		t.Fatal(err)
	}
	for _, unit := range []string{
		"",
		strings.Replace(service, "--systemd", "--token-file /var/lib/pilot-agent/token", 1),
		strings.Replace(service, "--systemd", "--systemd --register", 1),
		service + " ; " + service,
	} {
		if err := validateServiceCommand(unit); err == nil || strings.Contains(err.Error(), "token") {
			t.Fatalf("expected a safe error for incompatible unit, got %v", err)
		}
	}
}
