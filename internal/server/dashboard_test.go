package server

import (
	"net/http/httptest"
	"pilot/internal/testdb"
	"strings"
	"testing"
	"testing/fstest"
)

func TestDashboardCards(t *testing.T) {
	db := testdb.Open(t)
	h := Router(db, fstest.MapFS{}, nil, nil, nil)
	for _, name := range []string{"admin", "reader"} {
		if _, err := db.Exec("INSERT INTO users(username,password_hash) VALUES($1,'unused')", name); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO sessions(token_hash,user_id,expires_at) SELECT $1,id,now()+interval '1 hour' FROM users WHERE username=$2", codeHash(name), name); err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/dashboard/cards"
	check := func(user, method, body string, status int, want string) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+user)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || want != "" && strings.ReplaceAll(w.Body.String(), " ", "") != want {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	const cards = `["disk","hosts","hostStatus","router","uptime","healthSummary","latency","https","expiry","hostReachability","distribution","freeDisk","inventory","cpuHistory","ramHistory","diskHistory","downHistory"]`
	check("invalid", "GET", "", 401, "")
	check("reader", "PUT", cards, 200, cards)
	check("admin", "GET", "", 200, "[]")
	for _, bad := range []string{"null", `["hosts","hosts"]`, `["other"]`, `{}`} {
		check("reader", "PUT", bad, 400, "")
	}
	check("reader", "GET", "", 200, cards)
	const divided = `["hosts","separator-metrics-1","dns","hostStatus","separator-panels-1","activity","separator-panels-2","agents"]`
	check("admin", "PUT", divided, 200, divided)
	check("admin", "GET", "", 200, divided)
	for _, bad := range []string{`["separator-panels-0"]`, `["separator-other-1"]`, `["separator-panels-1","separator-panels-1"]`} {
		check("admin", "PUT", bad, 400, "")
	}
	check("admin", "PUT", "[]", 200, "[]")
	path = "/api/dashboard/layout"
	check("reader", "GET", "", 200, `{"cards":`+cards+`,"settings":{},"widths":{},"columns":{}}`)
	const pveLayout = `{"cards":["pveNodes","pveGuests","pveStorage"],"settings":{"pveNodes":["lab:pve1"]},"widths":{"pveGuests":3},"columns":{"pveNodes":4,"pveGuests":1,"pveStorage":2}}`
	check("reader", "PUT", pveLayout, 200, pveLayout)
	check("reader", "GET", "", 200, pveLayout)
	const layout = `{"cards":["uptime"],"settings":{"uptime":[2,5]},"widths":{"uptime":2,"hostStatus":2},"columns":{"activity":4}}`
	check("reader", "PUT", layout, 200, layout)
	check("admin", "GET", "", 200, `{"cards":[],"settings":{},"widths":{},"columns":{}}`)
	for _, bad := range []string{`{"invalid":[1]}`, `{"hosts":["1"]}`, `{"agents":["a","a"]}`, `{"agents":[""]}`, `{"providers":["bad"]}`, `{"activity":[1]}`, `{"uptime":[0]}`, `{"uptime":[1,1]}`, `{"uptime":null}`, `null`} {
		check("reader", "PUT", `{"cards":[],"settings":`+bad+`}`, 400, "")
	}
	for _, bad := range []string{`{"other":3}`, `{"hosts":0}`, `{"uptime":1}`, `{"hostStatus":1}`, `{"hostStatus":5}`} {
		check("reader", "PUT", `{"cards":[],"settings":{},"widths":`+bad+`}`, 400, "")
	}
	check("reader", "PUT", `{"cards":["uptime"],"settings":{"uptime":[2,5]}}`, 200, layout)
	for _, bad := range []string{`{"uptime":1}`, `{"cpu":1}`, `{"pveNodes":0}`, `{"pveGuests":5}`, `{"activity":0}`, `{"agents":5}`, `{"unknown":2}`} {
		check("reader", "PUT", `{"cards":[],"settings":{},"columns":`+bad+`}`, 400, "")
	}
	check("reader", "GET", "", 200, layout)
	const filtered = `{"cards":["hosts","agents","dns","cpuHistory"],"settings":{"dns":["abc"],"hosts":[4],"agents":["node-A"],"cpuHistory":[]},"widths":{},"columns":{}}`
	check("reader", "PUT", filtered, 200, filtered)
	check("reader", "GET", "", 200, filtered)
	check("admin", "GET", "", 200, `{"cards":[],"settings":{},"widths":{},"columns":{}}`)
	check("reader", "PUT", layout, 200, layout)
	for _, width := range []string{"1", "2", "3", "4"} {
		check("reader", "PUT", `{"cards":["uptime"],"settings":{},"widths":{"hosts":`+width+`,"activity":`+width+`}}`, 200, "")
	}
	path = "/api/dashboard/cards"
	check("reader", "GET", "", 200, `["uptime"]`)
	check("reader", "PUT", "[]", 200, "[]")
}
