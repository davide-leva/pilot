package server

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"pilot/internal/testdb"
)

func TestChatTasks(t *testing.T) {
	db := testdb.Open(t)
	t.Setenv("PILOT_AI_ENABLED", "1")
	t.Setenv("PILOT_AI_PROVIDER", "guided")
	if err := Bootstrap(context.Background(), db, "test-password"); err != nil {
		t.Fatal(err)
	}
	h := Router(db, fstest.MapFS{}, nil, nil, nil)
	login := func() string {
		return call(t, h, "POST", "login", `{"username":"admin","password":"test-password"}`, "", 200)["token"].(string)
	}
	token, other := login(), login()
	directory := call(t, h, "POST", "assistant/tools", `{"mode":"observer"}`, token, 200)
	if len(directory["tools"].([]any)) != 50 {
		t.Fatal(directory)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM conversations").Scan(&count); err != nil || count != 0 {
		t.Fatal(err, count)
	}
	task := call(t, h, "POST", "assistant/messages", `{"message":"host","mode":"observer","async":true}`, token, 202)
	path := "assistant/tasks/" + task["task_id"].(string)
	call(t, h, "POST", path, "{}", other, 404)
	for i := 0; i < 100; i++ {
		result := call(t, h, "POST", path, "{}", token, 200)
		if result["done"] == true {
			if result["reply"] == nil || result["error"] != nil {
				t.Fatal(result)
			}
			req := httptest.NewRequest("POST", "/api/"+path, nil)
			req.Header.Set("Accept", "text/event-stream")
			req.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if !w.Flushed || !strings.Contains(w.Body.String(), `"done":true`) || !strings.HasPrefix(w.Body.String(), "data: ") {
				t.Fatal(w.Body.String())
			}
			var tokens int
			if err := db.QueryRow("SELECT (usage->>'tokens')::int FROM assistant_turns WHERE conversation_id=$1", result["reply"].(map[string]any)["conversation_id"]).Scan(&tokens); err != nil || tokens != 0 {
				t.Fatal("missing usage", err)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("task did not finish")
}
func TestMonthlyBudget(t *testing.T) {
	t.Setenv("PILOT_AI_MONTHLY_CENTS", "1")
	task := &chatTask{db: testdb.Open(t)}
	ctx := context.Background()
	month, err := task.reserveMonth(ctx, 900000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = task.reserveMonth(ctx, 200000); !isLimit(err) {
		t.Fatal("overspend", err)
	}
	task.account(month, -700000, 200000, 123)
	if _, err = task.reserveMonth(ctx, 800000); err != nil {
		t.Fatal(err)
	}
	if task.snapshot().Tokens != 123 {
		t.Fatal("usage missing")
	}
}
func TestAssistantLimitOptions(t *testing.T) {
	for _, test := range []map[string]string{{"RETRIES": "0"}, {"UNKNOWN": "10"}, {"MAX_CALLS": "501"}} {
		if _, err := aiLimitChanges(test); err == nil {
			t.Fatal(test)
		}
	}
	if changes, err := (setupOptions{Section: "assistant-limits", Limits: map[string]string{"RETRIES": "4"}}).changes(); err != nil || changes["PILOT_AI_RETRIES"] != "4" {
		t.Fatal(changes, err)
	}
}

func TestTaskTimeline(t *testing.T) {
	task := &chatTask{}
	ctx := context.WithValue(context.Background(), taskKey{}, task)
	progress(ctx, actionLabel(modelCall{name: "host_console", args: []byte(`{"command":"docker compose up -d private-value"}`)}), true, false)
	first := task.snapshot()
	toolFinished(ctx, observation{Items: []object{{"exit_code": int32(1)}}})
	progress(ctx, "docker_status", true, false)
	now := task.snapshot()
	if first.Actions[0].State != "running" || strings.Contains(first.Step, "private-value") || now.Actions[0].State != "warning" || now.Calls != 2 || now.Actions[1].State != "running" {
		t.Fatal(first, now)
	}
}
