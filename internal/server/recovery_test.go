package server

import (
	"context"
	"encoding/json"
	"path/filepath"
	"pilot/internal/operations"
	"pilot/internal/secrets"
	"pilot/internal/testdb"
	"strings"
	"testing"
	"testing/fstest"
)

func TestRecoveryAPI(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	if err := Bootstrap(ctx, db, "test-password-3"); err != nil {
		t.Fatal(err)
	}
	e, err := operations.New(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	vault, err := secrets.Open(ctx, db, filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	h := Router(db, fstest.MapFS{}, nil, e, vault)
	token := call(t, h, "POST", "login", `{"username":"admin","password":"test-password-3"}`, "", 200)["token"].(string)
	const path = "operations/recovery"
	call(t, h, "GET", path, "", "", 401)
	id := strings.Repeat("a", 64)
	_, err = db.Exec(`INSERT INTO hosts(hostname) VALUES('host');
 INSERT INTO agents(id,host_id,certificate_hash,version,last_seen,capabilities) VALUES('agent',1,'hash','1',now(),'{inventory.v1,docker.control.v1}');
 INSERT INTO docker_environments(host_id,local_id,available,collected_at,containers) VALUES(1,'local',true,now(),jsonb_build_array(jsonb_build_object('id',repeat('a',64),'state','running')));
 INSERT INTO services(name,domain,upstream,tls,websocket,docker_env_id,docker_container_id) VALUES('web','web.example','http://web',false,false,1,repeat('a',64))`)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PILOT_MONITOR_URLS", "http://web")
	t.Setenv("PILOT_AUTONOMOUS_TARGETS", "1/"+id)
	read := func() map[string]any { return call(t, h, "GET", path, "", token, 200) }
	targets := read()["targets"].([]any)
	if len(targets) != 1 {
		t.Fatal(targets)
	}
	x := targets[0].(map[string]any)
	delete(x, "name")
	x["action"] = "enable"
	x["channel"] = "Pannello"
	x["failures"] = 3
	x["cooldown"] = 15
	payload, _ := json.Marshal(x)
	t.Setenv("PILOT_AUTONOMOUS_TARGETS", "")
	call(t, h, "POST", path, string(payload), token, 409)
	t.Setenv("PILOT_AUTONOMOUS_TARGETS", "1/"+id)
	rule := call(t, h, "POST", path, string(payload), token, 200)["id"].(string)
	call(t, h, "POST", path, string(payload), token, 409)
	if len(read()["rules"].([]any)) != 1 {
		t.Fatal("missing rule")
	}
	call(t, h, "POST", path, `{"action":"pause","id":"`+rule+`"}`, token, 200)
	if len(read()["rules"].([]any)) != 0 {
		t.Fatal("pause")
	}
}
