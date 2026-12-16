package catalog

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDNSPages(t *testing.T) {
	zone := strings.Repeat("a", 32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test" || r.URL.Path != "/zones/"+zone+"/dns_records" {
			t.Error("wrong request")
		}
		page := r.URL.Query().Get("page")
		fmt.Fprintf(w, `{"success":true,"result":[{"id":"%s","name":"dns.example","type":"A","content":"192.0.2.1"}],"result_info":{"page":%s,"total_pages":2,"total_count":2}}`, page, page)
	}))
	defer srv.Close()
	a := Adapter{Endpoint: srv.URL, Token: "test"}
	s, err := a.Cloudflare(context.Background(), zone)
	if err != nil || len(s["records"]) != 2 {
		t.Fatal(s, err)
	}
}
func TestProviderRedirectBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			t.Error("forwarded token")
		}
		http.Redirect(w, r, "/redirect", 302)
	}))
	defer srv.Close()
	a := Adapter{Endpoint: srv.URL, Token: "test"}
	if _, err := a.NPM(context.Background()); err == nil {
		t.Fatal("redirect accepted")
	}
}
