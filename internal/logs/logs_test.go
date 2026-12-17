package logs

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	pb "pilot/api/proto"
)

func TestDockerLogs(t *testing.T) {
	var buf bytes.Buffer
	for i, text := range []string{"INFO tè", "password=private", "authorization: Bearer private", "postgres://user:private@db"} {
		text = "2026-01-02T03:04:05.123456789Z " + text + "\n"
		buf.Write([]byte{byte(i%2 + 1), 0, 0, 0})
		binary.Write(&buf, binary.BigEndian, uint32(len(text)))
		buf.WriteString(text)
	}
	var lines []*pb.LogLine
	add := func(l *pb.LogLine) bool { lines = append(lines, l); return true }
	if err := decodeDocker(&buf, add); err != nil {
		t.Fatal(err)
	}
	if len(lines) != 4 || lines[0].Message != "INFO tè" || lines[1].Level != "info" {
		t.Fatal("invalid framing")
	}
	for _, line := range lines {
		if strings.Contains(line.Message, "private") {
			t.Fatal("unmasked credential")
		}
	}
	if err := decodeDocker(strings.NewReader("2026-01-02T03:04:05Z WARNING tty\r\n"), add); err != nil || len(lines) != 5 || lines[4].Level != "warn" {
		t.Fatal("TTY", err)
	}
	if err := decodeDocker(bytes.NewReader([]byte{1, 0, 0}), add); err == nil {
		t.Fatal("truncated header")
	}
}

func TestSharedSubscription(t *testing.T) {
	b := New(nil)
	keys := []Source{{1, "host"}}
	a, closeA := b.Subscribe(keys)
	defer closeA()
	publish := func(i int) {
		b.Publish(1, &pb.LogBatch{Source: "host", Initial: i == 1, Lines: []*pb.LogLine{Line(int64(i), "info", "event", "")}})
	}
	for i := 1; i <= 110; i++ {
		publish(i)
	}
	publish(110)
	if len(a.Events) != 110 {
		t.Fatal("replay duplicated")
	}
	c, closeC := b.Subscribe(keys)
	history := <-c.Events
	if len(history.Records) != 100 || history.Records[0].Timestamp.UnixNano() != 11 {
		t.Fatal("bad tail")
	}
	closeC()
	for i := 111; i <= 300; i++ {
		publish(i)
	}
	select {
	case <-a.Done:
	default:
		t.Fatal("slow client not evicted")
	}
	closeA()
	if ids, _ := b.Sources(1); len(ids) != 0 {
		t.Fatal("source leaked")
	}
}

func TestVictoriaLogs(t *testing.T) {
	address := os.Getenv("PILOT_TEST_VICTORIALOGS_URL")
	if address == "" {
		t.Skip("requires temporary VictoriaLogs")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	a, err := OpenArchive(ctx, address)
	if err != nil {
		t.Fatal(err)
	}
	b := New(a)
	id := fmt.Sprint(time.Now().UnixNano())
	a.Add(Record{42, "host", time.Now().UTC(), "warn", "synthetic", id})
	for ctx.Err() == nil {
		rows, err := b.History(ctx, []Source{{42, "host"}})
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.ID == id && row.Message == "synthetic" && row.Level == "warn" {
				return
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatal("no record in archive")
}

func TestDockerSeverityIndependentOfStream(t *testing.T) {
	for _, tc := range []struct{ message, want string }{
		{"2026/12/17 00:10:43 Pilot in ascolto su :8090", "info"},
		{"2026/12/17 00:10:43 goose: successfully migrated database to version: 9", "info"},
		{"2026/12/17 00:10:43 OK   009_cloudflare_zone.sql (7.27ms)", "info"},
		{"2026-12-17 00:10:04.486 UTC [27] LOG:  checkpoint starting: time", "info"},
		{"2026-12-17 00:10:09.431 UTC [27] LOG:  checkpoint complete: wrote 50 buffers", "info"},
		{"2026-12-17 00:10:09.431 UTC [27] ERROR:  relation does not exist", "error"},
		{"WARNING:  connection lost", "warn"},
		{"panic: unexpected state", "fatal"},
	} {
		for _, stream := range []byte{1, 2} {
			var buf bytes.Buffer
			text := "2026-12-17T00:10:43Z " + tc.message + "\n"
			buf.Write([]byte{stream, 0, 0, 0})
			binary.Write(&buf, binary.BigEndian, uint32(len(text)))
			buf.WriteString(text)
			var got string
			err := decodeDocker(&buf, func(l *pb.LogLine) bool { got = l.Level; return true })
			if err != nil || got != tc.want {
				t.Errorf("stream %d, %q: got %q, want %q (%v)", stream, tc.message, got, tc.want, err)
			}
		}
	}
}
