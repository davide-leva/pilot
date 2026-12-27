package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRepositoryIndex(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/user/repos" || r.Header.Get("Authorization") != "token test" || r.Method != "GET" {
			t.Error("unexpected Gitea request")
		}
		switch r.URL.Query().Get("page") {
		case "1":
			w.Header().Set("Link", `<https://other.invalid/>; rel="next"`)
			fmt.Fprint(w, `[{"id":7,"full_name":"team/app","private":true,"default_branch":"dev"}]`)
		case "2":
			fmt.Fprint(w, `[{"id":7},{"id":9,"full_name":"team/api"}]`)
		default:
			t.Error("unexpected page")
		}
	}))
	defer srv.Close()
	idx := repositoryIndex{Origin: srv.URL}
	if err := idx.fetch(t.Context(), "test"); err != nil || len(idx.Items) != 2 || !idx.Items[0].Private || idx.Items[0].Branch != "dev" || idx.Partial {
		t.Fatalf("%+v %v", idx, err)
	}
}

func TestRepositoryIndexRedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			t.Error("redirect followed")
		}
		http.Redirect(w, r, "/redirect", 302)
	}))
	defer srv.Close()
	idx := repositoryIndex{Origin: srv.URL}
	if idx.fetch(t.Context(), "test") == nil {
		t.Fatal("expected failure")
	}
}
