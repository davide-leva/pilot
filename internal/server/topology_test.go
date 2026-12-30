package server

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"

	"pilot/internal/testdb"
)

func TestNetworkTopology(t *testing.T) {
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
	if _, err := db.Exec(`INSERT INTO hosts(id,hostname) OVERRIDING SYSTEM VALUE VALUES(91,'edge'); INSERT INTO agents(id,host_id,certificate_hash) VALUES('test',91,'hash')`); err != nil {
		t.Fatal(err)
	}
	const path = "network/topology"
	const id = "device-1234567890abcdef1234567890abcdef"
	const body = `{"revision":0,"guest_ids":{"91":203},"host_kinds":{"91":"vm"},"devices":[{"id":"` + id + `","name":"Switch","kind":"switch","address":"10.0.5.2","cidr":"10.0.5.0/24"}],"links":[{"source":"91","target":"` + id + `","label":"LAN"}],"positions":{"91":{"x":200,"y":0}}}`
	call(t, h, "GET", path, "", "", 401)
	call(t, h, "PUT", path, body, "reader", 403)
	for _, bad := range []string{
		strings.Replace(body, "203", "0", 1),
		strings.Replace(body, "203", "1.5", 1),
		strings.Replace(body, "203", "-1", 1),
		strings.Replace(body, `"vm"`, `"pve"`, 1),
		strings.Replace(body, `"91":203`, `"`+id+`":235`, 1),
		strings.Replace(body, `"vm"`, `"bogus"`, 1),
		strings.Replace(body, `"91":"vm"`, `"`+id+`":"vm"`, 1),
		strings.Replace(body, `"91":"vm"`, `"pilot-router":"vm"`, 1),
		strings.Replace(body, "10.0.5.2", "10.0.7.2", 1), strings.Replace(body, "switch", "host", 1), strings.Replace(body, "91", "92", 1), strings.Replace(body, `"source":"91"`, `"source":"`+id+`"`, 1), strings.Replace(body, `"label":"LAN"}`, `"label":"LAN"},{"source":"`+id+`","target":"91"}`, 1)} {
		call(t, h, "PUT", path, bad, "admin", 400)
	}
	data := call(t, h, "PUT", path, body, "admin", 200)
	if data["editable"] != true || data["revision"] != float64(1) {
		t.Fatal(data)
	}
	call(t, h, "PUT", path, body, "admin", 409)
	data = call(t, h, "GET", path, "", "reader", 200)
	if data["guest_ids"].(map[string]any)["91"] != float64(203) || data["host_kinds"].(map[string]any)["91"] != "vm" || data["editable"] != nil || len(data["links"].([]any)) != 1 {
		t.Fatal(data)
	}
	if _, err := db.Exec("DELETE FROM agents WHERE host_id=91"); err != nil {
		t.Fatal(err)
	}
	data = call(t, h, "GET", path, "", "admin", 200)
	if data["guest_ids"] != nil || data["host_kinds"] != nil || len(data["links"].([]any)) != 0 || len(data["positions"].(map[string]any)) != 0 || len(data["devices"].([]any)) != 1 {
		t.Fatal(data)
	}
	raw, _ := json.Marshal(data)
	call(t, h, "PUT", path, string(raw), "admin", 200)
}

func TestPVETopology(t *testing.T) {
	db := testdb.Open(t)
	h := Router(db, fstest.MapFS{}, nil, nil, nil)
	for _, user := range []string{"admin", "reader"} {
		if _, err := db.Exec(`WITH u AS (INSERT INTO users(username,password_hash) VALUES ($1,'unused') RETURNING id)
  INSERT INTO sessions(user_id,token_hash,expires_at) SELECT id,$2,now()+interval '1 hour' FROM u`, user, codeHash(user)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO hosts(id,hostname) OVERRIDING SYSTEM VALUE VALUES (91,'studio'),(92,'other');
 INSERT INTO agents(id,host_id,certificate_hash) VALUES ('a',91,'hash-a'),('b',92,'hash-b');
 INSERT INTO secrets(id,ref,ciphertext) VALUES('private','secret://pilot/pve','private');
 INSERT INTO pve_sources(id,name,revision,endpoint,token_id,ca_pem,secret_id,resources) VALUES
 ('dc1','Datacenter','rev','https://pve.example','private','private','private',
 '[{"type":"node","node":"a"},{"type":"node","node":"b"},{"type":"qemu","name":"studio","node":"a","vmid":101},{"type":"lxc","node":"b","vmid":102},{"type":"qemu","node":"a","template":1,"vmid":103},{"type":"storage","node":"a"}]')`); err != nil {
		t.Fatal(err)
	}
	const path = "network/topology"
	const body = `{"revision":0,"pve_bindings":{"91":"pve-dc1-guest-101"},"devices":[],"positions":{"pve-dc1-guest-101":{"x":200,"y":0}},"links":[{"source":"pve-dc1-node-a","target":"92","label":"LAN"}]}`
	for _, bad := range []string{strings.Replace(body, "101", "999", 1), strings.Replace(body, `"91":`, `"92":"pve-dc1-guest-101","91":`, 1), strings.Replace(body, `"91":`, `"pve-dc1-node-b":`, 1)} {
		call(t, h, "PUT", path, bad, "admin", 400)
	}
	data := call(t, h, "PUT", path, body, "admin", 200)
	raw, _ := json.Marshal(data)
	if len(data["pve"].([]any)) != 4 || strings.Contains(string(raw), "private") {
		t.Fatal("unexpected inventory projection")
	}
	if _, err := db.Exec(`UPDATE pve_sources SET resources=jsonb_set(resources,'{2,node}','"b"'),failure='stale'`); err != nil {
		t.Fatal(err)
	}
	data = call(t, h, "GET", path, "", "admin", 200)
	guest := data["pve"].([]any)[2].(map[string]any)
	if guest["id"] != "pve-dc1-guest-101" || guest["parent"] != "pve-dc1-node-b" || guest["stale"] != true || len(data["links"].([]any)) != 1 || data["pve_bindings"].(map[string]any)["91"] != guest["id"] {
		t.Fatal(data)
	}
	data = call(t, h, "GET", path, "", "reader", 200)
	if data["pve"] != nil || data["pve_bindings"] != nil || len(data["links"].([]any)) != 0 || len(data["positions"].(map[string]any)) != 0 {
		t.Fatal("restricted inventory disclosed")
	}
}
