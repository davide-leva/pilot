package server

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"pilot/internal/pve"
	"pilot/internal/secrets"
	"pilot/internal/testdb"
)

func TestPVEInventory(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	vault, err := secrets.Open(ctx, db, t.TempDir()+"/key")
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"admin", "reader"} {
		_, err = db.Exec(`WITH u AS (INSERT INTO users(username,password_hash) VALUES ($1,'unused') RETURNING id)
  INSERT INTO sessions(user_id,token_hash,expires_at) SELECT id,$2,now()+interval '1 hour' FROM u`, user, codeHash(user))
		if err != nil {
			t.Fatal(err)
		}
	}
	var mode atomic.Int32
	remote := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && (strings.HasSuffix(r.URL.Path, "/network") || strings.HasSuffix(r.URL.Path, "/config") || strings.HasSuffix(r.URL.Path, "/sdn/vnets")) {
			w.WriteHeader(403)
			return
		}
		if r.Method != "GET" || r.URL.RequestURI() != "/api2/json/cluster/resources" {
			t.Error("wrong request")
		}
		if r.Header.Get("Authorization") != "PVEAPIToken=pilot@pve!read=test-token" || mode.Load() == 1 {
			http.Error(w, "test-token", 403)
			return
		}
		if mode.Load() == 2 {
			http.Redirect(w, r, "/login", 302)
			return
		}
		if mode.Load() == 4 {
			w.Write([]byte(`{"data":[]}`))
			return
		}
		node := "pve1"
		if mode.Load() == 3 {
			node = "pve2"
		}
		w.Write([]byte(`{"data":[{"type":"node","node":"` + node + `","id":"node/` + node + `","status":"online","cpu":0,"maxcpu":8,"mem":100,"maxmem":200},
   {"type":"qemu","id":"qemu/101","vmid":101,"node":"` + node + `","name":"studio","extra":"test-token"},
   {"type":"lxc","id":"lxc/102","vmid":102,"node":"` + node + `"},
   {"type":"storage","id":"storage/local","storage":"local","disk":123,"maxdisk":456,"node":"` + node + `"},{"type":"pool"}]}`))
	}))
	defer remote.Close()
	h := Router(db, fstest.MapFS{}, nil, nil, vault)
	call := func(user, method, path, revision string, body any, status int) string {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, "/api/pve"+path, strings.NewReader(string(raw)))
		r.Header.Set("Authorization", "Bearer "+user)
		r.Header.Set("If-Match", revision)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || strings.Contains(w.Body.String(), "test-token") {
			t.Fatalf("%s %s: %d want %d", method, path, w.Code, status)
		}
		return w.Body.String()
	}
	call("reader", "GET", "", "", nil, 403)
	call("reader", "POST", "", "", nil, 403)
	config := pve.Config{Name: "Datacenter", Endpoint: remote.URL, TokenID: "pilot@pve!read", Token: "test-token"}
	call("admin", "POST", "", "", config, 422)
	config.CA = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: remote.Certificate().Raw}))
	call("admin", "POST", "", "", config, 200)
	call("admin", "POST", "", "", config, 409)
	type source struct {
		ID, Revision, Failure string
		Stale                 bool
		Checked               string `json:"checked_at"`
		Resources             []pve.Resource
	}
	get := func() source {
		var list []source
		if json.Unmarshal([]byte(call("admin", "GET", "", "", nil, 200)), &list) != nil || len(list) != 1 || len(list[0].Resources) != 4 {
			t.Fatal("inventory")
		}
		return list[0]
	}
	initial := get()
	node, store := initial.Resources[0], initial.Resources[3]
	if node.CPU == nil || *node.CPU != 0 || node.MaxCPU == nil || *node.MaxCPU != 8 || node.Mem == nil || *node.Mem != 100 || node.MaxMem == nil || *node.MaxMem != 200 || store.CPU != nil || store.Disk == nil || *store.Disk != 123 || store.MaxDisk == nil || *store.MaxDisk != 456 {
		t.Fatal("missing or incorrect capacity data")
	}
	var encrypted []byte
	if err := db.QueryRow("SELECT ciphertext FROM pve_sources p JOIN secrets s ON s.id=p.secret_id WHERE s.ref='secret://pilot/pve' AND p.id=$1", initial.ID).Scan(&encrypted); err != nil || strings.Contains(string(encrypted), config.Token) {
		t.Fatal("token not encrypted")
	}
	if _, err := vault.OpenPVE(pveBinding("another-origin", config), encrypted); err == nil {
		t.Fatal("token reusable across sources")
	}
	var secretID string
	if err := db.QueryRow("SELECT secret_id FROM pve_sources WHERE id=$1", initial.ID).Scan(&secretID); err != nil {
		t.Fatal(err)
	}
	var adminID int64
	if err := db.QueryRow("SELECT id FROM users WHERE username='admin'").Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	listing, err := vault.List(ctx, adminID, false)
	if err != nil || !strings.Contains(string(listing), "secret://pilot/pve") || !strings.Contains(string(listing), `"pve"`) || strings.Contains(string(listing), config.Token) {
		t.Fatal("PVE vault metadata")
	}
	if _, err := vault.Apply(ctx, adminID, secretID, "delete", secrets.Change{Revision: 1}); err != secrets.ErrBound {
		t.Fatal("deleted active token")
	}
	if _, err := vault.Apply(ctx, adminID, secretID, "rotate", secrets.Change{Revision: 1, Value: config.Token}); err != nil {
		t.Fatal(err)
	}
	if err := syncPVE(ctx, db, vault, initial.ID); err != nil {
		t.Fatal(err)
	}
	initial = get()
	path := "/" + initial.ID
	if initial.Stale || initial.Checked == "" || initial.Resources[1].VMID != 101 {
		t.Fatal("bad snapshot")
	}
	for _, m := range []int32{1, 2, 4} {
		mode.Store(m)
		call("admin", "POST", path+"/sync", "", nil, 204)
		s := get()
		if !s.Stale || s.Failure == "" || s.Checked != initial.Checked {
			t.Fatal("lost last good snapshot")
		}
	}
	mode.Store(3)
	if err = syncPVE(ctx, db, vault, initial.ID); err != nil {
		t.Fatal(err)
	}
	if s := get(); s.Stale || s.Resources[1].Node != "pve2" || s.Resources[1].VMID != 101 {
		t.Fatal("refresh")
	}
	call("admin", "PUT", path, initial.Revision, config, 200)
	call("admin", "DELETE", path, initial.Revision, nil, 409)
	call("admin", "DELETE", path, get().Revision, nil, 204)
	if strings.TrimSpace(call("admin", "GET", "", "", nil, 200)) != "[]" {
		t.Fatal("disconnect")
	}
	var remaining int
	if err := db.QueryRow("SELECT count(*) FROM secrets WHERE id=$1", secretID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatal("orphaned secret")
	}
}
