package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pilot/internal/operations"
	"pilot/internal/testdb"
)

func TestCodeModeSandbox(t *testing.T) {
	catalog := []object{{"name": "sample"}}
	calls := 0
	for _, test := range []struct{ name, code, want string }{
		{"search", "() => tools.map(t=>t.name)", `["sample"]`},
		{"execute", "async () => (await pilot.sample({resource:''})).items[0].name", `"ok"`},
		{"execute", "() => [typeof fetch,typeof process,typeof require,typeof tools]", `["undefined","undefined","undefined","undefined"]`},
		{"search", "() => typeof pilot", `"undefined"`},
		{"execute", "() => {while(true){}}", "error"},
		{"execute", "() => 'x'.repeat(40000)", "exceeds"},
	} {
		args, _ := json.Marshal(object{"code": test.code})
		out, _, err := runCode(t.Context(), modelCall{name: test.name, args: args}, catalog, func(c modelCall) (observation, bool, error) {
			calls++
			return observation{Items: []object{{"name": "ok"}}}, false, nil
		})
		if err != nil || !strings.Contains(string(out), test.want) {
			t.Errorf("%s: %s %v", test.code, out, err)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}

func TestCodeModeBoundary(t *testing.T) {
	catalog := []object{{"name": "sample"}}
	for _, tc := range []struct {
		code  string
		calls int
		stop  bool
		err   error
	}{
		{"() => pilot.hidden({})", 0, false, deniedRead},
		{"async () => {try {pilot.sample({})} catch {} return pilot.sample({})}", 1, true, nil},
		{"async () => {try {pilot.sample({})} catch {} return pilot.sample({})}", 1, false, toolLimit},
		{"async () => Promise.all([pilot.sample({}),pilot.sample({})])", 2, false, nil},
	} {
		args, _ := json.Marshal(object{"code": tc.code})
		calls := 0
		out, stop, err := runCode(t.Context(), modelCall{name: "execute", args: args}, catalog, func(c modelCall) (observation, bool, error) {
			calls++
			return observation{Tool: c.name}, tc.stop, tc.err
		})
		if calls != tc.calls || stop != tc.stop || err != tc.err || calls == 2 && !strings.HasPrefix(string(out), "[") {
			t.Errorf("%s calls=%d stop=%v err=%v result=%s", tc.code, calls, stop, err, out)
		}
	}
}

func TestCodeModeProviders(t *testing.T) {
	t.Setenv("PILOT_AI_MODE", "copilot")
	for _, provider := range []string{"openai", "ollama"} {
		t.Run(provider, func(t *testing.T) {
			o := observer{engine: &operations.Engine{}}
			p := principal{client: "chat", conversation: "test", allow: adminGrants()}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/show" {
					io.WriteString(w, `{"capabilities":["tools"]}`)
					return
				}
				var body struct {
					Tools []struct {
						Name     string
						Function struct{ Name string }
					}
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				var names []string
				for _, tool := range body.Tools {
					names = append(names, tool.Name+tool.Function.Name)
				}
				if strings.Join(names, ",") != "search,execute" {
					t.Error(names)
				}
				args := object{"code": `async () => pilot.request_permission({level:"copilot",reason:"Prepara il piano"})`}
				if provider == "openai" {
					raw, _ := json.Marshal(args)
					json.NewEncoder(w).Encode(object{"status": "completed", "output": []object{{"type": "function_call", "name": "execute", "call_id": "c", "arguments": string(raw)}}})
				} else {
					json.NewEncoder(w).Encode(object{"message": object{"tool_calls": []object{{"function": object{"name": "execute", "arguments": args}}}}})
				}
			}))
			defer srv.Close()
			m := modelClient{codeMode: true, provider: provider, endpoint: srv.URL, model: "test", client: srv.Client(), remaining: 100000}
			r, err := o.complete(t.Context(), p, "test", nil, m)
			if err != nil || r.Permission == nil || r.Permission.Level != "copilot" {
				t.Fatal(err, r)
			}
		})
	}
}

