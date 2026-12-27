package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"pilot/internal/testdb"
	"strings"
	"testing"
)

func TestChatMentions(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	_, err := db.Exec(`INSERT INTO hosts(hostname) VALUES('web');
 INSERT INTO agents(id,host_id,certificate_hash,version,last_seen) VALUES('agent',1,'hash','1',now());
 INSERT INTO services(name,domain,upstream,tls,websocket) VALUES('web','web.test','https://backend',true,false);
 INSERT INTO secrets(id,ref,ciphertext) VALUES('test','secret://lab/test','never-output');
 INSERT INTO providers(kind,endpoint,zone,secret_id,revision,healthy,checked_at,snapshot) VALUES('cloudflare','https://example.test','site.test','test','one',true,now(),'{"records":[{"key":"a","record_type":"TXT","name":"web.test","value":"never-output"},{"key":"b","record_type":"A","name":"web.test","value":"10.0.5.101"}]}')`)
	if err != nil {
		t.Fatal(err)
	}
	o := observer{api: api{db: db}}
	p := principal{client: "chat", allow: adminGrants()}
	search := func(body string) []chatMention {
		w := httptest.NewRecorder()
		o.mentions(w, httptest.NewRequest("POST", "/api/assistant/mentions", strings.NewReader(body)), p)
		var rows []chatMention
		if w.Code != 200 || strings.Contains(w.Body.String(), "never-output") || json.Unmarshal(w.Body.Bytes(), &rows) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		return rows
	}
	rows := search(`{"query":"web"}`)
	if len(rows) != 4 {
		t.Fatal(rows)
	}
	service := search(`{"kind":"service","query":"web"}`)[0].Token
	host := search(`{"kind":"host","query":"web"}`)[0].Token
	for q, want := range map[string]string{"/diagnose " + service: "/diagnose 1", "/console " + host + " echo @host:other#3": "/console 1 echo @host:other#3", "/stack " + host + " restart app": "/stack 1 restart app"} {
		copy := p
		actual, issue := o.resolveMentions(ctx, &copy, q)
		if issue != "" || actual != want {
			t.Fatal(q, actual, issue)
		}
	}
	if _, issue := o.resolveMentions(ctx, &p, "verifica "+host+" e "+service); issue != "" || len(p.mentions) != 2 {
		t.Fatal(issue, p.mentions)
	}
	if _, issue := o.resolveMentions(ctx, &p, "/recover "+host); issue == "" {
		t.Fatal("wrong kind")
	}
	if _, err := db.Exec("UPDATE hosts SET hostname='new'"); err != nil {
		t.Fatal(err)
	}
	if _, issue := o.resolveMentions(ctx, &p, host); issue == "" {
		t.Fatal("stale mention")
	}
}
