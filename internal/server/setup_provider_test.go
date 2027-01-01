package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"pilot/internal/catalog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"pilot/internal/secrets"
	instance "pilot/internal/settings"
	"pilot/internal/testdb"
)

func TestSetupNPM(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	defer instance.Publish(nil)
	v, err := secrets.Open(ctx, db, t.TempDir()+"/key")
	if err != nil {
		t.Fatal(err)
	}
	if err = Bootstrap(ctx, db, "test-password-setup"); err != nil {
		t.Fatal(err)
	}
	var expired atomic.Bool
	var renewals, logins atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tokens" {
			if r.Method == "GET" {
				renewals.Add(1)
				if expired.Load() {
					w.WriteHeader(400)
					return
				}
				if r.Header.Get("Authorization") != "Bearer test-npm-bearer" {
					w.WriteHeader(500)
					return
				}
				w.Write([]byte(`{"token":"test.eyJleHAiOjF9.sig","expires":"2099-01-01T00:00:00Z"}`))
				return
			}
			logins.Add(1)
			var in struct{ Identity, Secret string }
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&in) != nil || in.Identity != "user@example.com" || in.Secret != "test-npm-password" {
				w.WriteHeader(401)
				return
			}
			w.Write([]byte(`{"token":"test-npm-bearer"}`))
			return
		}
		if expired.Load() && r.Header.Get("Authorization") == "Bearer test.eyJleHAiOjF9.sig" {
			w.WriteHeader(400)
			return
		}
		if r.Method != "GET" || (r.Header.Get("Authorization") != "Bearer test-npm-bearer" && r.Header.Get("Authorization") != "Bearer test.eyJleHAiOjF9.sig") {
			w.WriteHeader(403)
			return
		}
		w.Write([]byte("[]"))
	}))
	defer srv.Close()
	handler := Router(db, fstest.MapFS{}, nil, nil, v)
	token := call(t, handler, "POST", "login", `{"username":"admin","password":"test-password-setup"}`, "", 200)["token"].(string)
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = zoneTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "192.168.1.10:81" || r.URL.Scheme != "http" {
			t.Error("wrong target")
		}
		clone := r.Clone(r.Context())
		clone.URL.Host = strings.TrimPrefix(srv.URL, "http://")
		return original.RoundTrip(clone)
	})
	in := providerInput{Revision: 1, Kind: "npm", URL: "http://192.168.1.10:81", Email: "user@example.com", Password: "test-npm-password"}
	for i := range 2 {
		body, _ := json.Marshal(in)
		out := call(t, handler, "POST", "setup/provider-check", string(body), token, 200)
		raw, _ := json.Marshal(out)
		if strings.Contains(string(raw), "test-npm-") {
			t.Fatal("credential leaked")
		}
		var revision string
		var id int64
		if err = db.QueryRow("SELECT revision,(SELECT id FROM users WHERE username='admin') FROM providers WHERE kind='npm' AND healthy").Scan(&revision, &id); err != nil {
			t.Fatal(err)
		}
		stored, err := v.ProviderToken(ctx, id, "npm", in.URL, revision, nil)
		if err != nil || string(stored) != "test-npm-bearer" {
			t.Fatal("expected bearer in provider secret", i, err)
		}
		in.ProviderRevision = revision
		in.Revision++
	}
	in.Password = "invalid"
	body, _ := json.Marshal(in)
	call(t, handler, "POST", "setup/provider-check", string(body), token, 422)
	var unchanged bool
	if err = db.QueryRow("SELECT revision=$1 AND healthy FROM providers WHERE kind='npm'", in.ProviderRevision).Scan(&unchanged); err != nil || !unchanged {
		t.Fatal("invalid credentials replaced provider")
	}
	var uid int64
	var sealed []byte
	if err = db.QueryRow("SELECT npm_login,(SELECT id FROM users WHERE username='admin') FROM providers WHERE kind='npm'").Scan(&sealed, &uid); err != nil || len(sealed) == 0 || strings.Contains(string(sealed), "test-npm-password") {
		t.Fatal("unprotected login", err)
	}
	if _, err = v.OpenNPMLogin("https://other.invalid", sealed); err == nil {
		t.Fatal("login reusable on another origin")
	}
	initial := logins.Load()
	for i, want := range []string{"test.eyJleHAiOjF9.sig", "test-npm-bearer"} {
		expired.Store(i == 1)
		if i == 1 {
			if state, e := readInventory(ctx, db, v, "npm", uid, false); e != nil || state.healthy {
				t.Fatal("expected expired session", e)
			}
		} else if _, err = db.Exec("UPDATE providers SET npm_renew_at=NULL WHERE kind='npm'"); err != nil {
			t.Fatal(err)
		}
		renewNPMSession(ctx, db, v)
		renewNPMSession(ctx, db, v)
		got, e := v.ProviderToken(ctx, uid, "npm", in.URL, in.ProviderRevision, nil)
		if e != nil || string(got) != want || renewals.Load() != int32(i+1) || logins.Load() != initial+int32(i) {
			t.Fatalf("renewal %d failed (%v), attempts %d logins %d", i, e, renewals.Load(), logins.Load())
		}
	}

}