func TestCodeModeNestedBudget(t *testing.T) {
	db := testdb.Open(t)
	_, err := db.Exec("INSERT INTO users(username,password_hash) VALUES('admin','unused')")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PILOT_AI_MAX_CALLS", "1")
	p := principal{user: 1, client: "chat", allow: grants{"hosts:read": {"1"}}}
	o := observer{api: api{db: db}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		args, _ := json.Marshal(object{"code": `async () => {await pilot.host_status({resource:"1"});return pilot.host_status({resource:"1"})}`})
		json.NewEncoder(w).Encode(object{"status": "completed", "output": []object{{"type": "function_call", "name": "execute", "call_id": "c", "arguments": string(args)}}})
	}))
	defer srv.Close()
	m := modelClient{codeMode: true, provider: "openai", endpoint: srv.URL, model: "test", client: srv.Client(), remaining: 100000}
	reply, err := o.complete(t.Context(), p, "test", nil, m)
	var n int
	if e := db.QueryRow("SELECT count(*) FROM observer_audit WHERE tool='host_status'").Scan(&n); e != nil || n != 1 || err != toolLimit || len(reply.Sources) != 1 {
		t.Fatal(e, n, err, reply)
	}
}

func TestCodeModeSignatures(t *testing.T) {
	p := principal{allow: grants{"hosts:read": {"1"}}}
	var catalog []object
	for _, tool := range p.tools() {
		catalog = append(catalog, object{"name": tool.name, "parameters": tool.schema()})
	}
	s := codeInstructions(catalog)
	if !strings.Contains(s, "host_status") || strings.Contains(s, "plan.") || strings.Contains(s, "docker_status") {
		t.Fatal(s)
	}
}

func TestCodeModePlanSelection(t *testing.T) {
	catalog := []object{{"name": "host_status"}, {"name": "docker_status"}, {"name": "stack_plan"}, {"name": "host_check_plan"}}
	for _, tc := range []struct{ name, expr, expected string }{
		{"refresh", "plan.refresh(7)", "host_check_plan"},
		{"restart", `plan.stack("restart","oak","api")`, "stack_plan"},
		{"rank", `plan.stack("start",{max:"running"},{state:"stopped"})`, "stack_plan"},
		{"tie", `plan.stack("start",{max:"running"},{state:"stopped"})`, ""},
		{"duplicate", `plan.stack("restart","oak","api")`, ""},
		{"ambiguous", `plan.stack("start","oak",{state:"stopped"})`, ""},
		{"partial", `plan.stack("start","oak","jobs")`, ""},
		{"stale", `plan.stack("start","oak","jobs")`, ""},
		{"offline", `plan.refresh("oak")`, ""},
		{"mixed", `plan.stack("restart","oak","api")`, ""},
		{"wrongState", `plan.stack("stop","oak","jobs")`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args, _ := json.Marshal(object{"code": "()=>" + tc.expr})
			var write string
			out, stop, err := runCode(t.Context(), modelCall{name: "execute", args: args}, catalog, func(c modelCall) (observation, bool, error) {
				var a map[string]string
				if json.Unmarshal(c.args, &a) != nil {
					return observation{}, true, badRead
				}
				switch c.name {
				case "host_status":
					items := []object{{"name": "oak", "online": tc.name != "offline", "resource": "7", "stale": false}}
					if a["resource"] == "" {
						other := "pine"
						if tc.name == "duplicate" {
							other = "oak"
						}
						items = append(items, object{"name": other, "online": true, "resource": "9", "stale": false})
					}
					return observation{Items: items}, false, nil
				case "docker_status":
					items := []object{{"resource": "7", "stack": "api", "container_id": "a", "state": "running", "stale": false}, {"resource": "7", "stack": "jobs", "container_id": "b", "state": "exited", "stale": tc.name == "stale"}}
					switch tc.name {
					case "ambiguous", "mixed":
						name := "another"
						if tc.name == "mixed" {
							name = "api"
						}
						items = append(items, object{"resource": "7", "stack": name, "container_id": "c", "state": "exited", "stale": false})
					case "rank", "tie":
						state := "exited"
						if tc.name == "tie" {
							state = "running"
						}
						items = append(items, object{"resource": "9", "stack": "api", "container_id": "d", "state": state, "stale": false})
					}
					return observation{Items: items, Partial: tc.name == "partial"}, false, nil
				default:
					write = c.name
					if a["resource"] != "7" || tc.name == "rank" && (a["stack"] != "jobs" || a["action"] != "docker.start") || tc.name == "restart" && (a["stack"] != "api" || a["action"] != "docker.restart") {
						t.Errorf("wrong target %v", a)
					}
					return observation{}, true, nil
				}
			})
			if err != nil || write != tc.expected || stop != (write != "") || write == "" && !strings.Contains(string(out), "blocked") {
				t.Fatal(write, stop, err, string(out))
			}
		})
	}
}
