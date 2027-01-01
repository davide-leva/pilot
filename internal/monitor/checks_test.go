package monitor

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"pilot/internal/catalog"
)

func TestServiceHealthRequest(t *testing.T) {
	c := HealthConfig{Path: "/ready", Codes: "200-299, 302,401", Interval: 15, PublicInterval: 30, Timeout: 3, Failures: 3}
	if !c.Valid() || !c.accepts(401) || c.accepts(300) {
		t.Fatal(c)
	}
	for _, path := range []string{"//host", "/../admin", "/a?secret", "http://host", "/a#b"} {
		bad := c
		bad.Path = path
		if bad.Valid() {
			t.Fatal(path)
		}
	}
	for _, codes := range []string{"500-200", "200,", "2xx", "100", "600"} {
		bad := c
		bad.Codes = codes
		if bad.Valid() {
			t.Fatal(codes)
		}
	}
	for _, ip := range []string{"127.0.0.1", "::1", "169.254.169.254", "::ffff:127.0.0.1", "fd00:ec2::254"} {
		if addr, _ := (probeDNS{}).resolve(t.Context(), ip, ""); addr != "" {
			t.Fatal(addr)
		}
	}
	if addr, r := (probeDNS{}).resolve(t.Context(), "192.0.2.3", "192.0.2.4"); addr != "" || r.Code != "down" {
		t.Fatal(addr, r)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/ready" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected request")
			w.WriteHeader(500)
			return
		}
		http.Redirect(w, r, "/other", 302)
	}))
	defer server.Close()
	u, _ := url.Parse(server.URL)
	u.Host = "service.test:" + u.Port()
	if result := (target{Config: c}).get(t.Context(), "origin", u, "127.0.0.1"); result.Code != "up" || result.HTTP != 302 {
		t.Fatal(result)
	}
}

func TestHealthSchedule(t *testing.T) {
	now := time.Now()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	q := newScheduler(ctx)
	s := Service{ID: 1, OriginAllowed: true, target: target{Published: true, Config: HealthConfig{Path: "/", Codes: "200-399", Interval: 15, PublicInterval: 30, Timeout: 3, Failures: 3}}}
	entry := &schedule{target: s.target, ctx: ctx, cancel: cancel, checks: map[string]Check{}, pending: map[string]chan Check{}, next: map[string]time.Time{}}
	q.services[1] = entry
	for k := range s.periods() {
		entry.next[k] = now.Add(time.Minute)
		entry.checks[k] = Check{Code: "up", At: now}
	}
	services := []Service{s}
	for i, code := range []string{"down", "down", "down", "up"} {
		done := make(chan Check, 1)
		done <- Check{Code: code, At: now}
		entry.pending["public"] = done
		for range 2 {
			q.update(now, services)
			h := services[0].summary(now)
			if h.Code != []string{"degraded", "degraded", "down", "up"}[i] || h.Checks["public"].Failures != []int{1, 2, 3, 0}[i] {
				t.Fatal(i, h)
			}
		}
	}
	services[0].docker(true, true, "running", "unhealthy")
	if services[0].summary(now).Code != "degraded" {
		t.Fatal("unhealthy Docker")
	}
	services[0].Maintenance = true
	q.update(now, services)
	if ctx.Err() == nil || len(q.services) != 0 || services[0].summary(now).Code != "maintenance" {
		t.Fatal("maintenance did not suspend checks")
	}
}

func TestHealthRoute(t *testing.T) {
	s := Service{target: target{Domain: "domain.test", Upstream: "http://10.1.1.1", TLS: true, Config: HealthConfig{Path: "/", Codes: "200-399", Interval: 15, PublicInterval: 30, Timeout: 3, Failures: 3}}}
	enabled := true
	r := catalog.Resource{Domain: s.Domain, Upstream: s.Upstream + ":80", Enabled: &enabled, TLS: true}
	s.configure("10.0.0.1", false, true, r)
	if s.Published || s.OriginAllowed {
		t.Fatal("unbound")
	}
	s.configure("10.0.0.1", true, true, r)
	if !s.OriginAllowed || s.Route.Code != "up" || s.periods()["tls"] != 300 {
		t.Fatal(s)
	}
	r.Upstream = "http://10.1.1.2"
	s.configure("10.0.0.1", true, true, r)
	if s.OriginAllowed || s.Route.Code != "error" {
		t.Fatal(s)
	}
	now := time.Now()
	if certificateCheck(&x509.Certificate{NotAfter: now.Add(24 * time.Hour)}, now).Code != "degraded" {
		t.Fatal("expiry warning")
	}
}

func TestTLSFailureDetails(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	cert := server.Certificate()
	mismatch := cert.VerifyHostname("different.invalid")
	result := failed(&tls.CertificateVerificationError{UnverifiedCertificates: []*x509.Certificate{cert}, Err: mismatch})
	if result.Code != "error" || !strings.Contains(result.Detail, "nome o IP") || !strings.Contains(result.Detail, "emittente") {
		t.Fatal(result)
	}
	result = failed(&tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{Cert: cert}})
	if strings.Contains(result.Detail, "nome o IP") || !strings.Contains(result.Detail, "emittente") {
		t.Fatal(result)
	}
}

func TestOriginTLSException(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.URL.Path != "/ready" {
			t.Error("wrong protocol or path")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	u, _ := url.Parse(server.URL)
	u.Host = "internal.invalid:" + u.Port()
	probe := target{Config: HealthConfig{Path: "/ready", Codes: "204"}}
	for _, tc := range []struct {
		kind string
		skip bool
		want int
	}{
		{"origin", false, 0}, {"origin", true, 204}, {"public", true, 0}, {"origin", false, 0},
	} {
		probe.Config.SkipOriginTLSVerify = tc.skip
		result := probe.get(t.Context(), tc.kind, u, "127.0.0.1")
		if result.HTTP != tc.want || (tc.want == 0 && (result.Code != "error" || !strings.Contains(result.Detail, "TLS"))) || (tc.want == 204 && result.Code != "up") {
			t.Fatal(tc, result)
		}
	}
	probe.Config.SkipOriginTLSVerify = true
	probe.Config.Codes = "200"
	if got := probe.get(t.Context(), "origin", u, "127.0.0.1"); got.Code != "error" || got.HTTP != 204 {
		t.Fatal(got)
	}
}
