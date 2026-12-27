package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"pilot/internal/testdb"
)

func TestPageTitleCadence(t *testing.T) {
	db := testdb.Open(t)
	if err := Bootstrap(context.Background(), db, "test-password"); err != nil {
		t.Fatal(err)
	}
	var reviews []titleReview
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/show" {
			fmt.Fprint(w, `{"capabilities":["tools"]}`)
			return
		}
		var input struct {
			Tools    []struct{ Function struct{ Name string } }
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
			return
		}
		if len(input.Tools) != 1 || input.Tools[0].Function.Name != "page_title" {
			fmt.Fprint(w, `{"message":{"content":"Risposta"}}`)
			return
		}
		if !strings.Contains(input.Messages[0].Content, "Write all user-facing text in English,") {
			t.Error("missing title language")
		}
		var review titleReview
		if err := json.Unmarshal([]byte(input.Messages[1].Content), &review); err != nil {
			t.Error(err)
			return
		}
		reviews = append(reviews, review)
		title := "Pubblicazione di Immich"
		if len(reviews) == 2 {
			title = "Un altro titolo"
		}
		if len(reviews) == 3 {
			title = "Controlli TLS di origine"
		}
		fmt.Fprintf(w, `{"message":{"tool_calls":[{"function":{"name":"page_title","arguments":{"changed":%t,"title":%q}}}]}}`, len(reviews) != 2, title)
	}))
	defer provider.Close()
	t.Setenv("PILOT_AI_ENABLED", "1")
	t.Setenv("PILOT_AI_HISTORY", "2")
	t.Setenv("PILOT_AI_PROVIDER", "ollama")
	t.Setenv("PILOT_AI_MODEL", "test")
	t.Setenv("PILOT_OLLAMA_URL", provider.URL)
	h := Router(db, fstest.MapFS{}, nil, nil, nil)
	token := call(t, h, "POST", "login", `{"username":"admin","password":"test-password"}`, "", 200)["token"].(string)
	var id string
	for n := 1; n <= 12; n++ {
		q := fmt.Sprintf("Immich %d", n)
		want := "Pubblicazione di Immich"
		if n >= 11 {
			q = "Parliamo di TLS"
			want = "Controlli TLS di origine"
		}
		reply := call(t, h, "POST", "assistant/messages", fmt.Sprintf(`{"conversation_id":%q,"message":%q}`, id, q), token, 200)
		id = reply["conversation_id"].(string)
		var saved string
		if err := db.QueryRow("SELECT title FROM conversations WHERE id=$1", id).Scan(&saved); err != nil || saved != want || reply["title"] != want || len(reviews) != (n-1)/5+1 {
			t.Fatal(n, err, saved, reply, reviews)
		}
	}
	if reviews[0].Current != "" || reviews[2].Current != "Pubblicazione di Immich" || reviews[2].Questions[2] != "Parliamo di TLS" {
		t.Fatal(reviews)
	}
}

func TestPageTitleOpenAI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Instructions string
			ToolChoice   struct{ Name string } `json:"tool_choice"`
			Stream       bool
			Input        string
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil || !strings.Contains(in.Instructions, "Write all user-facing text in Italian,") || in.Stream || in.ToolChoice.Name != "page_title" || strings.Contains(in.Input, "private-command") {
			t.Error(in)
		}
		fmt.Fprint(w, `{"status":"completed","output":[{"type":"function_call","name":"page_title","arguments":"{\"changed\":true,\"title\":\"  Stato   host  \"}"}],"usage":{"input_tokens":10,"output_tokens":5}}`)
	}))
	defer srv.Close()
	task := &chatTask{stream: true}
	m := modelClient{lang: "it", provider: "openai", client: srv.Client(), endpoint: srv.URL, remaining: 100000}
	review := scheduledTitle(5, "Titolo", []chatTurn{{Question: "/console 1 private-command"}}, "Come stanno gli host?")
	if title := m.pageTitle(context.WithValue(context.Background(), taskKey{}, task), review); title != "Stato host" || task.snapshot().Tokens != 15 {
		t.Fatal(title, task.snapshot())
	}
	for _, bad := range []string{"password=private", "<script>", " ", strings.Repeat("è", 81)} {
		if cleanChatTitle(bad) != "" {
			t.Fatal("unsafe title")
		}
	}
}
