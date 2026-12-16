package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"pilot"
)

func call(t *testing.T, h http.Handler, method, path, body, token string, want int) map[string]any {
	t.Helper()
	r := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s %s: %d, want %d", method, path, w.Code, want)
	}
	var result map[string]any
	if want != 204 {
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
	}
	return result
}

func TestInvalidRequests(t *testing.T) {
	h := Router(nil, fstest.MapFS{}, nil)
	call(t, h, "GET", "session", "", "", 401)
	call(t, h, "POST", "login", "{}", "", 400)
	call(t, h, "POST", "login", strings.Repeat("x", 5000), "", 400)
	call(t, h, "GET", "network/nodes", "", "", 401)
}

func TestSessions(t *testing.T) {
	url := os.Getenv("PILOT_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("Set PILOT_TEST_DATABASE_URL to an empty test database")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	if _, err = db.Exec("CREATE TEMP TABLE pilot_test_anchor(id int); SET search_path TO pg_temp"); err != nil {
		t.Fatal(err)
	}
	goose.SetBaseFS(pilot.Assets)
	if err = goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if err = goose.Up(db, "migrations"); err != nil {
		t.Fatal(err)
	}
	for _, password := range []string{"test-password-1", "test-password-2"} {
		if err = Bootstrap(ctx, db, password); err != nil {
			t.Fatal(err)
		}
	}
	h := Router(db, fstest.MapFS{}, nil)
	call(t, h, "GET", "health", "", "", 200)
	call(t, h, "POST", "login", `{"username":"admin","password":"test-password-2"}`, "", 401)
	login := func() string {
		return call(t, h, "POST", "login", `{"username":"admin","password":"test-password-1"}`, "", 200)["token"].(string)
	}
	token := login()
	call(t, h, "GET", "session", "", token, 200)
	call(t, h, "POST", "logout", "", token, 204)
	call(t, h, "GET", "session", "", token, 401)
	token = login()
	if _, err = db.Exec("UPDATE sessions SET expires_at=now()-interval '1 minute'"); err != nil {
		t.Fatal(err)
	}
	call(t, h, "GET", "session", "", token, 401)
}
