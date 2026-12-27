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
	p := Publication{Endpoint: "http://10.0.0.9:81", Target: "10.0.0.2", Domain: "app.example.com", Upstream: "https://10.1.0.5", TLS: true, Websocket: true}
	t.Setenv("PILOT_PROVIDER_WRITES", "0")
	t.Setenv("PILOT_SERVICE_PUBLISH_ORIGIN", p.Endpoint)
	if !PublicationEnabled(p.Endpoint) || PublicationEnabled("http://10.0.0.3:81") || Writable(p.Endpoint) || Writable(Cloudflare) != Lab {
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
	proxy["routes"] = []Resource{{Key: "1/" + p.Domain, Domain: p.Domain, Upstream: p.Upstream, TLS: true, CertificateID: 42, Websocket: true, Enabled: &enabled}}
	if err := p.Inspect(dns, proxy); err != nil || p.RecordKey != "record" || p.RouteKey == "" {
		t.Fatal("cannot resume", err)
	}
	proxy["routes"][0].CertificateID = 99
	if p.Inspect(dns, proxy) == nil {
		t.Fatal("unassigned wildcard reported as active")
	}
	proxy["routes"][0].CertificateID = 42
	proxy["certs"][0].Expires = "2001-01-01T00:00:00Z"
	if p.Inspect(dns, proxy) == nil {
		t.Fatal("expired certificate reported as active")
	}
	a := Adapter{Endpoint: Cloudflare}
	if _, r, err := a.Ensure(context.Background(), p, "", dns); err != nil || r.Key != "record" {
		t.Fatal("existing record not reused")
	}
}

func TestPublicationDelayedDNS(t *testing.T) {
	p := Publication{Endpoint: "http://10.0.0.9:81", Target: "10.0.0.2", Domain: "app.example.com", Upstream: "http://10.1.0.5:80"}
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
			data = `{"success":true,"result":[],"result_info":{"page":1,"total_count":1}}`
			if reads == 2 {
				data = `{"success":true,"result":[],"result_info":{"page":1,"total_count":0}}`
			}
			if reads > 2 {
				data = `{"success":true,"result":[{"id":"created","type":"A","ttl":300,"proxied":false,"content":"10.0.0.2","name":"app.example.com"}],"result_info":{"page":1,"total_count":1}}`
			}
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}}
	_, record, err := a.Ensure(context.Background(), p, strings.Repeat("a", 32), nil)
	if err != nil || record.Key != "created" || writes != 1 || reads != 3 {
		t.Fatal(record, err, writes, reads)
	}
}

func TestExplicitProxyIP(t *testing.T) {
	for _, invalid := range []string{"", "localhost", "proxy.example.org", "https://10.0.0.1", "127.0.0.1", "0.0.0.0", "10.0.0.1:81", "::1", "ff02::1", "fe80::1%eth0"} {
		if _, err := ProxyIP(invalid); err == nil {
			t.Errorf("accepted %q", invalid)
		}
	}
	p := Publication{Domain: "app.example.org", Endpoint: "https://admin.example.net", Upstream: "http://10.0.1.2:8080", Target: "2001:db8:0::5"}
	if err := p.Inspect(nil, nil); err != nil || p.Type != "AAAA" || p.Target != "2001:db8::5" {
		t.Fatal(p, err)
	}
}

func TestPublicationDirectDNSLookup(t *testing.T) {
	p := Publication{Endpoint: "http://10.0.0.9:81", Target: "2001:db8::5", Type: "AAAA", Domain: "app.example.org"}
	t.Setenv("PILOT_SERVICE_PUBLISH_ORIGIN", p.Endpoint)
	const zone = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const id = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	const path = "/client/v4/zones/" + zone + "/dns_records"
	writes, reads := 0, 0
	a := Adapter{Endpoint: Cloudflare, Token: "example", Client: &http.Client{Transport: lifecycleTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch {
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, path):
			writes++
			body = `{"success":true,"result":{"id":"` + id + `"}}`
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, path+"/"+id):
			reads++
			body = `{"success":true,"result":{"id":"` + id + `","name":"app.example.org","type":"AAAA","content":"2001:db8:0::5","ttl":300,"proxied":false}}`
		default:
			t.Fatal("unexpected request", r.Method, r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	initial := Snapshot{"records": {{Key: "old"}}}
	state, item, err := a.Ensure(context.Background(), p, zone, initial)
	if err != nil || item.Key != id || writes != 1 || reads != 1 || len(state["records"]) != 2 || state["records"][0].Key != "old" || len(initial["records"]) != 1 {
		t.Fatal(state, item, err, writes, reads)
	}
}
