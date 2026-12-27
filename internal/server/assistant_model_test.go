package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"pilot/internal/operations"
	"strings"
	"testing"
	"time"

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
			p := p
			p.lang = "en"
			expectedLanguage := "English"
			if mode == "ollama" {
				p.lang = "it"
				expectedLanguage = "Italian"
			}
			count := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				s := string(b)
				if strings.Contains(s, "docker_status") || strings.Contains(s, "fake-key") {
					t.Error("grant or credential leaked")
				}
				if r.URL.Path != "/api/show" && !strings.Contains(s, "Write all user-facing text in "+expectedLanguage+",") {
					t.Error("missing response language", expectedLanguage)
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
			if mode == "denied" && err == deniedRead || mode == "limit" && err == toolLimit {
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
	if _, err := configuredBudget(); err != invalidRates {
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
		allowed := tc.client == "chat"
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			if strings.Contains(string(b), `"name":"request_permission"`) != allowed || strings.Contains(string(b), `"name":"host_console"`) {
				t.Error("wrong tools")
			}
			fmt.Fprint(w, `{"status":"completed","output":[{"type":"function_call","name":"request_permission","call_id":"c","arguments":"{\"level\":\"full\",\"reason\":\"Verifico il processo locale.\"}"}]}`)
		}))
		m := modelClient{provider: "openai", endpoint: srv.URL, model: "test", client: srv.Client(), key: []byte("fake-key"), remaining: 100000}
		r, err := o.complete(context.Background(), p, "verifica web", nil, m)
		srv.Close()
		if allowed {
			if err != nil || r.Permission == nil || r.Permission.Level != "full" || len(o.consoles.active) != 0 {
				t.Fatal(r, err)
			}
		} else if err != deniedRead || r.Permission != nil {
			t.Fatal(r, err)
		}
	}
}

func TestModelHTTPError(t *testing.T) {
	for _, tc := range []struct {
		status            int
		code, param, want string
	}{
		{400, "invalid_function_parameters", "tools[1].parameters", "strumenti"},
		{401, "invalid_api_key", "", "credenziale"},
		{429, "insufficient_quota", "", "Quota API"},
		{429, "rate_limit_exceeded", "", "429"},
		{503, "", "", "503"},
	} {
		body := fmt.Sprintf(`{"error":{"code":%q,"param":%q,"message":"secret-value"}}`, tc.code, tc.param)
		err := modelHTTPError(&http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(body))})
		if !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "secret-value") {
			t.Fatal(err)
		}
	}
}

func TestChatModeRequests(t *testing.T) {
	t.Setenv("PILOT_AI_MODE", "copilot")
	for _, mode := range []string{"observer", "copilot", "full"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			o := observer{engine: &operations.Engine{}, consoles: &consoleRegistry{}}
			p := principal{client: "chat", conversation: "test", allow: adminGrants()}
			if mode != "observer" {
				for _, tool := range planTools {
					p.allow[tool.scope] = []string{"*"}
				}
			}
			if mode == "full" {
				p.view = strings.Repeat("a", 32)
				p.terminal = &consoleGrant{ctx: ctx, view: p.view, conversation: p.conversation, expires: time.Now().Add(time.Minute)}
				p.terminal.seen.Store(time.Now().UnixMilli())
				p.allow["console:session"] = []string{"*"}
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Instructions string
					Tools        []struct {
						Name       string
						Strict     bool
						Parameters struct {
							Properties           map[string]any
							Required             []string
							AdditionalProperties bool
						}
					}
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				if strings.Contains(body.Instructions, "docker compose up -d") != (mode == "full") {
					t.Error("new stack creation requires Full Access")
				}
				seen := map[string]bool{}
				for _, tool := range body.Tools {
					params := tool.Parameters
					if seen[tool.Name] || !tool.Strict || params.AdditionalProperties || len(params.Required) != len(params.Properties) {
						t.Errorf("invalid schema for %s", tool.Name)
					}
					for _, field := range params.Required {
						if params.Properties[field] == nil {
							t.Errorf("missing %s.%s", tool.Name, field)
						}
					}
					seen[tool.Name] = true
				}
				if seen["request_permission"] != (mode != "full") || seen["host_console"] != (mode == "full") || seen["service_create"] != (mode == "full") || seen["stack_plan"] != (mode != "observer") || seen["dns_create_plan"] != (mode != "observer") {
					t.Error("wrong tools for mode")
				}
				fmt.Fprint(w, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"Ciao!"}]}]}`)
			}))
			defer srv.Close()
			reply, err := o.complete(ctx, p, "ciao", nil, modelClient{provider: "openai", model: "test", endpoint: srv.URL, client: srv.Client(), remaining: 100000})
			if err != nil || reply.Answer != "Ciao!" {
				t.Fatal(err)
			}
		})
	}
}

func TestInitialModelRetry(t *testing.T) {
	t.Setenv("PILOT_AI_RETRIES", "1")
	for _, tc := range []struct {
		status   int
		attempts int
		success  bool
	}{
		{503, 2, true}, {401, 1, false}, {429, 1, false}, {502, 2, false},
	} {
		attempts := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempts++
			if !tc.success || attempts == 1 {
				w.WriteHeader(tc.status)
				return
			}
			fmt.Fprint(w, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"Ciao!"}]}]}`)
		}))
		reply, err := (observer{}).complete(context.Background(), principal{client: "chat", allow: adminGrants()}, "ciao", nil, modelClient{provider: "openai", model: "test", endpoint: srv.URL, client: srv.Client(), remaining: 100000})
		srv.Close()
		if attempts != tc.attempts || (err == nil) != tc.success || tc.success && reply.Answer != "Ciao!" {
			t.Fatal(tc.status, attempts, err)
		}
	}
}

