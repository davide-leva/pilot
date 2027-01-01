package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	pb "pilot/api/proto"
	"pilot/internal/secrets"
	"pilot/internal/testdb"
)

func TestEnrollmentAndHeartbeat(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db := testdb.Open(t)
	var err error
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	path := t.TempDir() + "/ca.json"
	hub, rpc, err := New(db, path)
	check(err)
	defer rpc.Stop()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	check(err)
	go rpc.Serve(l)
	address := l.Addr().String()
	invite := func() string { inv, err := hub.Invite(ctx); check(err); return inv.Code }
	first, err := hub.SetupInvite(ctx, "")
	check(err)
	replacement, err := hub.SetupInvite(ctx, first.ID)
	check(err)
	if replacement.ID != first.ID || replacement.Code == first.Code {
		t.Fatal("expected a fresh code on the same invitation")
	}
	if _, err = Enroll(ctx, address, first.Code, "same"); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("replaced token: %v", err)
	}
	code := replacement.Code
	if len(code) > 72 {
		t.Fatal("invitation contains more than pin and token")
	}
	wrong := "A" + code[1:]
	if wrong == code {
		wrong = "B" + code[1:]
	}
	if _, err = Enroll(ctx, address, wrong, "same"); err == nil {
		t.Fatal("accepted wrong pin")
	}
	one, err := Enroll(ctx, address, code, "same")
	check(err)
	if _, err = Enroll(ctx, address, code, "same"); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("reuse: %v", err)
	}
	code = invite()
	_, err = db.Exec("UPDATE enrollment_tokens SET expires_at=now()")
	check(err)
	if _, err = Enroll(ctx, address, code, "same"); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("expiry: %v", err)
	}
	two, err := Enroll(ctx, address, invite(), "same")
	check(err)
	if bytes.Equal(one.DER, two.DER) {
		t.Fatal("shared certificate")
	}
	beat := &pb.Heartbeat{Version: "test", Capabilities: []string{"heartbeat.v1", "agent.manual-update.v1"}}
	heartbeat := func(pair KeyPair) (*pb.Receipt, error) {
		conn, err := Dial(address, pair)
		check(err)
		defer conn.Close()
		stream, err := pb.NewAgentsClient(conn).Connect(ctx)
		check(err)
		if err = stream.Send(beat); err != nil && err != io.EOF {
			return nil, err
		}
		return stream.Recv()
	}
	if _, err = heartbeat(KeyPair{CA: one.CA}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("without certificate: %v", err)
	}
	a, err := heartbeat(one)
	check(err)
	b, err := heartbeat(two)
	check(err)
	if a.HostId == b.HostId || a.AgentId == b.AgentId {
		t.Fatal("hostname collision")
	}
	_, err = db.Exec("UPDATE agents SET update_id='check',update_status='queued',update_until=now()+interval '10 minutes',update_repo=$1 WHERE id=$2", DefaultUpstream, a.AgentId)
	check(err)
	pending, err := heartbeat(one)
	check(err)
	if pending.UpdateId != "check" || pending.AgentUpstream != DefaultUpstream {
		t.Fatal(pending)
	}
	other, err := heartbeat(two)
	check(err)
	if other.UpdateId != "" || other.AgentUpstream != "" {
		t.Fatal("request sent to wrong host")
	}
	beat.UpdateId, beat.UpdateStatus = "check", "current"
	done, err := heartbeat(one)
	check(err)
	if done.UpdateId != "" || done.AgentUpstream != "" {
		t.Fatal("completed request sent again")
	}
	var state string
	check(db.QueryRow("SELECT update_status FROM agents WHERE id=$1", a.AgentId).Scan(&state))
	if state != "current" {
		t.Fatal(state)
	}
	beat.UpdateId, beat.UpdateStatus = "", ""
	online := func() bool {
		rows, err := hub.List(ctx)
		check(err)
		var list []struct {
			Online       bool
			IP           string
			InvitationID string `json:"invitation_id"`
		}
		check(json.Unmarshal(rows, &list))
		if len(list) != 2 {
			t.Fatalf("hosts: %d", len(list))
		}
		if list[0].InvitationID != first.ID {
			t.Fatal("wrong invitation")
		}
		if list[0].IP != "127.0.0.1" {
			t.Fatalf("peer IP: %q", list[0].IP)
		}
		return list[0].Online
	}
	if !online() {
		t.Fatal("heartbeat missing")
	}
	_, err = db.Exec("UPDATE agents SET last_seen=now()-interval '31 seconds'")
	check(err)
	if online() {
		t.Fatal("stale heartbeat")
	}
	file := t.TempDir() + "/identity"
	check(one.Save(file))
	restored, err := Load(file)
	check(err)
	again, err := heartbeat(restored)
	check(err)
	if a.HostId != again.HostId || a.AgentId != again.AgentId || !online() {
		t.Fatal("identity changed")
	}

	// Remove only the selected identity while its channels are open.
	conn, err := Dial(address, one)
	check(err)
	defer conn.Close()
	client := pb.NewAgentsClient(conn)
	active, err := client.Connect(ctx)
	check(err)
	check(active.Send(&pb.Heartbeat{Version: "test"}))
	_, err = active.Recv()
	check(err)
	console, err := client.Console(ctx)
	check(err)
	logs, err := client.Logs(ctx)
	check(err)
	var term *Terminal
	for term == nil {
		term, err = hub.OpenConsole(ctx, a.HostId)
		if err == ErrConsolePending && ctx.Err() == nil {
			time.Sleep(time.Millisecond)
			continue
		}
		check(err)
	}
	var actor int64
	check(db.QueryRow("INSERT INTO users(username,password_hash) VALUES('admin','unused') RETURNING id").Scan(&actor))
	check(hub.Remove(ctx, a.AgentId, actor))
	if _, err = active.Recv(); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("active stream: %v", err)
	}
	if _, err = console.Recv(); err == nil || status.Code(err) == codes.DeadlineExceeded {
		t.Fatalf("console: %v", err)
	}
	if _, err = logs.Recv(); err == nil || status.Code(err) == codes.DeadlineExceeded {
		t.Fatalf("logs: %v", err)
	}
	select {
	case <-term.Done:
	case <-ctx.Done():
		t.Fatal("terminal still open")
	}
	if _, err = heartbeat(one); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("revoked certificate: %v", err)
	}
	_, err = heartbeat(two)
	check(err)
	var kept bool
	check(db.QueryRow(`SELECT EXISTS(SELECT FROM hosts WHERE id=$1) AND NOT EXISTS(SELECT FROM setup_invites WHERE id=$2)
 AND EXISTS(SELECT FROM catalog_events WHERE actor_id=$3)`, a.HostId, first.ID, actor).Scan(&kept))
	if !kept {
		t.Fatal("host history, invitation cleanup or audit missing")
	}
}

