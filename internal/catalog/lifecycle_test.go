package catalog

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type lifecycleTransport func(*http.Request) (*http.Response, error)

func (f lifecycleTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestDNSLifecycle(t *testing.T) {
	t.Setenv("PILOT_PROVIDER_WRITES", "0")
	zone := strings.Repeat("a", 32)
	row, previous := "", ""
	stale, lostRead := false, false
	writes := 0
	a := Adapter{Endpoint: Cloudflare, Token: "test", Client: &http.Client{Transport: lifecycleTransport(func(r *http.Request) (*http.Response, error) {
		body := "{}"
		if r.Method != "GET" {
			previous, stale = row, true
		}
		switch r.Method {
		case "POST":
			writes++
			row = `{"id":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","name":"app.example.org","type":"A","content":"192.0.2.1","ttl":1}`
		case "DELETE":
			writes++
			if r.Body != nil || !strings.HasSuffix(r.URL.Path, "/"+strings.Repeat("b", 32)) {
				t.Error("wrong delete")
			}
			row = ""
			lostRead = true
			return nil, io.ErrUnexpectedEOF
		case "GET":
			if lostRead {
				lostRead = false
				return nil, io.ErrUnexpectedEOF
			}
			visible := row
			if stale {
				visible, stale = previous, false
			}
			body = fmt.Sprintf(`{"success":true,"result":[%s],"result_info":{"page":1,"total_pages":1,"total_count":%d}}`, visible, map[bool]int{true: 1}[visible != ""])
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	ctx := context.Background()
	m := Mutation{Kind: "records", Action: "create", Item: Resource{Name: "app.example.org", RecordType: "A", Value: "192.0.2.1", TTL: 1}}
	p, e := a.Prepare(ctx, zone, m)
	if e != nil || writes != 0 {
		t.Fatal(e)
	}
	_, item, e := a.Execute(ctx, zone, p)
	if e != nil || item.Key == "" {
		t.Fatal(e)
	}
	if _, e = a.Prepare(ctx, zone, m); e == nil {
		t.Fatal("duplicate")
	}
	m.Action = "delete"
	m.Item = item
	p, e = a.Prepare(ctx, zone, m)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = a.Execute(ctx, zone, p); e != nil || writes != 2 || row != "" {
		t.Fatal(e)
	}
}

func TestResourceWriteDenied(t *testing.T) {
	a := Adapter{Endpoint: Cloudflare, Token: "test", Client: &http.Client{Transport: lifecycleTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "DELETE" {
			t.Fatal("explicit denial must not be retried")
		}
		return &http.Response{StatusCode: 403, Body: http.NoBody, Request: r}, nil
	})}}
	p := Prepared{Mutation: Mutation{Kind: "records", Action: "delete"}, method: "DELETE", path: "/test"}
	if _, _, err := a.Execute(t.Context(), "", p); err != ErrProviderDenied {
		t.Fatal(err)
	}
}
