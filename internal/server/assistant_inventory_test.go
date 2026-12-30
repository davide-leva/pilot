package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	pb "pilot/api/proto"
	"pilot/internal/inventory"
	"pilot/internal/testdb"
)

func TestChatInventory(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	o := observer{api: api{db: db}}
	p := principal{client: "chat", user: 1, allow: adminGrants()}
	_, err := db.Exec(`INSERT INTO users(username,password_hash) VALUES('admin','unused');
 INSERT INTO hosts(hostname) VALUES('host');
 INSERT INTO agents(id,host_id,certificate_hash,version,last_seen) VALUES('agent',1,'hash','1',now());
 INSERT INTO services(name,domain,upstream,tls,websocket) VALUES('site','site.test','https://backend',true,false);
 INSERT INTO secrets(id,ref,ciphertext) VALUES('test','secret://dc1/test','never-output');
 INSERT INTO providers(kind,endpoint,zone,secret_id,revision,healthy,checked_at,snapshot) VALUES('cloudflare','https://example.test','site.test','test','one',true,now(),'{"records":[{"record_type":"TXT","name":"site.test","value":"never-output"},{"record_type":"A","name":"site.test","value":"10.0.5.101"}]}')`)
	if err != nil {
		t.Fatal(err)
	}
	err = inventory.Save(ctx, db, 1, &pb.Snapshot{CollectedUnixMs: time.Now().UnixMilli(), ListenersAvailable: true, Listeners: []*pb.Listener{{Port: 8080, Protocol: "tcp"}}, DockerEnvironments: []*pb.DockerEnvironment{{LocalId: "local", Available: true, ContainersJson: []byte(`[{"id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","names":["app"],"state":"running","ports":[{"ip":"127.0.0.1","public_port":8080,"type":"tcp","published":true}],"labels":{"com.docker.compose.project":"api"},"inspection":{"Id":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","Mounts":null}}]`)}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range chatInventory {
		t.Run(tool.name, func(t *testing.T) {
			obs, err := o.read(ctx, p, tool.name, json.RawMessage(`{"resource":"","offset":0}`))
			if err != nil {
				_, sqlErr := db.Exec(tool.query)
				t.Fatal(err, sqlErr)
			}
			raw, _ := json.Marshal(obs)
			if strings.Contains(string(raw), "never-output") || tool.name == "dns_records" && !strings.Contains(string(raw), "10.0.5.101") {
				t.Fatal(string(raw))
			}
		})
	}
	ports, err := o.read(ctx, p, "port_lookup", json.RawMessage(`{"resource":"1","port":8080,"protocol":"tcp"}`))
	if err != nil || len(ports.Items) != 1 || ports.Items[0]["status"] != "in_use" || ports.Items[0]["proxy_warning"] == nil || len(ports.Items[0]["containers"].([]any)) != 1 {
		t.Fatal(err, ports)
	}
	if _, err := db.Exec("UPDATE host_samples SET address='10.0.2.105' WHERE host_id=1"); err != nil {
		t.Fatal(err)
	}
	if o.proxyBindingWarning(ctx, p, "http://10.0.2.105:8080") == "" || o.proxyBindingWarning(ctx, p, "http://10.0.2.105:8081") != "" {
		t.Fatal("proxy guard must match the specific host and port")
	}
	check, err := o.read(ctx, p, "service_check", json.RawMessage(`{"resource":"1","check":"public"}`))
	if err != nil || len(check.Items) != 1 {
		t.Fatal(err, check)
	}
	p.client = "mcp/test"
	if _, err = o.read(ctx, p, "dns_records", json.RawMessage(`{"resource":""}`)); err != deniedRead {
		t.Fatal(err)
	}
}

func TestChatToolDiscovery(t *testing.T) {
	t.Setenv("PILOT_AI_MODE", "copilot")
	p := principal{client: "chat", allow: adminGrants()}
	ctx := context.Background()
	list := func(q string) string {
		t.Helper()
		r, err := (observer{}).respond(ctx, p, q, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r.Answer
	}
	if list("/tools docker") != list("/strumenti docker") || !strings.Contains(list("/tools docker"), "docker_health") {
		t.Fatal("command alias")
	}
	if !strings.Contains(list("/diagnose"), "ID") || !strings.Contains(list("/stack"), "HOST_ID") {
		t.Fatal("command help")
	}
	if tools := list("/tools"); strings.Contains(tools, "_plan") || !strings.Contains(tools, "service_check") || !strings.Contains(tools, "pilot_validate") {
		t.Fatal(tools)
	}
	for _, tool := range planTools {
		p.allow[tool.scope] = []string{"*"}
	}
	if tools := list("/tools proxy"); !strings.Contains(tools, "proxy_create_plan") || strings.Contains(tools, "host_history") {
		t.Fatal(tools)
	}
	if len(p.tools()) != 68 {
		t.Fatalf("expected 50 reads and 18 actions, got %d", len(p.tools()))
	}
}
