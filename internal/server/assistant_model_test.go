package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pilot/internal/testdb"
)

func TestAssistantProviders(t *testing.T) {
	db := testdb.Open(t)
	if _, err := db.Exec("INSERT INTO users(username,password_hash) VALUES('admin','unused')"); err != nil {
		t.Fatal(err)
	}
	o := observer{api: api{db: db}}
	p := principal{user: 1, client: "chat", allow: grants{"hosts:read": {"1"}}}
	for _, mode := range []string{"openai", "ollama", "simple", "denied", "limit"} {
		t.Run(mode, func(t *testing.T) {
			count := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				s := string(b)
				if strings.Contains(s, "docker_status") || strings.Contains(s, "fake-key") {
					t.Error("grant or credential leaked")
				}
				if r.URL.Path != "/api/show" && !strings.Contains(s, "```avel-ui") {
					t.Error("missing UI instructions")
				}
				if mode == "openai" {
					if r.URL.Path != "/responses" || r.Header.Get("Authorization") != "Bearer fake-key" {
						t.Error("bad request")
					}
					if strings.Contains(s, "function_call_output") {
						fmt.Fprint(w, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}]}`)
					} else {
						fmt.Fprint(w, `{"status":"completed","output":[{"type":"function_call","name":"host_status","call_id":"c","arguments":"{\"resource\":\"1\"}"}]}`)
					}
					return
				}
				if r.Header.Get("Authorization") != "" {
					t.Error("key sent to local model")
				}
				if r.URL.Path == "/api/show" {
					if mode == "simple" {
						fmt.Fprint(w, `{"capabilities":[]}`)
					} else {
						fmt.Fprint(w, `{"capabilities":["tools"]}`)
					}
					return
				}
				count++
				switch {
				case mode == "simple" || mode == "ollama" && count == 2:
					if !strings.Contains(s, "read_at") {
						t.Error("missing observation")
					}
					fmt.Fprint(w, `{"message":{"content":"ok"}}`)
				case mode == "denied":
					fmt.Fprint(w, `{"message":{"tool_calls":[{"function":{"name":"console","arguments":{"resource":"1"}}}]}}`)
				default:
					fmt.Fprint(w, `{"message":{"tool_calls":[{"function":{"name":"host_status","arguments":{"resource":"1"}}}]}}`)
				}
			}))
			defer srv.Close()
			t.Setenv("PILOT_AI_MAX_CALLS", "1")
			m := modelClient{provider: mode, endpoint: srv.URL, model: "test", client: srv.Client(), key: []byte("fake-key"), remaining: 100000}
			r, err := o.complete(context.Background(), p, "host", nil, m)
			if mode == "denied" && err == deniedRead || mode == "limit" && err == modelLimit {
				return
			}
			if err != nil || r.Answer != "ok" || len(r.Sources) != 1 || mode == "limit" || mode == "denied" {
				t.Fatal(err, r)
			}
		})
	}
}

func TestAssistantCostGuard(t *testing.T) {
	t.Setenv("PILOT_AI_MAX_CENTS", "1")
	t.Setenv("PILOT_AI_INPUT_CENTS_PER_MILLION", "100")
	t.Setenv("PILOT_AI_OUTPUT_CENTS_PER_MILLION", "")
	if _, err := configuredBudget(); err != modelLimit {
		t.Fatal("missing rate")
	}
	t.Setenv("PILOT_AI_OUTPUT_CENTS_PER_MILLION", "500")
	budget, err := configuredBudget()
	if err != nil || budget.reserve(1000, 1000) != nil || budget.reserve(1000, 1000) != modelLimit {
		t.Fatal("expected second round to exceed budget")
	}
}