func TestHeartbeatWithoutAssistantAccount(t *testing.T) {
	db := testdb.Open(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	hub, rpc, err := New(db, t.TempDir()+"/ca.json")
	if err != nil {
		t.Fatal(err)
	}
	defer rpc.Stop()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go rpc.Serve(listener)
	address := listener.Addr().String()
	invite, err := hub.Invite(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := Enroll(ctx, address, invite.Code, "test-node")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := Dial(address, pair)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	done := make(chan error, 1)
	go func() {
		done <- Stream(ctx, conn, true, false, "missing/pilot-account", "/docker", &Updater{version: "0.1.2"})
	}()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-done:
			t.Fatalf("stream stopped before first heartbeat: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-tick.C:
			var reported bool
			err = db.QueryRowContext(ctx, `SELECT EXISTS (SELECT FROM agents WHERE last_seen IS NOT NULL AND peer_ip IS NOT NULL AND version='0.1.2'
				AND 'console.v1'=ANY(capabilities)
				AND NOT capabilities && ARRAY['console.shell.v1','console.shell.pty.v1'])`).Scan(&reported)
			if err != nil {
				t.Fatal(err)
			}
			if reported {
				cancel()
				<-done
				return
			}
		}
	}
}

func TestReusableRegistration(t *testing.T) {
	db := testdb.Open(t)
	ctx := t.Context()
	dir := t.TempDir()
	vault, err := secrets.Open(ctx, db, dir+"/key")
	if err != nil {
		t.Fatal(err)
	}
	hub, rpc, err := New(db, dir+"/ca")
	if err != nil {
		t.Fatal(err)
	}
	defer rpc.Stop()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go rpc.Serve(listener)
	address := listener.Addr().String()
	code := func(rotate bool) string {
		token, err := vault.AgentRegistrationToken(ctx, rotate)
		if err != nil {
			t.Fatal(err)
		}
		return hub.InvitationCode(token)
	}
	first := code(false)
	for hostname, want := range map[string]string{"apps.avel.space": "apps", "db": "db", "10.0.0.1": "10.0.0.1"} {
		if code(false) != first {
			t.Fatal("registration code changed")
		}
		_, err := Enroll(ctx, address, first, hostname)
		if err != nil {
			t.Fatal(err)
		}
		var found bool
		if err := db.QueryRow("SELECT EXISTS(SELECT FROM hosts WHERE hostname=$1)", want).Scan(&found); err != nil || !found {
			t.Fatalf("expected %q: %v", want, err)
		}
	}
	next := code(true)
	if _, err := Enroll(ctx, address, first, "old"); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("old token: %v", err)
	}
	if _, err := Enroll(ctx, address, next, "new"); err != nil {
		t.Fatal(err)
	}
}
