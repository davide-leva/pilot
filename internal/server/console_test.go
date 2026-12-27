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
	pb "pilot/api/proto"
	"pilot/internal/agents"
	"pilot/internal/testdb"
)

func TestConsole(t *testing.T) {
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
	client := pb.NewAgentsClient(conn)
	heartbeat, err := client.Connect(ctx)
	check(err)
	beat := func(caps ...string) {
		check(heartbeat.Send(&pb.Heartbeat{Version: "test", Capabilities: caps}))
		_, err := heartbeat.Recv()
		check(err)
	}
	beat("inventory.v1")
	handler := Router(db, fstest.MapFS{}, hub, nil, nil)
	srv := httptest.NewServer(handler)
	defer srv.Close()
	path := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/console/1"
	dial := func(origin string) (*websocket.Conn, *http.Response, error) {
		return websocket.Dial(ctx, path, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": []string{origin}}})
	}
	if _, resp, err := dial("https://unrelated.example"); err == nil || resp == nil || resp.StatusCode != 403 {
		t.Fatal("cross-origin connection accepted")
	}
	open := func(auth string) *websocket.Conn {
		ws, _, err := dial(srv.URL)
		check(err)
		t.Cleanup(func() { ws.CloseNow() })
		data, _ := json.Marshal(consoleHello{Token: auth, Cols: 100, Rows: 30})
		check(ws.Write(ctx, websocket.MessageText, data))
		return ws
	}
	expect := func(ws *websocket.Conn, part string) {
		t.Helper()
		_, data, err := ws.Read(ctx)
		check(err)
		if !strings.Contains(string(data), part) {
			t.Fatalf("expected %q, got %q", part, data)
		}
	}
	expect(open("invalid"), "expired")
	expect(open(token), "--console")
	beat("inventory.v1", "console.v1")
	// Use a protocol peer instead of launching a login process on the test host.
	agent, err := client.Console(ctx)
	check(err)
	ws := open(token)
	defer ws.CloseNow()
	initial, err := agent.Recv()
	check(err)
	if initial.Cols != 100 || initial.Rows != 30 {
		t.Fatal("wrong size")
	}
	check(agent.Send(&pb.TerminalOutput{Ready: true}))
	expect(ws, "ready")
	expect(open(token), "già in uso")
	check(ws.Write(ctx, websocket.MessageText, []byte(`{"cols":90,"rows":24}`)))
	resize, err := agent.Recv()
	check(err)
	if resize.Cols != 90 || resize.Rows != 24 {
		t.Fatal("resize missing")
	}
	check(ws.Write(ctx, websocket.MessageBinary, []byte("test input")))
	in, err := agent.Recv()
	check(err)
	if string(in.Input) != "test input" {
		t.Fatal("input lost")
	}
	check(agent.Send(&pb.TerminalOutput{Output: []byte("test output")}))
	expect(ws, "test output")
	call(t, handler, "POST", "logout", "", token, 204)
	expect(ws, "expired")
	if _, err := agent.Recv(); err == nil {
		t.Fatal("terminal remained open")
	}
}
