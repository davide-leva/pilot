package catalog

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func TestTechnitiumRecords(t *testing.T) {
	records := []map[string]any{}
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer test" || r.PostFormValue("token") != "test" || r.URL.RawQuery != "" || r.FormValue("zone") != "pilot.test" {
			t.Error("wrong credentials or zone")
			w.WriteHeader(403)
			return
		}
		f := r.FormValue
		field := "ipAddress"
		if f("type") == "CNAME" {
			field = "cname"
		}
		value := f(field)
		switch r.URL.Path {
		case "/api/zones/records/get":
			if f("domain") != "pilot.test" || f("listZone") != "true" {
				t.Error("incomplete zone request")
			}
			json.NewEncoder(w).Encode(map[string]any{"status": "ok", "response": map[string]any{"zone": map[string]string{"name": "pilot.test", "type": "Primary"}, "records": records}})
			return
		case "/api/zones/records/add":
			if f("overwrite") != "false" || len(records) != 0 || value == "" || f("comments") == "" {
				t.Error("unsafe creation")
			}
			ttl, _ := strconv.Atoi(f("ttl"))
			records = append(records, map[string]any{"name": f("domain"), "type": f("type"), "ttl": ttl, "comments": f("comments"), "rData": map[string]string{field: value}})
		case "/api/zones/records/update":
			data := records[0]["rData"].(map[string]string)
			if field == "ipAddress" {
				if data[field] != value {
					t.Error("old address mismatch")
				}
				value = f("newIpAddress")
			}
			data[field] = value
			records[0]["comments"] = f("comments")
		case "/api/zones/records/delete":
			if value != records[0]["rData"].(map[string]string)[field] {
				t.Error("wrong delete target")
			}
			records = records[:0]
		default:
			t.Error(r.URL.Path)
		}
		io.WriteString(w, `{"status":"ok"}`)
	}))
	defer panel.Close()
	t.Setenv("PILOT_TECHNITIUM_URL", panel.URL)
	t.Setenv("PILOT_PROVIDER_WRITES", "1")
	t.Setenv("PILOT_SERVICE_PUBLISH_ORIGIN", "https://panel.test")
	a := Adapter{Endpoint: panel.URL, Token: "test"}
	ctx := context.Background()
	zone := "pilot.test"
	for k, values := range map[string][]string{"A": {"10.0.0.1", "10.0.0.2"}, "AAAA": {"2001:db8::1", "2001:db8::2"}, "CNAME": {"name.pilot.test", "other.pilot.test"}} {
		w := Resource{Name: "live-" + strings.ToLower(k) + "." + zone, RecordType: k, TTL: 300, Value: values[0]}
		proxied := w
		proxied.Proxied = true
		if _, err := a.Prepare(ctx, zone, Mutation{"create", "records", proxied}); err != ErrUnsupported {
			t.Fatal("proxy accepted")
		}
		p, err := a.Prepare(ctx, zone, Mutation{"create", "records", w})
		if err != nil {
			t.Fatal(k, "prepare", err)
		}
		_, r, err := a.Execute(ctx, zone, p)
		if err != nil {
			t.Fatal(k, "create", err)
		}
		r.Value = values[1]
		c, err := a.Plan(ctx, zone, Binding{Kind: "records", Desired: r})
		if err != nil {
			t.Fatal(k, "plan", err)
		}
		if err = a.Apply(ctx, c); err != nil {
			t.Fatal(k, "update", err)
		}
		if !a.Restore(ctx, c) {
			t.Fatal(k, "restore")
		}
		p, err = a.Prepare(ctx, zone, Mutation{"delete", "records", r})
		if err != nil {
			t.Fatal(k, "delete prepare", err)
		}
		if _, _, err = a.Execute(ctx, zone, p); err != nil {
			t.Fatal(k, "delete", err)
		}
	}
	pub := Publication{Domain: "pub.pilot.test", Endpoint: "https://panel.test", Target: "10.0.0.1", Type: "A"}
	_, r, err := a.Ensure(ctx, pub, zone, nil)
	if err != nil {
		t.Fatal("ensure", err)
	}
	m, err := a.PrepareServiceRemoval(ctx, pub.Endpoint, pub.Domain, zone, "records", r)
	if err != nil {
		t.Fatal("removal", err)
	}
	if _, err = m.Remove(ctx); err != nil {
		t.Fatal("remove", err)
	}
}

func TestTechnitiumRejectsIncompleteInventory(t *testing.T) {
	for body, want := range map[string]string{
		`{"status":"error","errorMessage":"sensitive"}`:                                                                                                "richiesta API",
		`{"status":"error","errorMessage":"Access was denied."}`:                                                                                       "View",
		`{"status":"ok","response":{"zone":{"name":"other.test","type":"Primary"},"records":[]}}`:                                                      "zona diversa",
		`{"status":"ok","response":{"zone":{"name":"pilot.test","type":"Primary"}}}`:                                                                   "inventario incompleto",
		`{"status":"ok","response":{"zone":{"name":"pilot.test","type":"Secondary"},"records":[]}}`:                                                    "Primary",
		`{"status":"ok","response":{"zone":{"name":"pilot.test","type":"Primary","disabled":true},"records":[]}}`:                                      "disabilitata",
		`{"status":"ok","response":{"zone":{"name":"pilot.test","type":"Primary"},"records":[{"name":"pilot.test","type":"A","ttl":300,"rData":{}}]}}`: "record incompleto",
	} {
		a := Adapter{Endpoint: "https://dns.test", Token: "sample", Client: &http.Client{Transport: lifecycleTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})}}
		if s, err := a.Technitium(t.Context(), "pilot.test"); s != nil || err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "sensitive") {
			t.Fatal(s, err)
		}
	}
}
