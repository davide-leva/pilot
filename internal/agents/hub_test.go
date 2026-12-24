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
	heartbeat := func(pair KeyPair) (*pb.Receipt, error) {
		conn, err := Dial(address, pair)
		check(err)
		defer conn.Close()
		stream, err := pb.NewAgentsClient(conn).Connect(ctx)
		check(err)
		if err = stream.Send(&pb.Heartbeat{Version: "test", Capabilities: []string{"heartbeat.v1"}}); err != nil && err != io.EOF {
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
}
