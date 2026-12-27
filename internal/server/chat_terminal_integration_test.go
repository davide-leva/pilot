package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"os/user"
	"pilot/internal/agents"
	"pilot/internal/testdb"
)

func TestChatTerminalIntegration(t *testing.T) {
	db := testdb.Open(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// Seed the session directly so password hashing does not consume the
	// transport deadline under the race detector. Login is tested in TestSessions.
	token := "console-session"
	digest := sha256.Sum256([]byte(token))
	_, err := db.ExecContext(ctx, `WITH admin AS (INSERT INTO users(username,password_hash) VALUES('admin','test') RETURNING id)
 INSERT INTO sessions(token_hash,user_id,expires_at) SELECT $1,id,now()+interval '1 hour' FROM admin`, digest[:])
	check(err)
	hub, rpc, err := agents.New(db, t.TempDir()+"/ca.json")
	check(err)
	defer rpc.Stop()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	check(err)
	go rpc.Serve(l)
	invite, err := hub.Invite(ctx)
	check(err)
	pair, err := agents.Enroll(ctx, l.Addr().String(), invite.Code, "test")
	check(err)
	conn, err := agents.Dial(l.Addr().String(), pair)
	check(err)
	defer conn.Close()

	t.Setenv("PILOT_AI_MODE", "copilot")
	t.Setenv("PILOT_AI_ENABLED", "1")
	t.Setenv("PILOT_AI_PROVIDER", "guided")
	account, err := user.Current()
	check(err)
	root := t.TempDir()
	go agents.Stream(ctx, conn, false, false, account.Username, root, agents.NewUpdater(false))
	for {
		var ready bool
		check(db.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM agents WHERE 'console.shell.pty.v1'=ANY(capabilities))").Scan(&ready))
		if ready {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	h := Router(db, fstest.MapFS{}, hub, nil, nil)
	srv := httptest.NewServer(h)
	defer srv.Close()
	post := func(path, body, view string, want int) map[string]any {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/assistant/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("X-Pilot-Chat", view)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d %s", path, w.Code, want, w.Body.String())
		}
		var data map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	view := strings.Repeat("a", 32)

	grant := post("conversations/new/console", `{"full":true}`, view, 200)
	id := grant["conversation_id"].(string)
	path := "conversations/" + id + "/console"
	send := func(command string) string {
		data, _ := json.Marshal(object{"message": "/console 1 " + command, "mode": "full", "conversation_id": id})
		return post("messages", string(data), view, 200)["answer"].(string)
	}
	if !strings.Contains(send("cd /tmp && test -t 0"), "exit code 0") {
		t.Fatal("not interactive")
	}
	if !strings.Contains(send("pwd"), "/tmp") {
		t.Fatal("directory lost")
	}
	status := post(path, `{"renew":"`+grant["id"].(string)+`"}`, view, 200)
	terminal := status["terminals"].([]any)[0].(map[string]any)["id"].(string)
	connect := func(key string) *websocket.Conn {
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/console/1", &websocket.DialOptions{HTTPHeader: http.Header{"Origin": []string{srv.URL}}})
		check(err)
		t.Cleanup(func() { ws.CloseNow() })
		data, _ := json.Marshal(consoleHello{Token: token, Cols: 90, Rows: 25, Grant: grant["id"].(string), Conversation: id, View: key, Terminal: terminal})
		check(ws.Write(ctx, websocket.MessageText, data))
		return ws
	}
	other := connect(strings.Repeat("b", 32))
	_, denied, err := other.Read(ctx)
	check(err)
	if !strings.Contains(string(denied), "error") {
		t.Fatal("another view attached")
	}
	ws := connect(view)
	readUntil := func(text string) {
		var seen strings.Builder
		for !strings.Contains(seen.String(), text) {
			_, msg, err := ws.Read(ctx)
			check(err)
			seen.Write(msg)
		}
	}
	readUntil("pwd")
	check(ws.Write(ctx, websocket.MessageBinary, []byte("export PILOT_SHARED_TEST=operator; printf 'ready-%s\\n' ok\r")))
	readUntil("ready-ok")
	readUntil("/tmp")
	if !strings.Contains(send("echo $PILOT_SHARED_TEST"), "operator") {
		t.Fatal("not the same shell")
	}
	post(path, `{"revoke":"`+grant["id"].(string)+`"}`, view, 200)
	for {
		if _, _, err := ws.Read(ctx); err != nil {
			break
		}
	}
	if ctx.Err() != nil {
		t.Fatal("terminal not revoked")
	}
}
