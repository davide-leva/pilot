package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	instance "pilot/internal/settings"

	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

type chatTurn struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}
type consoleReceipt struct {
	Host     string `json:"host"`
	Account  string `json:"account"`
	ExitCode int32  `json:"exit_code"`
}
type source struct {
	publicationReceipt string          // verified in this turn, never inherited from history
	Automatic          bool            `json:"automatic,omitempty"`
	Console            *consoleReceipt `json:"console,omitempty"`
	Recovery           string          `json:"recovery,omitempty"`
	Plan               string          `json:"plan_id,omitempty"`
	Tool               string          `json:"tool"`
	Link               string          `json:"link"`
	At                 time.Time       `json:"at"`
	Stale              bool            `json:"stale"`
	Partial            bool            `json:"partial"`
	Missing            bool            `json:"missing"`
}
type chatReply struct {
	partial      bool
	Title        string        `json:"title,omitempty"`
	Permission   *accessReview `json:"permission,omitempty"`
	Conversation string        `json:"conversation_id"`
	Answer       string        `json:"answer"`
	Sources      []source      `json:"sources"`
	Model        string        `json:"model"`
}

func (r *chatReply) cite(obs observation) {
	s := source{Tool: obs.Tool, Link: obs.Link, At: obs.Read, Partial: obs.Partial, Missing: len(obs.Items) == 0}
	if obs.Tool == "host_console" && len(obs.Items) == 1 {
		item := obs.Items[0]
		host, _ := item["resource"].(string)
		account, _ := item["account"].(string)
		if code, ok := item["exit_code"].(int32); ok {
			s.Console = &consoleReceipt{Host: host, Account: account, ExitCode: code}
			s.Partial, _ = item["truncated"].(bool)
		}
	}
	if strings.HasSuffix(obs.Tool, "_plan") && len(obs.Items) == 1 && obs.Items[0]["state"] == "planned" {
		s.Plan, _ = obs.Items[0]["resource"].(string)
	}
	for _, item := range obs.Items {
		if item["stale"] == true {
			s.Stale = true
		}
		if stamp, ok := item["observed_at"].(string); ok {
			if t, e := time.Parse(time.RFC3339Nano, stamp); e == nil && t.Before(s.At) {
				s.At = t
			}
		}
	}
	r.Sources = append(r.Sources, s)
}

var sensitiveInput = regexp.MustCompile(`(?i)(password|passphrase|authorization|api[_ -]?key|token|secret|chiave privata)\s*[:=]\s*\S|bearer\s+\S+|-----BEGIN .*PRIVATE KEY|://[^/\s]+:[^/\s]+@|\bsk-[a-zA-Z0-9_-]{16,}`)

