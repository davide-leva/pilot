package server

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"

	"pilot/internal/agents"
	"pilot/internal/testdb"
	"testing"
	"testing/fstest"
)

func TestHostFilesAccess(t *testing.T) {
	db := testdb.Open(t)
	h := Router(db, fstest.MapFS{}, &agents.Hub{}, nil, nil)
	for _, user := range []string{"admin", "reader"} {
		if _, err := db.Exec(`WITH u AS (INSERT INTO users(username,password_hash) VALUES($1,'unused') RETURNING id)
 INSERT INTO sessions(token_hash,user_id,expires_at) SELECT $2,id,now()+interval '1 hour' FROM u`, user, codeHash(user)); err != nil {
			t.Fatal(err)
		}
	}
	const archive = `{"files":[{"host":1,"path":"folder/doc","version":"abc"},{"host":2,"path":"folder/doc","version":"b"}]}`
	call(t, h, "POST", "files/zip", archive, "", 401)
	call(t, h, "POST", "files/zip", archive, "reader", 403)
	call(t, h, "POST", "files/zip", archive, "admin", 409)
	call(t, h, "POST", "files/zip", strings.Replace(archive, "folder/doc", "../bad", 1), "admin", 400)
	call(t, h, "POST", "files/zip", strings.Replace(archive, "2", "1", 1), "admin", 400)
	req := httptest.NewRequest("POST", "/api/files/zip", strings.NewReader(archive))
	req.Header.Set("Authorization", "Bearer admin")
	w := httptest.NewRecorder()
	a := api{db: db}
	a.admin(a.filesZIP(sampleFiles{}))(w, req)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" {
		t.Fatal(w.Code)
	}
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil || len(z.File) != 2 {
		t.Fatal(err)
	}
	for i, f := range z.File {
		if f.Name != fmt.Sprintf("host-%d/folder/doc", i+1) {
			t.Fatal(f.Name)
		}
		stream, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(stream)
		stream.Close()
		if err != nil || string(content) != fmt.Sprintf("host %d", i+1) {
			t.Fatal(string(content), err)
		}
	}
	const listing = `{"host":1,"action":"list","path":"."}`
	call(t, h, "POST", "files", listing, "", 401)
	call(t, h, "POST", "files", listing, "reader", 403)
	call(t, h, "POST", "files", listing, "admin", 409)
	for _, input := range []string{
		`{"host":1,"action":"mkdir","path":"../other"}`,
		`{"host":1,"action":"list","path":"/etc"}`,
		`{"host":1,"action":"remove","path":"doc"}`,
		`{"host":1,"action":"move","path":"doc","target":2,"version":"x","destination":"."}`,
		`{"host":1,"action":"move","path":"doc","target":1,"version":"x","destination":".","confirm":true}`,
	} {
		call(t, h, "POST", "files", input, "admin", 400)
	}
	call(t, h, "POST", "files", `{"host":1,"action":"copy","path":"doc","target":2,"version":"x","destination":".","confirm":true}`, "admin", 409)
}

type sampleFiles struct{}

func (sampleFiles) WriteFile(ctx context.Context, id int64, name, version string, out io.Writer) error {
	_, err := fmt.Fprintf(out, "host %d", id)
	return err
}
