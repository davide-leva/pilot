package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"pilot/internal/catalog"
	"strings"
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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tokens" {
			var in struct{ Identity, Secret string }
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&in) != nil || in.Identity != "user@example.com" || in.Secret != "test-npm-password" {
				w.WriteHeader(401)
				return
			}
			w.Write([]byte(`{"token":"test-npm-bearer"}`))
			return
		}
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test-npm-bearer" {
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
			t.Fatal("expected only bearer in vault", i, err)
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