func numberEnv(name string, fallback, max int) int {
	n, e := strconv.Atoi(instance.Get(name))
	if e != nil || n < 1 || n > max {
		return fallback
	}
	return n
}
func (o observer) chatRoutes(r chi.Router) {

	protect := func(fn func(http.ResponseWriter, *http.Request, principal)) http.HandlerFunc {
		return o.authorized(func(w http.ResponseWriter, r *http.Request) {
			user := r.Context().Value(userKey{}).(int64)
			var admin bool
			if o.db.QueryRowContext(r.Context(), "SELECT username='admin' FROM users WHERE id=$1", user).Scan(&admin) != nil || !admin {
				fail(w, 403, "Accesso riservato all’amministratore.")
				return
			}
			g := adminGrants()
			if copilotEnabled() && o.engine != nil {
				for _, t := range planTools {
					g[t.scope] = []string{"*"}
				}
			}
			fn(w, r, principal{lang: selectChatLanguage(r.Header.Get("X-Pilot-Language")), user: user, view: r.Header.Get("X-Pilot-Chat"), session: sessionDigest(r), client: "chat", allow: g, model: "guided"})
		})
	}
	r.Post("/assistant/mentions", protect(o.mentions))
	r.Post("/assistant/tools", protect(func(w http.ResponseWriter, r *http.Request, p principal) {
		var in struct {
			Mode         string `json:"mode"`
			Conversation string `json:"conversation_id"`
		}
		if !bodyJSON(w, r, &in) {
			fail(w, 400, "Richiesta non valida")
			return
		}
		p.conversation = in.Conversation
		switch in.Mode {
		case "full":
			if g := o.consoles.lookup(p); g != nil && !g.detached.Load() && g.valid(p) {
				p.terminal = g
				p.allow["console:session"] = []string{"*"}
			}
		case "copilot":
		default:
			p.readOnly()
		}
		tools := []object{}
		for _, tool := range p.tools() {
			tools = append(tools, object{"name": tool.name, "description": p.lang.toolDescription(tool)})
		}
		json.NewEncoder(w).Encode(object{"tools": tools})
	}))
	r.Get("/assistant/conversations/{id}/plans", protect(o.planStream))
	r.Post("/assistant/conversations/{id}/console", protect(o.consoleAccess))
	r.Get("/assistant/conversations", protect(func(w http.ResponseWriter, r *http.Request, p principal) {
		var data []byte
		err := o.db.QueryRowContext(r.Context(), `SELECT coalesce(json_agg(c),'[]') FROM (SELECT id,title,updated_at,archived FROM conversations WHERE owner_id=$1 AND updated_at>now()-$2::int*interval '1 day' ORDER BY updated_at DESC)c`, p.user, retention()).Scan(&data)
		if err != nil {
			unavailable(w)
			return
		}
		w.Write(data)
	}))
	r.Put("/assistant/conversations/{id}", protect(o.changeConversation))
	r.Delete("/assistant/conversations/{id}", protect(o.changeConversation))
	r.Get("/assistant/conversations/{id}", protect(func(w http.ResponseWriter, r *http.Request, p principal) {
		var data []byte
		err := o.db.QueryRowContext(r.Context(), `SELECT (SELECT coalesce(json_agg(t ORDER BY t.id),'[]') FROM (SELECT id,question,answer,model,sources,usage,created_at FROM assistant_turns WHERE conversation_id=c.id ORDER BY id DESC LIMIT 50)t) FROM conversations c WHERE c.id::text=$1 AND c.owner_id=$2 AND c.updated_at>now()-$3::int*interval '1 day'`, chi.URLParam(r, "id"), p.user, retention()).Scan(&data)
		if err != nil {
			fail(w, 404, "Conversazione non disponibile.")
			return
		}
		w.Write(data)
	}))
	o.taskRoutes(r, protect)
}
func (p principal) readOnly() {
	for _, t := range planTools {
		delete(p.allow, t.scope)
	}
}
func retention() int { return numberEnv("PILOT_AI_RETENTION_DAYS", 30, 3650) }
func (o observer) message(ctx context.Context, p principal, in chatInput) (chatReply, int, string) {
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		return chatReply{}, 503, "Database non disponibile"
	}
	defer tx.Rollback()
	var count int
	var currentTitle string
	if in.Conversation == "" {
		err = tx.QueryRowContext(ctx, "INSERT INTO conversations(owner_id,title) VALUES($1,'Nuova chat') RETURNING id", p.user).Scan(&p.conversation)
	} else {
		err = tx.QueryRowContext(ctx, "SELECT id,title,(SELECT count(*) FROM assistant_turns WHERE conversation_id=c.id) FROM conversations c WHERE NOT archived AND id::text=$1 AND owner_id=$2 AND updated_at>now()-$3::int*interval '1 day' FOR UPDATE NOWAIT", in.Conversation, p.user, retention()).Scan(&p.conversation, &currentTitle, &count)
	}
	if err != nil {
		return chatReply{}, 409, "Conversazione inesistente o già in uso."
	}
	var raw []byte
	var history []chatTurn
	if tx.QueryRowContext(ctx, `SELECT coalesce(json_agg(t ORDER BY t.id),'[]') FROM (SELECT id,question,answer FROM assistant_turns WHERE conversation_id=$1 ORDER BY id DESC LIMIT $2)t`, p.conversation, numberEnv("PILOT_AI_HISTORY", 50, 100)).Scan(&raw) != nil || json.Unmarshal(raw, &history) != nil {
		return chatReply{}, 503, "Database non disponibile"
	}
	if in.Mode == "full" {
		p.terminal = o.consoles.lookup(p)
		if p.terminal == nil || p.terminal.detached.Load() || !p.terminal.valid(p) {
			return chatReply{}, 403, "Full Access scaduto. Conferma di nuovo per usare la console."
		}
		stop := context.AfterFunc(p.terminal.ctx, currentTask(ctx).cancel)
		defer stop()
		if in.Background && in.Async {
			p.terminal.background.Store(true)
			defer func() {
				p.terminal.background.Store(false)
				if p.terminal.detached.Load() || ctx.Err() != nil {
					p.terminal.close("expired")
				}
			}()
		}
		p.allow["console:session"] = []string{"*"}
	} else {
		if g := o.consoles.lookup(p); g != nil {
			g.close("revoked")
		}
		if in.Mode != "copilot" {
			p.model = "observer"
			p.readOnly()
		}
	}
	prompt, problem := o.resolveMentions(ctx, &p, in.Message)
	if problem != "" {
		return chatReply{}, 400, problem
	}
	p.titleReview = scheduledTitle(count, currentTitle, history, in.Message)
	reply, err := o.respond(ctx, p, prompt, trimChatHistory(history))
	if err != nil {
		return chatReply{}, 503, err.Error()
	}
	if reply.Answer == "" || sensitiveInput.MatchString(reply.Answer) {
		return chatReply{}, 422, "La risposta non può essere mostrata in sicurezza."
	}
	if reply.Title == "" {
		reply.Title = currentTitle
		if count == 0 {
			fallback := []rune(strings.Join(strings.Fields(in.Message), " "))
			reply.Title = cleanChatTitle(string(fallback[:min(80, len(fallback))]))
			if strings.HasPrefix(strings.TrimSpace(in.Message), "/console") {
				reply.Title = p.lang.text("Host console")
			}
			if reply.Title == "" {
				reply.Title = p.lang.text("New chat")
			}
		}
	}
	reply.Conversation = p.conversation
	refs, _ := json.Marshal(reply.Sources)
	var usage []byte
	if task := currentTask(ctx); task != nil {
		task.Lock()
		task.finishAction("done")
		task.Unlock()
		s := task.snapshot()
		usage, _ = json.Marshal(object{"started_at": s.Started, "actions": s.Actions, "calls": s.Calls, "retries": s.Retries, "tokens": s.Tokens, "input_tokens": s.InputTokens, "output_tokens": s.OutputTokens, "cached_tokens": s.CachedTokens, "model_rounds": s.ModelRounds, "microcents": s.Microcents})
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO assistant_turns(conversation_id,question,answer,model,sources,usage) VALUES($1,$2,$3,$4,$5,$6)", p.conversation, in.Message, reply.Answer, reply.Model, refs, usage)
	if err == nil {
		_, err = tx.ExecContext(ctx, "UPDATE conversations SET updated_at=clock_timestamp(),title=$2 WHERE id=$1", p.conversation, reply.Title)
	}
	if err != nil || tx.Commit() != nil {
		return chatReply{}, 503, "Database non disponibile"
	}
	return reply, 200, ""
}
func (o observer) respond(ctx context.Context, p principal, q string, history []chatTurn) (chatReply, error) {
	r := chatReply{Model: "guided", Sources: []source{}}
	parts := strings.Fields(q)
	if len(parts) > 0 && p.client == "chat" {
		// Preserve commands from existing chat histories.
		switch parts[0] {
		case "/strumenti":
			parts[0] = "/tools"
		case "/diagnosi":
			parts[0] = "/diagnose"
		case "/ripristina":
			parts[0] = "/recover"
		case "/esito", "/result":
			parts[0] = "/outcome"
		}
		if parts[0] == "/tools" {
			filter := strings.ToLower(strings.Join(parts[1:], " "))
			var lines []string
			for _, tool := range p.tools() {
				description := p.lang.toolDescription(tool)
				if strings.Contains(strings.ToLower(tool.name+" "+description), filter) {
					lines = append(lines, "- `"+tool.name+"` · "+description)
				}
			}
			r.Answer = fmt.Sprintf(p.lang.text("**Available tools in this mode · %d**\n\n%s"), len(lines), strings.Join(lines, "\n"))
			if len(lines) == 0 {
				r.Answer = p.lang.text("No matches. Use `/tools` to see all available tools.")
			}
			return r, nil
		}
		if parts[0] == "/stack" && len(parts) != 4 {
			r.Answer = p.lang.text("Use `/stack HOST_ID start|stop|restart STACK_NAME`.")
			return r, nil
		}
		if parts[0] == "/console" {
			if !copilotEnabled() || o.consoles == nil {
				r.Answer = p.lang.text("The AI console is unavailable.")
				return r, nil
			}
			if !p.terminal.matches(p) {
				return p.lang.askPermission(r, "full", p.lang.text("The console can run commands on all enabled hosts.")), nil
			}
			if len(parts) < 3 {
				r.Answer = p.lang.text("Full Access is active. Describe the task or use `/console HOST_ID command`.")
				return r, nil
			}
			args, _ := json.Marshal(object{"resource": parts[1], "command": strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(q), "/console")), parts[1]))})
			obs, err := o.read(ctx, p, "host_console", args)
			if err != nil {
				return r, err
			}
			r.cite(obs)
			r.Answer = fmt.Sprintf(p.lang.text("Host #%s · exit code %v\n\n```text\n%s\n```"), parts[1], obs.Items[0]["exit_code"], obs.Items[0]["output"])
			return r, nil
		}
		if (parts[0] == "/stack" || parts[0] == "/recover") && !p.allow.permits("docker:plan", "") && copilotEnabled() && o.engine != nil {
			return p.lang.askPermission(r, "copilot", p.lang.text("I can prepare a plan for you to review before applying any changes.")), nil
		}
	}
	if len(parts) > 0 && (parts[0] == "/diagnose" || parts[0] == "/recover") {
		return o.serviceQuestion(ctx, p, parts)
	}
	if len(parts) == 1 && parts[0] == "/outcome" {
		f, err := o.lastOutcome(ctx, p)
		if err == sql.ErrNoRows {
			r.Answer = p.lang.text("No operations have finished in this conversation. Check the plan cards for work in progress.")
			return r, nil
		}
		if err != nil {
			return r, missingRead
		}
		r.Answer = f.text(p.lang)
		return r, nil
	}
	if f := strings.Fields(q); len(f) == 4 && f[0] == "/stack" && p.allow.permits("docker:plan", f[1]) {
		args, _ := json.Marshal(object{"resource": f[1], "action": "docker." + f[2], "container": "", "stack": f[3]})
		obs, err := o.read(ctx, p, "stack_plan", args)
		if err != nil {
			return r, err
		}
		r.cite(obs)
		r.Answer = p.lang.text("Review the target and confirm here in the chat.")
		o.finishProposal(ctx, p, &r)
		return r, nil
	}
	if provider := instance.Get("PILOT_AI_PROVIDER"); provider != "" && provider != "guided" {
		return o.modelReply(ctx, p, q, history, provider)
	}
	obs, err := o.guidedRead(ctx, p, q)
	if err != nil {
		return r, err
	}
	r.cite(obs)
	name := obs.Tool
	var lines []string
	for _, item := range obs.Items {
		label := fmt.Sprint(item["resource"])
		if item["name"] != nil {
			label = fmt.Sprint(item["name"])
		}
		var detail string
		switch name {
		case "host_status":
			detail = p.lang.text("The agent has not checked in recently.")
			if item["online"] == true {
				detail = p.lang.text("The agent is online.")
			}
		case "network_status":
			detail = p.lang.text("No address detected")
			if addr, ok := item["address"].(string); ok {
				detail = addr
			}
			if networks, ok := item["interfaces"].([]any); ok {
				for _, n := range networks {
					if network, ok := n.(map[string]any); ok && network["up"] == true {
						detail += fmt.Sprintf(p.lang.text(" · %v active"), network["name"])
					}
				}
			}
		case "project_status":
			detail = p.lang.text("No healthy release recorded")
			if last, ok := item["healthy"].(map[string]any); ok {
				detail = fmt.Sprintf(p.lang.text("The latest healthy release is #%v, verified on %s."), last["run"], p.lang.chatDate(last["at"]))
			}
			if item["deployment"] != nil {
				detail += p.lang.text(" Latest deployment status: ") + p.lang.stateLabel(item["deployment"]) + "."
			}
		case "docker_status":
			detail = fmt.Sprintf("%v · %v", item["container"], item["state"])
			if item["update_available"] == true && item["update_stale"] != true {
				detail += p.lang.text(" · update available")
			}
		case "certificate_status":
			detail = p.lang.text("The certificate expires on ") + p.lang.chatDate(item["expires_at"]) + "."
		case "operation_status":
			detail = fmt.Sprintf("%v · %v", item["action"], item["state"])
		case "service_diagnose":
			detail = p.lang.serviceSummary(item)
			for _, check := range []struct{ tool, label string }{{"dns_status", "DNS"}, {"proxy_status", "proxy"}, {"certificate_status", p.lang.text("certificate")}} {
				switch v := item[check.tool].(type) {
				case string:
					if v == "scope_required" {
						detail += p.lang.text(" · missing permission for ") + check.label
					}
				case []map[string]any:
					for _, fact := range v {
						if fact["aligned"] == false {
							detail += " · " + check.label + p.lang.text(" needs reconciliation")
						}
						if fact["enabled"] == false {
							detail += p.lang.text(" · proxy disabled")
						}
					}
				}
			}
			if item["status"] == "down" || item["status"] == "error" {
				detail += p.lang.text(". Check the container and the proxy target.")
			}
		default:
			detail = p.lang.text("comparison unavailable")
			if item["aligned"] == true {
				detail = p.lang.text("configuration matches")
			} else if item["aligned"] == false {
				detail = p.lang.text("configuration differs from expected settings")
			}
		}
		if item["stale"] == true {
			detail += p.lang.text(" · stale data")
		}
		lines = append(lines, label+" · "+detail)
	}
	if len(lines) == 0 {
		lines = append(lines, p.lang.text("I found no data for this check."))
	}
	for _, verb := range []string{"riavvia", "spegni", "arresta", "avvia ", "esegui", "correggi", "ripristina", "console", "risolvi", "restart", "shut down", "stop ", "start ", "run ", "fix ", "recover", "restore"} {
		if strings.Contains(strings.ToLower(q), verb) {
			if !p.terminal.matches(p) && copilotEnabled() && verb == "console" && o.consoles != nil {
				return p.lang.askPermission(r, "full", p.lang.text("Shell access requires Full Access.")), nil
			}
			if !p.allow.permits("docker:plan", "") && copilotEnabled() && o.engine != nil {
				return p.lang.askPermission(r, "copilot", p.lang.text("Preparing changes requires Operations permission.")), nil
			}
			lines = append(lines, p.lang.text("In guided mode, use /stack or /recover to prepare a plan."))
			break
		}
	}
	r.Answer = strings.Join(lines, "\n")
	return r, nil
}
func (l chatLanguage) chatDate(v any) string {
	t, err := time.Parse(time.RFC3339Nano, fmt.Sprint(v))
	if err != nil {
		return l.text("date unavailable")
	}
	return t.UTC().Format(l.text("02 Jan 2006 at 15:04 UTC"))
}
func (l chatLanguage) stateLabel(value any) string {
	label := fmt.Sprint(value)
	if text, ok := map[string]string{"degraded": l.text("degraded"), "healthy": l.text("verified"), "rolled_back": l.text("restored"), "manual": l.text("manual verification required"), "blocked": l.text("blocked"), "running": l.text("in progress"), "queued": l.text("queued"), "up": l.text("reachable"), "down": l.text("unreachable"), "maintenance": l.text("under maintenance"), "error": l.text("error"), "unknown": l.text("unknown status")}[label]; ok {
		return text
	}
	return label
}
func (o observer) guidedRead(ctx context.Context, p principal, q string) (observation, error) {
	text := strings.ToLower(q)
	name := "host_status"
	for _, rule := range [][]string{{"service_diagnose", "degradat", "irraggiungib", "non raggiungib", "non risponde", "non funziona", "degraded", "unreachable", "not responding", "not working"}, {"project_status", "deploy", "release", "build", "progett", "studio", "project"}, {"certificate_status", "certificat", "tls"}, {"docker_status", "docker", "container", "aggiornament", "update"}, {"network_status", "rete", "interfac", "porte", "network", "port"}, {"dns_status", "dns"}, {"proxy_status", "proxy"}, {"service_diagnose", "servizi", "service", "offline", "raggiungib"}, {"operation_status", "job", "operazion", "operation"}} {
		found := false
		for _, word := range rule[1:] {
			if strings.Contains(text, word) {
				name = rule[0]
				found = true
				break
			}
		}
		if found {
			break
		}
	}
	if len(p.mentions) == 1 {
		m := p.mentions[0]
		if tool := map[string]string{"service": "service_diagnose", "host": "host_status", "container": "docker_status", "stack": "docker_status", "project": "project_status", "dns": "dns_status", "proxy": "proxy_status", "cert": "certificate_status"}[m.Kind]; tool != "" {
			args, _ := json.Marshal(object{"resource": m.Resource})
			obs, err := o.read(ctx, p, tool, args)
			if m.Kind == "container" || m.Kind == "stack" {
				selected := []object{}
				for _, item := range obs.Items {
					if m.Kind == "container" && item["container_id"] == m.ID || m.Kind == "stack" && item["stack"] == m.ID {
						selected = append(selected, item)
					}
				}
				obs.Items = selected
			}
			return obs, err
		}
	}
	obs, err := o.read(ctx, p, name, json.RawMessage(`{"resource":""}`))
	if err == nil {
		var selected []map[string]any
		for _, item := range obs.Items {
			for _, field := range []string{"name", "container", "domain", "resource"} {
				label, _ := item[field].(string)
				if len(label) > 2 && strings.Contains(text, strings.ToLower(label)) {
					selected = append(selected, item)
					break
				}
			}
		}
		if len(selected) > 0 {
			obs.Items = selected
		}
	}
	return obs, err
}
func PurgeChats(ctx context.Context, db *sql.DB) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		db.ExecContext(ctx, "DELETE FROM conversations WHERE updated_at<now()-$1::int*interval '1 day'", retention())
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (o observer) changeConversation(w http.ResponseWriter, r *http.Request, p principal) {
	var in struct {
		Archived *bool `json:"archived"`
	}
	if r.Method == http.MethodPut && (!bodyJSON(w, r, &in) || in.Archived == nil) {
		fail(w, 400, "Stato della chat non valido.")
		return
	}
	ctx := r.Context()
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	id := chi.URLParam(r, "id")
	var archived bool
	err = tx.QueryRowContext(ctx, `SELECT archived FROM conversations WHERE id::text=$1 AND owner_id=$2 AND updated_at>now()-$3::int*interval '1 day' FOR UPDATE NOWAIT`, id, p.user, retention()).Scan(&archived)
	if err == sql.ErrNoRows {
		fail(w, 404, "Conversazione non disponibile.")
		return
	}
	if err != nil {
		fail(w, 409, "Conversazione in uso. Riprova tra poco.")
		return
	}
	if in.Archived == nil {
		_, err = tx.ExecContext(ctx, "DELETE FROM conversations WHERE id=$1", id)
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE conversations SET archived=$2 WHERE id=$1", id, *in.Archived)
	}
	if err != nil || tx.Commit() != nil {
		unavailable(w)
		return
	}
	if c := o.consoles; c != nil && (in.Archived == nil || *in.Archived) {
		c.Lock()
		g := c.active[id]
		c.Unlock()
		if g != nil && g.user == p.user {
			g.close("revoked")
		}
	}
	json.NewEncoder(w).Encode(object{"id": id, "archived": in.Archived})
}
