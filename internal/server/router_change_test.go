package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"pilot/internal/secrets"
	"pilot/internal/testdb"
)

func TestRouterChange(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	v, err := secrets.Open(ctx, db, t.TempDir()+"/key")
	if err != nil {
		t.Fatal(err)
	}
	const origin = "http://10.0.0.1"
	sealed := v.SealRouter(origin, []byte("test-password"))
	if _, err = db.Exec(`UPDATE pilot_setup SET router='{"model":"tplink-archer-nx200","url":"http://10.0.0.1"}',router_login=$1,
 router_snapshot=jsonb_build_object('checked_at',now(),'data','{"nat":[{"id":"test","external":"80"}],"reservations":[]}'::jsonb)`, sealed); err != nil {
		t.Fatal(err)
	}
	var checked string
	if err = db.QueryRow("SELECT router_snapshot->>'checked_at' FROM pilot_setup").Scan(&checked); err != nil {
		t.Fatal(err)
	}
	calls := 0
	h := api{db: db}.changeRouter(v, func(_ context.Context, l routerLogin, collect bool, c *routerChange, previous json.RawMessage) (routerInfo, error) {
		calls++
		var old routerChange
		if json.Unmarshal(previous, &old) != nil || old.External != "80" || c.ID != "test" || !collect || l.Password != "test-password" {
			t.Fatal("unexpected input")
		}
		return routerInfo{Model: "Archer NX200", Inventory: json.RawMessage(`{"nat":[]}`)}, nil
	})
	change := routerChange{Kind: "nat", Action: "delete", ID: "test", Checked: checked}
	post := func(status int) {
		t.Helper()
		buf, _ := json.Marshal(change)
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("POST", "/api/network/router/change", strings.NewReader(string(buf))))
		if w.Code != status || strings.Contains(w.Body.String(), "test-password") {
			t.Fatalf("status %d want %d", w.Code, status)
		}
	}
	post(400)
	change.Confirm = true
	change.ID = "other"
	post(409)
	change.ID = "test"
	post(200)
	post(409)
	if calls != 1 {
		t.Fatal("unexpected replay")
	}
}
