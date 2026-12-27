package server

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"pilot/internal/testdb"
)

func TestNotifications(t *testing.T) {
	db := testdb.Open(t)
	h := Router(db, fstest.MapFS{}, nil, nil, nil)
	for _, user := range []string{"admin", "reader"} {
		if _, err := db.Exec(`WITH u AS (INSERT INTO users(username,password_hash) VALUES($1,'unused') RETURNING id)
 INSERT INTO sessions(token_hash,user_id,expires_at) SELECT $2,id,now()+interval '1 hour' FROM u`, user, codeHash(user)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO monitor_events(resource,message,severity,kind) VALUES('host','test','warning','alert')`); err != nil {
		t.Fatal(err)
	}
	check := func(user, method, body, want string) {
		t.Helper()
		r := httptest.NewRequest(method, "/api/notifications", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+user)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	check("admin", "GET", "", "\"unread\":true")
	check("admin", "PUT", `{"through":1}`, "\"unread\":false")
	check("reader", "GET", "", "\"unread\":true")
	check("admin", "GET", "", "\"unread\":false")
}