func TestSetupCloudflareByName(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	defer instance.Publish(nil)
	v, err := secrets.Open(ctx, db, t.TempDir()+"/key")
	if err != nil {
		t.Fatal(err)
	}
	if err = Bootstrap(ctx, db, "test-password-setup"); err != nil {
		t.Fatal(err)
	}
	handler := Router(db, fstest.MapFS{}, nil, nil, v)
	token := call(t, handler, "POST", "login", `{"username":"admin","password":"test-password-setup"}`, "", 200)["token"].(string)
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	const id = "0123456789abcdef0123456789abcdef"
	denied := true
	http.DefaultTransport = zoneTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer sample" {
			t.Fatal("wrong request")
		}
		status := 200
		var data string
		switch r.URL.Scheme + "://" + r.URL.Host + r.URL.Path {
		case catalog.Cloudflare + "/zones":
			if r.URL.Query().Get("name") != "example.com" {
				t.Fatal("wrong zone")
			}
			data = `{"success":true,"result":[{"name":"example.com","id":"` + id + `"}]}`
		case catalog.Cloudflare + "/zones/" + id + "/dns_records":
			if denied {
				status = 403
			}
			data = `{"success":true,"result":[],"result_info":{"page":1,"total_count":0}}`
		default:
			t.Fatal("unexpected route")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(data))}, nil
	})
	call(t, handler, "POST", "setup/provider-check", `{"revision":1,"kind":"cloudflare","token":"sample"}`, token, 400)
	const request = `{"revision":1,"kind":"cloudflare","token":"Bearer sample","zone":"Example.COM."}`
	result := call(t, handler, "POST", "setup/provider-check", request, token, 422)
	if !strings.Contains(result["message"].(string), "DNS Read") {
		t.Fatal("missing DNS permission hint")
	}
	denied = false
	call(t, handler, "POST", "setup/provider-check", request, token, 200)
	var ok bool
	if err = db.QueryRow("SELECT healthy AND zone='example.com' AND zone_id=$1 FROM providers WHERE kind='cloudflare'", id).Scan(&ok); err != nil || !ok {
		t.Fatal("zone not saved", err)
	}
}

func TestSetupTechnitium(t *testing.T) {
	db := testdb.Open(t)
	ctx := t.Context()
	defer instance.Publish(nil)
	v, err := secrets.Open(ctx, db, t.TempDir()+"/key")
	if err != nil {
		t.Fatal(err)
	}
	if err = Bootstrap(ctx, db, "test-password-setup"); err != nil {
		t.Fatal(err)
	}
	h := Router(db, fstest.MapFS{}, nil, nil, v)
	token := call(t, h, "POST", "login", `{"username":"admin","password":"test-password-setup"}`, "", 200)["token"].(string)
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.PostFormValue("token") == "" || r.URL.RawQuery != "" {
			t.Error("expected token in POST body")
		}
		if r.FormValue("zone") == "missing.test" {
			io.WriteString(w, `{"status":"error","errorMessage":"No such zone was found: missing.test sample"}`)
			return
		}
		if r.PostFormValue("token") != "sample" || r.FormValue("zone") != "example.org" {
			io.WriteString(w, `{"status":"invalid-token"}`)
			return
		}
		io.WriteString(w, `{"status":"ok","response":{"zone":{"name":"example.org","type":"Forwarder"},"records":[{"name":"example.org","type":"FWD","ttl":0,"rData":{"forwarder":"192.0.2.1","proxyPassword":"sensitive-forwarder"}},{"name":"app.example.org","type":"A","ttl":300,"rData":{"ipAddress":"10.0.0.1"}}]}}`)
	}))
	defer panel.Close()
	body := `{"kind":"technitium","url":"` + panel.URL + `/","token":"sample","zone":"Example.ORG.","revision":1}`
	bad := call(t, h, "POST", "setup/provider-check", strings.Replace(body, "sample", "invalid", 1), token, 422)
	missing := call(t, h, "POST", "setup/provider-check", strings.Replace(body, "Example.ORG.", "missing.test", 1), token, 422)
	if !strings.Contains(bad["message"].(string), "token") || !strings.Contains(missing["message"].(string), "zona") || strings.Contains(missing["message"].(string), "sample") {
		t.Fatal("unexpected Technitium diagnostic")
	}
	call(t, h, "POST", "setup/provider-check", body, token, 200)
	instance.Publish(nil)
	if err = instance.Load(ctx, db); err != nil || catalog.TechnitiumURL() != panel.URL {
		t.Fatal("provider not persisted", err)
	}
	call(t, h, "POST", "providers/technitium/sync", "{}", token, 200)
	var rev string
	if err = db.QueryRow(`SELECT revision FROM providers WHERE kind='technitium' AND healthy AND snapshot->'records' @> '[{"value":"10.0.0.1"},{"record_type":"FWD","custom":true}]' AND snapshot::text NOT LIKE '%sensitive-forwarder%'`).Scan(&rev); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"providers", "resources/records", "reconcile", "providers/technitium"} {
		method := "GET"
		if path == "providers/technitium" {
			method = "DELETE"
		}
		req := httptest.NewRequest(method, "/api/"+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("If-Match", rev)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 200 || strings.Contains(w.Body.String(), "sample") || !strings.Contains(w.Body.String(), rev) && method == "GET" {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
	if catalog.TechnitiumURL() != "" {
		t.Fatal("DNS selection not reset")
	}
}
