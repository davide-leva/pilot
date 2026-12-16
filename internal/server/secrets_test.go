package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"pilot/internal/secrets"
	"pilot/internal/testdb"
)

func TestSecretsHTTP(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	if err := Bootstrap(ctx, db, "test-password-5"); err != nil {
		t.Fatal(err)
	}
	v, err := secrets.Open(ctx, db, t.TempDir()+"/key")
	if err != nil {
		t.Fatal(err)
	}
	h := Router(db, fstest.MapFS{}, nil, nil, v)
	call(t, h, "GET", "secrets", "", "", 401)
	call(t, h, "POST", "secrets", "{}", "", 401)
	token := call(t, h, "POST", "login", `{"username":"admin","password":"test-password-5"}`, "", 200)["token"].(string)
	post := func(path, body string, want int) map[string]any {
		t.Helper()
		out := call(t, h, "POST", path, body, token, want)
		data, _ := json.Marshal(out)
		if strings.Contains(string(data), "TEST_ONLY") {
			t.Fatal("write leaked plaintext")
		}
		return out
	}
	post("secrets", `{"ref":"bad","value":"TEST_ONLY"}`, 400)
	post("secrets", `{"ref":"secret://app/db","value":"TEST_ONLY","unknown":true}`, 400)
	body := `{"ref":"secret://app/db","value":"TEST_ONLY"}`
	out := post("secrets", body, 200)
	post("secrets", body, 409)
	path := "secrets/" + out["id"].(string)
	call(t, h, "GET", path, "", token, 404)
	post(path+"/rotate", `{"revision":1,"value":"TEST_ONLY_2"}`, 200)
	post(path+"/rotate", `{"revision":1,"value":"TEST_ONLY_3"}`, 409)
	r := httptest.NewRequest("GET", "/api/secrets", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("invalid metadata response")
	}
	for _, key := range []string{"TEST_ONLY", "ciphertext", "key_hash", `"value"`} {
		if strings.Contains(w.Body.String(), key) {
			t.Fatal("unexpected sensitive field")
		}
	}
	var rows []struct {
		Version int
		Ref     string
	}
	if err = json.Unmarshal(w.Body.Bytes(), &rows); err != nil || len(rows) != 1 || rows[0].Version != 2 || rows[0].Ref != "secret://app/db" {
		t.Fatal("bad metadata")
	}
	_, err = db.Exec("UPDATE users SET username='reader' WHERE username='admin'")
	if err != nil {
		t.Fatal(err)
	}
	call(t, h, "GET", "secrets", "", token, 403)
	post(path+"/delete", `{"revision":2}`, 403)
}
