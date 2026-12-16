package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	pb "pilot/api/proto"
	"pilot/internal/agents"
	"pilot/internal/logs"
	"pilot/internal/testdb"
)

func TestLogStream(t *testing.T) {
	db := testdb.Open(t)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(Bootstrap(ctx, db, "test-password-4"))
	_, err := db.Exec(`INSERT INTO hosts(hostname) VALUES('host');
 INSERT INTO agents(id,host_id,certificate_hash,version,last_seen,capabilities) VALUES('agent',1,'hash','1',now(),'{logs.v1}')`)
	check(err)
	b := logs.New(nil)
	h := Router(db, fstest.MapFS{}, &agents.Hub{LogsBroker: b}, nil, nil)
	path := "logs/stream?host_id=1&container_id=host&tail=100"
	call(t, h, "GET", path, "", "", 401)
	login := func() string {
		return call(t, h, "POST", "login", `{"username":"admin","password":"test-password-4"}`, "", 200)["token"].(string)
	}
	token := login()
	call(t, h, "GET", "logs/stream?tail=101", "", token, 400)
	call(t, h, "GET", "logs/stream?tail=500", "", token, 409)
	call(t, h, "GET", "logs/stream?host_id=1&container_id=unknown", "", token, 404)
	srv := httptest.NewServer(h)
	defer srv.Close()
	open := func() *http.Response {
		req, err := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/"+path, nil)
		check(err)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		check(err)
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != "text/event-stream" {
			t.Fatal(res.Status)
		}
		return res
	}
	res := open()
	defer res.Body.Close()
	batch := &pb.LogBatch{Source: "host", Initial: true}
	for i := 1; i <= 100; i++ {
		batch.Lines = append(batch.Lines, logs.Line(int64(i), "info", "test", ""))
	}
	b.Publish(2, batch)
	b.Publish(1, batch)
	b.Publish(1, &pb.LogBatch{Source: "host", Lines: []*pb.LogLine{logs.Line(101, "info", "live", "")}})
	scan := bufio.NewScanner(res.Body)
	count := 0
	for scan.Scan() {
		data, ok := strings.CutPrefix(scan.Text(), "data: ")
		if !ok {
			continue
		}
		if count == 101 {
			if data != `{"expired":true}` {
				t.Fatal("session not terminated")
			}
			count++
			continue
		}
		var row logs.Record
		check(json.Unmarshal([]byte(data), &row))
		count++
		if row.Timestamp.UnixNano() != int64(count) || row.Host != 1 {
			t.Fatal("invalid replay or host")
		}
		if count == 101 {
			_, err = db.Exec("UPDATE sessions SET expires_at=now()")
			check(err)
		}
	}
	check(scan.Err())
	if count != 102 {
		t.Fatal(count)
	}
	call(t, h, "GET", path, "", token, 401)
	token = login()
	other := open()
	defer other.Body.Close()
	b.Disconnect(1)
	scan = bufio.NewScanner(other.Body)
	for scan.Scan() {
	}
	check(scan.Err())
	if ids, _ := b.Sources(1); len(ids) != 0 {
		t.Fatal("reader not released")
	}
}
