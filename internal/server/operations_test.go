package server

import (
	"context"
	"testing"
	"testing/fstest"

	"pilot/internal/operations"
	"pilot/internal/testdb"
)

func TestOperationAccess(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	if err := Bootstrap(ctx, db, "test-password-4"); err != nil {
		t.Fatal(err)
	}
	e, err := operations.New(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	h := Router(db, fstest.MapFS{}, nil, e, nil)
	call(t, h, "GET", "operations", "", "", 401)
	call(t, h, "POST", "operations", "{}", "", 401)
	token := call(t, h, "POST", "login", `{"username":"admin","password":"test-password-4"}`, "", 200)["token"].(string)
	call(t, h, "POST", "operations", `{"host_id":1,"action":"docker.restart"}`, token, 403)
	call(t, h, "POST", "operations", `{"host_id":1,"action":"host.inventory.check","owner_id":1}`, token, 400)
	call(t, h, "POST", "operations", `{"host_id":1,"action":"host.inventory.check"}`, token, 409)
	call(t, h, "POST", "operations/unknown/confirm", `{}`, token, 400)
	call(t, h, "POST", "operations/unknown/cancel", `{"version":"unknown"}`, token, 404)
	call(t, h, "POST", "logout", "", token, 204)
	call(t, h, "POST", "operations/unknown/confirm", `{"version":"unknown"}`, token, 401)
}
