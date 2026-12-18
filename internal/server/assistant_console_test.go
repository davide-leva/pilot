package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"pilot/internal/agents"
	"pilot/internal/testdb"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestAssistantConsoleView(t *testing.T) {
	p := principal{client: "chat", user: 1, conversation: "thread", view: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	g := &consoleGrant{view: p.view, conversation: p.conversation, user: p.user, ctx: context.Background(), expires: time.Now().Add(time.Hour)}
	g.seen.Store(time.Now().UnixMilli())
	if !g.matches(p) {
		t.Fatal("open chat denied")
	}
	other := p
	other.view = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if g.matches(other) {
		t.Fatal("another tab reused the grant")
	}
	other.view = ""
	if g.matches(other) {
		t.Fatal("missing tab reused the grant")
	}
	g.seen.Store(time.Now().Add(-chatGrace - time.Second).UnixMilli())
	if g.matches(p) {
		t.Fatal("lost chat still allowed")
	}
}

func TestAssistantConsoleBoundary(t *testing.T) {
	db := testdb.Open(t)
	t.Setenv("PILOT_AI_MODE", "copilot")
	t.Setenv("PILOT_AI_ENABLED", "1")
	t.Setenv("PILOT_AI_PROVIDER", "guided")
	if err := Bootstrap(context.Background(), db, "test-password"); err != nil {
		t.Fatal(err)
	}
	h := Router(db, fstest.MapFS{}, &agents.Hub{}, nil, nil)
	token := call(t, h, "POST", "login", `{"username":"admin","password":"test-password"}`, "", 200)["token"].(string)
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
	reply := post("messages", `{"message":"/console 1 id"}`, view, 200)
	if reply["permission"].(map[string]any)["level"] != "full" {
		t.Fatal(reply)
	}
	id := reply["conversation_id"].(string)
	path := "conversations/" + id + "/console"
	full := `{"conversation_id":"` + id + `","message":"/console","mode":"full"}`
	post("messages", full, view, 403)
	post(path, `{"full":true,"host":1}`, view, 403)
	grant := post(path, `{"full":true}`, view, 200)
	post("messages", full, strings.Repeat("b", 32), 403)
	post("messages", full, view, 200)
	renew := `{"renew":"` + grant["id"].(string) + `"}`
	post(path, renew, view, 200)
	post(path, strings.Replace(renew, "renew", "revoke", 1), view, 200)
	post("messages", full, view, 403)
	post(path, renew, view, 409)
}
