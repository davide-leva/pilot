package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"pilot/internal/testdb"
)

func TestObserver(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO users(username,password_hash) VALUES('admin','unused');
 INSERT INTO hosts(hostname) VALUES('visible'),('hidden');
 INSERT INTO agents(id,host_id,certificate_hash,last_seen) VALUES('one',1,'a',now()),('two',2,'b',now());
 INSERT INTO host_samples(host_id,collected_at,address,metrics) VALUES(1,now()-interval '10 minutes','10.0.0.1','{"private":"CANARY"}')`)
	if err != nil {
		t.Fatal(err)
	}
	o := observer{api: api{db: db}}
	p := principal{user: 1, client: "test", allow: grants{"hosts:read": {"1"}}}
	all := json.RawMessage(`{"resource":""}`)
	r, err := o.read(ctx, p, "host_status", all)
	raw, _ := json.Marshal(r)
	if err != nil || len(r.Items) != 1 || r.Items[0]["stale"] != true || strings.Contains(string(raw), "CANARY") {
		t.Fatal(string(raw), err)
	}
	if _, err = o.read(ctx, p, "host_status", json.RawMessage(`{"resource":"2"}`)); err != deniedRead {
		t.Fatal(err)
	}
	if _, err = o.read(ctx, p, "docker_status", all); err != deniedRead {
		t.Fatal(err)
	}
	if _, err = o.read(ctx, p, "host_status", json.RawMessage(`{"resource":"1","command":"x"}`)); err != badRead {
		t.Fatal(err)
	}
	p.allow = adminGrants()
	for _, tool := range p.tools() {
		if tool.name == "logs_search" {
			continue
		}
		if _, err = o.read(ctx, p, tool.name, all); err != nil {
			t.Error(tool.name, err)
		}
	}
}

func TestObserverServicePermissions(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	if _, err := db.Exec(`INSERT INTO users(username,password_hash) VALUES('admin','unused');
 INSERT INTO services(name,domain,upstream,tls,websocket) VALUES('Studio','studio.example','http://target:9000',true,false);
 INSERT INTO secrets(id,ref,ciphertext,version) VALUES('key','secret://lab/npm','PRIVATE',1);
 INSERT INTO providers(kind,endpoint,zone,secret_id,revision,healthy,checked_at,snapshot)
 VALUES('npm','http://npm:81','','key','v',true,now(),'{"routes":[{"domain":"studio.example","enabled":false,"upstream":"PRIVATE"}]}')`); err != nil {
		t.Fatal(err)
	}
	o := observer{api: api{db: db}}
	p := principal{lang: "it", user: 1, client: "test", allow: grants{"services:read": {"1"}}}
	r, err := o.respond(ctx, p, "Studio non risponde", nil)
	if err != nil || !strings.Contains(r.Answer, "manca il permesso per proxy") || strings.Contains(r.Answer, "disattivato") {
		t.Fatal(err, r)
	}
	p.allow["proxy:read"] = []string{"studio.example"}
	r, err = o.respond(ctx, p, "Studio non risponde", nil)
	if err != nil || !strings.Contains(r.Answer, "proxy disattivato") || strings.Contains(r.Answer, "PRIVATE") {
		t.Fatal(err, r)
	}
}
