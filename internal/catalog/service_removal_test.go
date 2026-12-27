package catalog

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestServiceRemovalAlreadyAbsentAndLostResponse(t *testing.T) {
	const panel = "http://npm.example:81"
	const zone = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const key = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	t.Setenv("PILOT_SERVICE_PUBLISH_ORIGIN", panel)
	t.Setenv("PILOT_PROVIDER_WRITES", "0")
	t.Setenv("PILOT_STATIC_WRITES", "0")
	exists := true
	deletes := 0
	ctx := context.Background()
	a := Adapter{Endpoint: Cloudflare, Token: "test", Client: &http.Client{Transport: lifecycleTransport(func(r *http.Request) (*http.Response, error) {
		status := 200
		var body string
		switch {
		case r.Method == "DELETE":
			if !exists || !strings.HasSuffix(r.URL.Path, "/dns_records/"+key) {
				t.Fatal("unrelated or duplicate delete")
			}
			exists = false
			deletes++
			return nil, io.ErrUnexpectedEOF
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/"+key):
			if !exists {
				status = 404
			}
			body = `{"success":true,"result":{"id":"` + key + `","name":"app.example.org","type":"A","content":"10.0.5.100","ttl":300,"proxied":false}}`
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/dns_records"):
			body = `{"success":true,"result":[{"id":"cccccccccccccccccccccccccccccccc","name":"app.example.org","type":"A","content":"10.0.5.100","ttl":300,"proxied":false}],"result_info":{"page":1,"total_count":1}}`
		default:
			t.Fatal("unexpected request")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	item := Resource{Key: key, Name: "app.example.org", RecordType: "A", Value: "10.0.5.100", TTL: 300}
	for i := 0; i < 2; i++ {
		step, err := a.PrepareServiceRemoval(ctx, panel, item.Name, zone, "records", item)
		if err != nil {
			t.Fatal(err)
		}
		snapshot, err := step.Remove(ctx)
		if err != nil || deletes != 1 || len(snapshot["records"]) != 1 || snapshot["records"][0].Key == key {
			t.Fatal(err, deletes, snapshot)
		}
	}
}
