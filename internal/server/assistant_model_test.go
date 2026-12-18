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

func TestAssistantConsoleProposal(t *testing.T) {
	db := testdb.Open(t)
	t.Setenv("PILOT_AI_MODE", "copilot")
	_, err := db.Exec(`INSERT INTO hosts(hostname) VALUES('web'); INSERT INTO agents(id,host_id,certificate_hash,capabilities,last_seen) VALUES('a',1,'a','{console.assistant.v1}',now())`)
	if err != nil {
		t.Fatal(err)
	}
	o := observer{api: api{db: db}, consoles: &consoleRegistry{}}
	p := principal{user: 1, client: "chat", conversation: "test", allow: grants{"hosts:read": {"1"}, "docker:plan": {"*"}}}
	for _, tc := range []struct {
		client  string
		copilot bool
	}{{"chat", true}, {"chat", false}, {"mcp", true}} {
		p.client = tc.client
		if tc.copilot {
			p.allow["docker:plan"] = []string{"*"}
		} else {
			delete(p.allow, "docker:plan")
		}
		allowed := tc.client == "chat" && tc.copilot
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if strings.Contains(string(b), `"name":"request_console"`) != allowed || strings.Contains(string(b), `"name":"host_console"`) {
				t.Error("wrong tools")
			}
			fmt.Fprint(w, `{"status":"completed","output":[{"type":"function_call","name":"request_console","call_id":"c","arguments":"{\"resource\":\"1\",\"scope\":\"diagnostic\",\"reason\":\"Verifico il processo locale.\"}"}]}`)
		}))
		m := modelClient{provider: "openai", endpoint: srv.URL, model: "test", client: srv.Client(), key: []byte("fake-key"), remaining: 100000}
		r, err := o.complete(context.Background(), p, "verifica web", nil, m)
		srv.Close()
		if allowed {
			if err != nil || r.ConsoleReview == nil || r.ConsoleReview.Name != "web" || r.ConsoleReview.Scope != "diagnostic" || len(o.consoles.active) != 0 {
				t.Fatal(r, err)
			}
		} else if err != deniedRead || r.ConsoleReview != nil {
			t.Fatal(r, err)
		}
	}
}