func TestModelLimitReceipts(t *testing.T) {
	r := chatReply{Sources: []source{{Console: &consoleReceipt{Host: "7", ExitCode: 0}}, {Console: &consoleReceipt{Host: "7", ExitCode: 2}}}}
	for _, limit := range []requestLimit{modelLimit, toolLimit, answerLimit} {
		got, err := chatLanguage("it").limitReply(r, limit)
		if err != nil || len(got.Sources) != 2 || !strings.Contains(got.Answer, "codice di uscita 2") || !strings.Contains(got.Answer, limit.Error()) {
			t.Fatal(got, err)
		}
	}
	if _, err := chatLanguage("it").limitReply(r, deniedRead); err != deniedRead {
		t.Fatal("masked permission error")
	}
	if _, err := chatLanguage("it").limitReply(chatReply{}, modelLimit); err != modelLimit {
		t.Fatal("no actions completed")
	}
}

func TestModelConcludesAtToolLimit(t *testing.T) {
	db := testdb.Open(t)
	if _, err := db.Exec("INSERT INTO users(username,password_hash) VALUES('admin','unused')"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PILOT_AI_MAX_CALLS", "1")
	t.Setenv("PILOT_AI_OUTPUT_TOKENS", "1500")
	t.Setenv("PILOT_AI_RETRIES", "1")
	for _, incomplete := range []bool{false, true} {
		rounds := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				Tools        []object
				Input        []object
				Instructions string
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				return
			}
			rounds++
			if rounds == 1 {
				if len(body.Tools) == 0 {
					t.Error("missing tools")
				}
				fmt.Fprint(w, `{"status":"completed","output":[{"type":"function_call","name":"host_status","call_id":"c","arguments":"{\"resource\":\"1\"}"}]}`)
				return
			}
			if rounds > 3 || len(body.Tools) != 0 || !strings.Contains(body.Instructions, "Concludi ora") || body.Input[len(body.Input)-1]["type"] != "function_call_output" {
				t.Error("missing final summary turn")
			}
			if incomplete {
				fmt.Fprint(w, `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}`)
				return
			}
			fmt.Fprint(w, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"Controllo concluso"}]}]}`)
		}))
		o := observer{api: api{db: db}}
		got, err := chatLanguage("it").limitReply(o.complete(context.Background(), principal{client: "chat", user: 1, allow: grants{"hosts:read": {"1"}}}, "host", nil, modelClient{provider: "openai", model: "test", endpoint: srv.URL, client: srv.Client(), remaining: 100000}))
		srv.Close()
		if err != nil || (incomplete && rounds != 3) || (!incomplete && rounds != 2) || len(got.Sources) != 1 || incomplete && !strings.Contains(got.Answer, "1500 token") || !incomplete && got.Answer != "Controllo concluso" {
			t.Fatal(got, err, rounds)
		}
	}
}
