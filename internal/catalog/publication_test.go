package catalog

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPublication(t *testing.T) {
	p := Publication{Endpoint: "http://10.0.0.2:81", Domain: "app.example.com", Upstream: "https://10.1.0.5", TLS: true, Websocket: true}
	t.Setenv("PILOT_PROVIDER_WRITES", "0")
	t.Setenv("PILOT_SERVICE_PUBLISH_ORIGIN", p.Endpoint)
	if !PublicationEnabled(p.Endpoint) || PublicationEnabled("http://10.0.0.3:81") || Writable(p.Endpoint) || Writable(Cloudflare) {
		t.Fatal("unexpected permissions")
	}
	proxy := Snapshot{"certs": {{Domain: "*.example.com", Key: "42/*.example.com", Expires: time.Now().Add(time.Hour).Format(time.RFC3339)}}}
	if err := p.Inspect(nil, proxy); err != nil || p.Certificate != 42 || p.Target != "10.0.0.2" || p.Upstream != "https://10.1.0.5:443" {
		t.Fatal(p, err)
	}
	other := p
	other.Domain = "test.app.example.com"
	if other.Inspect(nil, proxy) == nil {
		t.Fatal("wildcard covers too many levels")
	}
	dns := Snapshot{"records": {{Key: "record", Name: p.Domain, Value: "10.0.0.3", RecordType: "A"}}}
	if p.Inspect(dns, proxy) == nil {
		t.Fatal("conflicting record")
	}
	dns["records"][0].Value = p.Target
	enabled := true
	proxy["routes"] = []Resource{{Key: "1/" + p.Domain, Domain: p.Domain, Upstream: p.Upstream, TLS: true, Websocket: true, Enabled: &enabled}}
	if err := p.Inspect(dns, proxy); err != nil || p.RecordKey != "record" || p.RouteKey == "" {
		t.Fatal("cannot resume", err)
	}
	a := Adapter{Endpoint: Cloudflare}
	if _, r, err := a.Ensure(context.Background(), p, "", dns); err != nil || r.Key != "record" {
		t.Fatal("existing record not reused")
	}
}

func TestPublicationDelayedDNS(t *testing.T) {
	p := Publication{Endpoint: "http://10.0.0.2:81", Domain: "app.example.com", Upstream: "http://10.1.0.5:80"}
	t.Setenv("PILOT_SERVICE_PUBLISH_ORIGIN", p.Endpoint)
	if err := p.Inspect(nil, nil); err != nil {
		t.Fatal(err)
	}
	writes, reads := 0, 0
	a := Adapter{Endpoint: Cloudflare, Token: "example", Client: &http.Client{Transport: lifecycleTransport(func(r *http.Request) (*http.Response, error) {
		data := `{"success":true,"result":{"id":"created"}}`
		if r.Method == "POST" {
			writes++
		} else {
			reads++
			data = `{"success":true,"result":[],"result_info":{"page":1,"total_count":0}}`
			if reads > 1 {
				data = `{"success":true,"result":[{"id":"created","type":"A","content":"10.0.0.2","name":"app.example.com"}],"result_info":{"page":1,"total_count":1}}`
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}}
	_, record, err := a.Ensure(context.Background(), p, strings.Repeat("a", 32), nil)
	if err != nil || record.Key != "created" || writes != 1 || reads != 2 {
		t.Fatal(record, err, writes, reads)
	}
}
