package agents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"net"
	"os"
	"path/filepath"
	pb "pilot/api/proto"
	"testing"
	"time"

	"pilot/internal/testdb"
)

func TestFilesAcrossAgents(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db := testdb.Open(t)
	hub, rpc, err := New(db, filepath.Join(t.TempDir(), "ca.json"))
	check(err)
	defer rpc.Stop()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	check(err)
	go rpc.Serve(l)
	address := l.Addr().String()
	start := func(name, base string) int64 {
		inv, err := hub.Invite(ctx)
		check(err)
		identity, err := Enroll(ctx, address, inv.Code, name)
		check(err)
		conn, err := Dial(address, identity)
		check(err)
		t.Cleanup(func() { conn.Close() })
		go runFiles(ctx, conn, base)
		var id int64
		check(db.QueryRow("SELECT id FROM hosts WHERE hostname=$1", name).Scan(&id))
		for ctx.Err() == nil {
			hub.files.Lock()
			ready := hub.files.slots[id] != nil
			hub.files.Unlock()
			if ready {
				return id
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("missing files channel")
		return 0
	}
	a, b := t.TempDir(), t.TempDir()
	from, to := start("source", a), start("target", b)
	data := bytes.Repeat([]byte("abcd"), fileChunk+1)
	check(os.WriteFile(filepath.Join(a, "prova.txt"), data, 0600))
	check(os.Symlink(b, filepath.Join(a, "external")))
	list, err := hub.FileAction(ctx, from, from, "list", ".", "", "")
	check(err)
	if len(list.Entries) != 1 || list.Entries[0].Name != "prova.txt" {
		t.Fatal(list)
	}
	version := list.Entries[0].Version
	var buf bytes.Buffer
	check(hub.WriteFile(ctx, from, "prova.txt", version, &buf))
	if !bytes.Equal(buf.Bytes(), data) {
		t.Fatal("downloaded file differs")
	}
	if hub.WriteFile(ctx, from, "prova.txt", "old", &buf) == nil {
		t.Fatal("downloaded stale file")
	}
	for _, unsafe := range []string{"..", "/etc", "external", "./external"} {
		if _, err = hub.FileAction(ctx, from, from, "list", unsafe, "", ""); err == nil {
			t.Fatal("unconfined path")
		}
	}
	_, err = hub.FileAction(ctx, from, from, "mkdir", "archivio", "", "")
	check(err)
	_, err = hub.FileAction(ctx, from, from, "copy", "prova.txt", "archivio/prova.txt", version)
	check(err)
	got, err := os.ReadFile(filepath.Join(a, "archivio/prova.txt"))
	check(err)
	if !bytes.Equal(got, data) {
		t.Fatal("local data")
	}
	if _, err = hub.FileAction(ctx, from, from, "move", "prova.txt", "archivio/prova.txt", version); err == nil {
		t.Fatal("overwrite")
	}
	if _, err = hub.FileAction(ctx, from, to, "move", "prova.txt", "prova.txt", "old"); err == nil {
		t.Fatal("stale")
	}
	_, err = hub.FileAction(ctx, from, to, "move", "prova.txt", "prova.txt", version)
	check(err)
	got, err = os.ReadFile(filepath.Join(b, "prova.txt"))
	check(err)
	if !bytes.Equal(got, data) {
		t.Fatal("remote data")
	}
	if _, err = os.Stat(filepath.Join(a, "prova.txt")); !os.IsNotExist(err) {
		t.Fatal("source still exists")
	}
}

func TestFilesCorruptedStaging(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	f := fileSession{root: root}
	if r := f.handle(&pb.FileCommand{Action: "create", Path: "report"}); r.Error != "" {
		t.Fatal(r)
	}
	if r := f.handle(&pb.FileCommand{Action: "write", Data: []byte("file")}); r.Error != "" {
		t.Fatal(r)
	}
	if err := root.WriteFile(f.temp, []byte("corrupted"), 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("file"))
	if r := f.handle(&pb.FileCommand{Action: "commit", Digest: digest[:]}); r.Error != "integrity" {
		t.Fatal(r)
	}
	f.close()
	entries, err := os.ReadDir(root.Name())
	if err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}

func TestFilesRoot(t *testing.T) {
	for _, base := range []string{"", "/"} {
		root, err := openFileRoot(base)
		if err != nil {
			t.Fatal(err)
		}
		f := fileSession{root: root}
		if root.Name() != "/" || !f.validDir(".") || f.allowed("proc/self") || f.allowed("sys") || f.allowed("dev/zero") || !f.allowed("home") {
			t.Fatal("unexpected host root")
		}
		root.Close()
	}
	if root, err := openFileRoot("relative"); err == nil {
		root.Close()
		t.Fatal("relative root")
	}
}
