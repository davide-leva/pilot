package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"pilot/internal/catalog"
	"pilot/internal/secrets"
	"pilot/internal/testdb"
)

func TestProviderPlans(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(Bootstrap(ctx, db, "test-password-3"))
	vault, err := secrets.Open(ctx, db, filepath.Join(t.TempDir(), "key"))
	must(err)
	t.Setenv("PILOT_PROVIDER_WRITES", "0")
	h := Router(db, fstest.MapFS{}, nil, nil, vault)
	token := call(t, h, "POST", "login", `{"username":"admin","password":"test-password-3"}`, "", 200)["token"].(string)
	ref, err := vault.Apply(ctx, 1, "", "create", secrets.Change{Ref: "secret://dc1/test", Value: "TEST_ONLY"})
	must(err)
	zone, key := strings.Repeat("a", 32), strings.Repeat("b", 32)
	_, err = db.Exec(`INSERT INTO providers(kind,endpoint,zone,zone_id,revision,secret_id,healthy,checked_at) VALUES('cloudflare',$1,'pilot.test',$2,'one',$3,true,now())`, catalog.Cloudflare, zone, ref)
	must(err)
	_, err = db.Exec(`INSERT INTO resource_bindings(provider,kind,resource,desired) VALUES('cloudflare','records',$1,$2)`, key, fmt.Sprintf(`{"key":%q,"record_type":"A","name":"studio.pilot.test","value":"192.0.2.33","ttl":300}`, key))
	must(err)
	writes := 0
	value, comment := "192.0.2.10", "original"
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = zoneTransport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "Bearer TEST_ONLY" {
			t.Fatal("missing auth")
		}
		base := catalog.Cloudflare + "/zones/" + zone + "/dns_records"
		path := r.URL.Scheme + "://" + r.URL.Host + r.URL.Path
		var body string
		record := fmt.Sprintf(`{"id":%q,"type":"A","name":"studio.pilot.test","content":%q,"ttl":300,"comment":%q}`, key, value, comment)
		switch {
		case path == base && r.Method == "GET":
			body = `{"success":true,"result":[` + record + `],"result_info":{"page":1,"total_count":1,"total_pages":1}}`
		case path == base+"/"+key && r.Method == "GET":
			body = `{"success":true,"result":` + record + `}`
		case path == base+"/"+key && r.Method == "PATCH":
			data, err := io.ReadAll(r.Body)
			must(err)
			if string(data) != `{"content":"192.0.2.33"}` {
				t.Fatal("unexpected fields")
			}
			value = "192.0.2.33"
			writes++
			body = `{"success":true}`
		default:
			t.Fatal("unexpected provider request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	plan := func() map[string]any {
		var rev string
		must(db.QueryRow("SELECT revision FROM providers WHERE kind='cloudflare'").Scan(&rev))
		return call(t, h, "POST", "reconcile/plan", fmt.Sprintf(`{"kind":"records","key":%q,"revision":%q}`, key, rev), token, 200)
	}
	confirm := func(p map[string]any, status int) {
		call(t, h, "POST", "reconcile/confirm", fmt.Sprintf(`{"id":%q}`, p["id"]), token, status)
	}
	p := plan()
	comment = "edited elsewhere"
	confirm(p, 409)
	p = plan()
	_, err = db.Exec("UPDATE provider_plans SET expires_at=now() WHERE id=$1", p["id"])
	must(err)
	confirm(p, 409)
	if writes != 0 {
		t.Fatal("stale plan wrote to provider")
	}
	p = plan()
	confirm(p, 200)
	confirm(p, 409)
	if plan()["writes"] != float64(0) || writes != 1 {
		t.Fatal("non-convergent plan")
	}

	var service int64
	must(db.QueryRow(`INSERT INTO services(name,domain,upstream,tls,websocket) VALUES('Studio','studio.pilot.test','http://web:80',false,false) RETURNING id`).Scan(&service))
	_, err = db.Exec("UPDATE resource_bindings SET service_id=$1", service)
	must(err)
	value = "192.0.2.10"
	call(t, h, "POST", "providers/cloudflare/sync", "{}", token, 200)
	report := func(writable bool) string {
		req := httptest.NewRequest("GET", "/api/reconcile", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var reports []struct {
			Revision        string
			ServiceWritable bool `json:"service_writable"`
			Items           []catalog.Comparison
		}
		must(json.Unmarshal(w.Body.Bytes(), &reports))
		if len(reports) != 1 || reports[0].ServiceWritable != writable || len(reports[0].Items) != 1 || reports[0].Items[0].ServiceID != service || reports[0].Items[0].Status != "changed" {
			t.Fatal(reports)
		}
		return fmt.Sprintf(`{"kind":"records","key":%q,"revision":%q}`, key, reports[0].Revision)
	}
	path := fmt.Sprintf("services/%d/reconcile/", service)
	call(t, h, "POST", path+"plan", report(false), token, 403)
	t.Setenv("PILOT_PROVIDER_WRITES", "1")
	body := report(true)
	call(t, h, "POST", "reconcile/plan", body, token, 403)
	managed := call(t, h, "POST", path+"plan", body, token, 200)
	if managed["comparison"].(map[string]any)["service_id"] != float64(service) {
		t.Fatal(managed)
	}
	confirm(managed, 403)
	call(t, h, "POST", path+"confirm", fmt.Sprintf(`{"id":%q}`, managed["id"]), token, 200)
	if writes != 2 {
		t.Fatal(writes)
	}
}
