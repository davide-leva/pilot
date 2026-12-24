package catalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestZoneLookupUsesExactName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/zones" || r.URL.Query().Get("name") != "example.com" || r.Header.Get("Authorization") != "Bearer example" {
			t.Error("wrong zone request")
			w.WriteHeader(403)
			return
		}
		w.Write([]byte(`{"success":true,"result":[{"id":"0123456789abcdef0123456789abcdef","name":"example.com"}]}`))
	}))
	defer srv.Close()
	id, err := (Adapter{Endpoint: srv.URL, Token: "example"}).ResolveZone(context.Background(), "example.com")
	if err != nil || id != "0123456789abcdef0123456789abcdef" {
		t.Fatal(id, err)
	}
}
