package server

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"pilot/internal/operations"
	"pilot/internal/pve"
	"pilot/internal/secrets"
	"pilot/internal/testdb"
)

func TestPVEPower(t *testing.T) {
	db := testdb.Open(t)
	vault, err := secrets.Open(context.Background(), db, t.TempDir()+"/key")
	if err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"admin", "reader"} {
		if _, err := db.Exec(`WITH u AS (INSERT INTO users(username,password_hash) VALUES ($1,'unused') RETURNING id)
 INSERT INTO sessions(user_id,token_hash,expires_at) SELECT id,$2,now()+interval '1 hour' FROM u`, user, codeHash(user)); err != nil {
			t.Fatal(err)
		}
	}
	var posts atomic.Int32
	var mode atomic.Value
	mode.Store("normal")
	remote := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/api2/json")
		auth := "pilot@pve!read=read-secret"
		if r.Header.Get("Authorization") != "PVEAPIToken="+auth {
			t.Error("wrong credential")
			w.WriteHeader(403)
			return
		}
		switch r.Method + " " + path {
		case "GET /nodes/alpha/qemu/101/snapshot":
			fmt.Fprint(w, `{"data":[{"name":"current"},{"name":"before","snaptime":10}]}`)
		case "GET /nodes/alpha/qemu/101/rrddata":
			fmt.Fprint(w, `{"data":[{"time":45,"cpu":0.44,"mem":20,"maxmem":40}]}`)
		case "GET /nodes/alpha/storage":
			fmt.Fprint(w, `{"data":[{"storage":"local","active":1}]}`)
		case "GET /nodes/alpha/storage/local/content":
			fmt.Fprint(w, `{"data":[{"vmid":101,"ctime":123,"size":500}]}`)
		case "GET /cluster/sdn/vnets":
			fmt.Fprint(w, `{"data":[{"vnet":"internal","zone":"zone1"}]}`)
		case "GET /nodes/alpha/network":
			fmt.Fprint(w, `{"data":[{"iface":"vmbr1","type":"bridge","bridge_ports":"eno1"}]}`)
		case "GET /nodes/alpha/qemu/101/config", "GET /nodes/beta/qemu/101/config":
			fmt.Fprint(w, `{"data":{"cores":2,"memory":2048,"startup":"order=1,up=5","digest":"v1","net0":"virtio=00:00:00:00:00:01,bridge=vmbr1,tag=42","cipassword":"hidden-secret"}}`)
		case "GET /nodes/alpha/lxc/102/config":
			fmt.Fprint(w, `{"data":{"net0":"name=eth0,bridge=internal,ip=dhcp"}}`)
		case "PUT /nodes/alpha/qemu/101/config":
			if r.FormValue("memory") != "4096" || r.FormValue("digest") != "v1" || r.FormValue("startup") != "order=2,up=5" {
				t.Error("wrong config")
			}
			fmt.Fprint(w, `{"data":null}`)
		case "POST /nodes/alpha/vzdump":
			if r.FormValue("vmid") != "101" || r.FormValue("storage") != "local" || r.FormValue("mode") != "snapshot" {
				t.Error("wrong backup")
			}
			fmt.Fprint(w, `{"data":"UPID:alpha:123:task:"}`)
		case "POST /nodes/alpha/qemu/101/snapshot", "DELETE /nodes/alpha/qemu/101/snapshot/before", "POST /nodes/alpha/qemu/101/snapshot/before/rollback", "POST /nodes/alpha/lxc/102/status/reboot":
			fmt.Fprint(w, `{"data":"UPID:alpha:123:task:"}`)
		case "GET /cluster/resources":
			node, status := "alpha", "running"
			if mode.Load() == "moved" {
				node = "beta"
			}
			if mode.Load() == "off" {
				status = "stopped"
			}
			fmt.Fprintf(w, `{"data":[{"type":"node","node":"alpha","id":"node/alpha"},{"type":"qemu","id":"qemu/101","vmid":101,"node":"%s","name":"Studio","status":"%s"},{"type":"lxc","id":"lxc/102","node":"alpha","vmid":102,"name":"Studio","status":"running"},{"type":"qemu","id":"qemu/103","node":"alpha","vmid":103,"name":"Studio","status":"running","template":1}]}`, node, status)
		case "GET /access/permissions":
			if mode.Load() == "denied" {
				fmt.Fprint(w, `{"data":{}}`)
				return
			}
			fmt.Fprint(w, `{"data":{"/vms/101":{"VM.PowerMgmt":0,"VM.Snapshot":1,"VM.Snapshot.Rollback":1,"VM.Backup":1,"VM.Config.Memory":1,"VM.Config.Options":1},"/vms/102":{"VM.PowerMgmt":1}}}`)
		case "POST /nodes/alpha/qemu/101/status/start", "POST /nodes/alpha/qemu/101/status/shutdown", "POST /nodes/alpha/qemu/101/status/reboot":
			if r.ContentLength != 0 || r.URL.RawQuery != "" {
				t.Error("unexpected options")
			}
			posts.Add(1)
			fmt.Fprint(w, `{"data":"UPID:alpha:123:task:"}`)
		case "GET /nodes/alpha/tasks/UPID:alpha:123:task:/status":
			exit := "OK"
			if mode.Load() == "failure" {
				exit = "failed read-secret"
			}
			fmt.Fprintf(w, `{"data":{"status":"stopped","exitstatus":"%s"}}`, exit)
		default:
			t.Errorf("unexpected request %s", path)
			w.WriteHeader(400)
		}
	}))
	defer remote.Close()
	h := Router(db, fstest.MapFS{}, nil, &operations.Engine{}, vault)
	rev := ""
	send := func(user, method, path string, body any, code int) string {
		t.Helper()
		buf, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/api/"+path, strings.NewReader(string(buf)))
		req.Header.Set("Authorization", "Bearer "+user)
		req.Header.Set("If-Match", rev)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != code || strings.Contains(w.Body.String(), "-secret") {
			t.Fatalf("%s %s: %d want %d or sensitive response", method, path, w.Code, code)
		}
		return w.Body.String()
	}
	send("admin", "POST", "pve", pve.Config{Name: "Datacenter", Endpoint: remote.URL, TokenID: "pilot@pve!read", Token: "read-secret", CA: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: remote.Certificate().Raw}))}, 200)
	var in = powerConfirmation{VMID: 101, Name: "Studio", Node: "alpha", Action: "reboot", Confirm: true}
	source := func() string {
		var rows []struct {
			ID, Revision string
			Checked      time.Time `json:"checked_at"`
		}
		if json.Unmarshal([]byte(send("admin", "GET", "pve", nil, 200)), &rows) != nil || len(rows) != 1 {
			t.Fatal("inventory")
		}
		rev = rows[0].Revision
		in.Snapshot = rows[0].Checked
		return "pve/" + rows[0].ID
	}
	base := source()
	path := base + "/power"
	send("reader", "GET", base+"/guests/101", nil, 403)
	detail := send("admin", "GET", base+"/guests/101", nil, 200)
	for _, want := range []string{"before", "2048", "local", "0.44"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("missing %s: %s", want, detail)
		}
	}
	topo := send("admin", "GET", "network/topology", nil, 200)
	for _, want := range []string{"vmbr1", "VLAN 42", "eno1", "internal", "dhcp"} {
		if !strings.Contains(topo, want) {
			t.Fatalf("missing %s", want)
		}
	}
	enable := map[string]bool{"enabled": true}
	send("admin", "POST", path, in, 409)
	send("reader", "PUT", path, enable, 403)
	send("admin", "PUT", path, map[string]string{"token_id": "pilot@pve!read", "token": "read-secret"}, 400)
	mode.Store("denied")
	send("admin", "PUT", path, enable, 422)
	send("admin", "POST", path, in, 409)
	mode.Store("normal")
	send("admin", "PUT", path, enable, 204)
	send("admin", "POST", path, in, 409)
	source()
	send("reader", "POST", path, in, 403)
	var stored []byte
	if err := db.QueryRow("SELECT ciphertext FROM pve_sources p JOIN secrets s ON s.id=p.secret_id WHERE power_enabled").Scan(&stored); err != nil || len(stored) == 0 || strings.Contains(string(stored), "read-secret") {
		t.Fatal("shared credential not sealed")
	}
	if _, err := db.Exec("UPDATE pve_sources SET failure='offline'"); err != nil {
		t.Fatal(err)
	}
	send("admin", "POST", path, in, 409)
	send("admin", "POST", base+"/sync", nil, 204)
	source()
	bad := in
	bad.Confirm = false
	send("admin", "POST", path, bad, 400)
	bad = in
	bad.Action = "stop"
	send("admin", "POST", path, bad, 400)
	for _, id := range []int{102, 103} {
		bad = in
		bad.VMID = id
		send("admin", "POST", path, bad, 409)
	}
	for _, m := range []string{"denied", "moved"} {
		mode.Store(m)
		send("admin", "POST", path, in, 422)
		mode.Store("normal")
		send("admin", "POST", base+"/sync", nil, 204)
		source()
	}
	if posts.Load() != 0 {
		t.Fatal("unsafe dispatch")
	}
	send("admin", "POST", path, in, 204)
	send("admin", "POST", path, in, 409)
	source()
	in.Action = "shutdown"
	mode.Store("failure")
	send("admin", "POST", path, in, 422)
	mode.Store("off")
	send("admin", "POST", base+"/sync", nil, 204)
	source()
	in.Action = "start"
	send("admin", "POST", path, in, 204)
	if posts.Load() != 3 {
		t.Fatal("wrong number of commands")
	}
	for _, route := range []string{"activities", "operations/history"} {
		body := send("admin", "GET", route, nil, 200)
		for _, want := range []string{"Studio", "Restart", "Graceful shutdown", "Start", "Operation failed", "Operation completed"} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s missing %s", route, want)
			}
		}
	}
	for _, action := range []string{"backup", "configure", "snapshot", "rollback", "delete-snapshot", "reboot"} {
		source()
		cmd := in
		cmd.Type = "qemu"
		cmd.Action = action
		cmd.Storage = "local"
		cmd.SnapshotName = "before"
		cmd.SnapshotTime = 10
		cmd.Config = &pve.Settings{Cores: 2, Memory: 4096, Order: "2", Digest: "v1"}
		if action == "reboot" {
			cmd.Type = "lxc"
			cmd.VMID = 102
		}
		send("admin", "POST", path, cmd, 204)
	}
	mode.Store("normal")
	send("admin", "POST", base+"/sync", nil, 204)
	source()
	in.Action = "maintenance"
	in.HostID = 77
	send("admin", "POST", path, in, 422)
	if _, err := db.Exec(`INSERT INTO hosts(id,hostname) OVERRIDING SYSTEM VALUE VALUES (77,'pilot-test');
 INSERT INTO agents(id,host_id,certificate_hash,last_seen) VALUES ('ag',77,'xxx',now()+interval '10 seconds')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE pilot_setup SET network_topology=jsonb_set(network_topology,'{pve_bindings}',jsonb_build_object('77',$1::text))`, "pve-"+strings.TrimPrefix(base, "pve/")+"-guest-101"); err != nil {
		t.Fatal(err)
	}
	source()
	send("admin", "POST", path, in, 204)
	if posts.Load() != 4 {
		t.Fatal("maintenance did not reboot once")
	}
	send("admin", "DELETE", path, nil, 204)
	send("admin", "POST", base+"/sync", nil, 204)
	var unchanged bool
	if err := db.QueryRow("SELECT ciphertext=$1 AND NOT power_enabled AND failure='' FROM pve_sources p JOIN secrets s ON s.id=p.secret_id", stored).Scan(&unchanged); err != nil || !unchanged {
		t.Fatal("disabling power changed inventory access")
	}
	source()
	send("admin", "POST", path, in, 409)
}
