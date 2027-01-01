package monitor

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestFreshServiceDNS(t *testing.T) {
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var octet, queries atomic.Uint32
	done := make(chan struct{})
	defer func() {
		conn.Close()
		<-done
	}()
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		for {
			n, peer, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			var msg dnsmessage.Message
			if msg.Unpack(buf[:n]) != nil || len(msg.Questions) != 1 {
				t.Error("bad question")
				return
			}
			q := msg.Questions[0]
			if q.Name.String() != "web.pilot.test." {
				t.Error("unexpected DNS name", q.Name)
				return
			}
			msg.Response = true
			msg.Authoritative = true
			v := octet.Load()
			if v == 0 {
				msg.RCode = dnsmessage.RCodeNameError
			}
			if q.Type == dnsmessage.TypeA {
				queries.Add(1)
				if v != 0 {
					msg.Answers = []dnsmessage.Resource{{
						Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, Type: q.Type, TTL: 86400},
						Body:   &dnsmessage.AResource{A: [4]byte{192, 0, 2, byte(v)}},
					}}
				}
			}
			raw, err := msg.Pack()
			if err != nil {
				t.Error(err)
				return
			}
			if _, err = conn.WriteTo(raw, peer); err != nil {
				return
			}
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	probe := target{Domain: "web.pilot.test", IP: "192.0.2.1", Upstream: "http://web.pilot.test", dns: probeDNS{zone: "pilot.test", server: conn.LocalAddr().String()}}
	for i, tc := range []struct {
		octet              uint32
		kind, code, detail string
	}{
		{0, "dns", "down", "Nome non risolto"},
		{1, "dns", "up", "192.0.2.1"},
		{2, "dns", "down", "DNS diverso dall’IP del proxy atteso (192.0.2.1)"},
		{2, "public", "down", "DNS diverso dall’IP del proxy atteso (192.0.2.1)"},
		{0, "origin", "down", "Nome non risolto"},
		{1, "dns", "up", "192.0.2.1"},
	} {
		octet.Store(tc.octet)
		result := probe.run(ctx, tc.kind)
		if result.Code != tc.code || result.Detail != tc.detail || queries.Load() < uint32(i+1) {
			t.Fatalf("step %d: %+v, queries %d", i, result, queries.Load())
		}
	}
}

func TestProbeDNSZone(t *testing.T) {
	t.Setenv("PILOT_TECHNITIUM_URL", "https://[2001:db8::1]:53443")
	d := probeDNS{zone: "pilot.test", endpoint: "https://[2001:db8::1]:53443"}
	if !d.inZone("pilot.test") || !d.inZone("WEB.PILOT.TEST.") || d.inZone("notpilot.test") || d.inZone("db") || (probeDNS{}).inZone("test") {
		t.Fatal("incorrect zone boundary")
	}
	if got := d.address(t.Context()); got != "[2001:db8::1]:53" {
		t.Fatal(got)
	}
	d.endpoint = "https://other.invalid"
	if d.address(t.Context()) != "" {
		t.Fatal("unconfigured DNS endpoint")
	}
}

func TestProbeDNSServer(t *testing.T) {
	for server, want := range map[string]string{
		"192.0.2.1":          "192.0.2.1:53",
		"2001:db8::1":        "[2001:db8::1]:53",
		"[2001:db8::1]:5353": "[2001:db8::1]:5353",
		"192.0.2.1:0":        "",
		"https://panel.test": "",
	} {
		if got := (probeDNS{server: server}).address(t.Context()); got != want {
			t.Errorf("%s resolved to %q, want %q", server, got, want)
		}
	}
}
