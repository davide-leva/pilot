package agents

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"pilot"
	pb "pilot/api/proto"
)

func TestEnrollmentAndHeartbeat(t *testing.T) {
	url := os.Getenv("PILOT_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires temporary PostgreSQL")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("pgx", url)
	check(err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec("CREATE TEMP TABLE anchor(id int); SET search_path TO pg_temp")
	check(err)
	goose.SetBaseFS(pilot.Assets)
	check(goose.SetDialect("postgres"))
	check(goose.Up(db, "migrations"))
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
	code := invite()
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
		var list []struct{ Online bool }
		check(json.Unmarshal(rows, &list))
		if len(list) != 2 {
			t.Fatalf("hosts: %d", len(list))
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
