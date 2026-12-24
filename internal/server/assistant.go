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
	Console  *consoleReceipt `json:"console,omitempty"`
	Recovery string          `json:"recovery,omitempty"`
	Plan     string          `json:"plan_id,omitempty"`
	Tool     string          `json:"tool"`
	Link     string          `json:"link"`
	At       time.Time       `json:"at"`
	Stale    bool            `json:"stale"`
	Partial  bool            `json:"partial"`
	Missing  bool            `json:"missing"`
}
type chatReply struct {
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
	slots := make(chan struct{}, 4)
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
			fn(w, r, principal{user: user, view: r.Header.Get("X-Pilot-Chat"), session: sessionDigest(r), client: "chat", allow: g, model: "guided"})
		})
	}
	r.Get("/assistant/conversations/{id}/plans", protect(o.planStream))
	r.Post("/assistant/conversations/{id}/console", protect(o.consoleAccess))
	r.Get("/assistant/conversations", protect(func(w http.ResponseWriter, r *http.Request, p principal) {
		var data []byte
		err := o.db.QueryRowContext(r.Context(), `SELECT coalesce(json_agg(c),'[]') FROM (SELECT id,title,updated_at FROM conversations WHERE owner_id=$1 AND updated_at>now()-$2::int*interval '1 day' ORDER BY updated_at DESC LIMIT 50)c`, p.user, retention()).Scan(&data)
		if err != nil {
			unavailable(w)
			return
		}
		w.Write(data)
	}))
	r.Get("/assistant/conversations/{id}", protect(func(w http.ResponseWriter, r *http.Request, p principal) {
		var data []byte
		err := o.db.QueryRowContext(r.Context(), `SELECT (SELECT coalesce(json_agg(t ORDER BY t.id),'[]') FROM (SELECT id,question,answer,model,sources,created_at FROM assistant_turns WHERE conversation_id=c.id ORDER BY id DESC LIMIT 40)t) FROM conversations c WHERE c.id::text=$1 AND c.owner_id=$2 AND c.updated_at>now()-$3::int*interval '1 day'`, chi.URLParam(r, "id"), p.user, retention()).Scan(&data)
		if err != nil {
			fail(w, 404, "Conversazione non disponibile.")
			return
		}
		w.Write(data)
	}))
	r.Post("/assistant/messages", protect(func(w http.ResponseWriter, r *http.Request, p principal) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			fail(w, 429, "Assistente occupato. Riprova tra poco.")
			return
		}
		o.message(w, r, p)
	}))
}
func retention() int { return numberEnv("PILOT_AI_RETENTION_DAYS", 30, 3650) }
func (o observer) message(w http.ResponseWriter, r *http.Request, p principal) {
	var in struct {
		Mode         string
		Message      string
		Conversation string `json:"conversation_id"`
		History      json.RawMessage
	}
	if !bodyJSON(w, r, &in) || in.Mode != "" && in.Mode != "observer" && in.Mode != "copilot" && in.Mode != "full" || strings.TrimSpace(in.Message) == "" || len(in.Message) > 4000 || sensitiveInput.MatchString(in.Message) {
		fail(w, 400, "Scrivi una domanda breve senza credenziali.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(numberEnv("PILOT_AI_TIMEOUT_SECONDS", 40, 55))*time.Second)
	defer cancel()
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	if in.Conversation == "" {
		title := []rune(strings.TrimSpace(in.Message))
		err = tx.QueryRowContext(ctx, "INSERT INTO conversations(owner_id,title) VALUES($1,$2) RETURNING id", p.user, string(title[:min(len(title), 80)])).Scan(&p.conversation)
	} else {
		err = tx.QueryRowContext(ctx, "SELECT id FROM conversations WHERE id::text=$1 AND owner_id=$2 AND updated_at>now()-$3::int*interval '1 day' FOR UPDATE NOWAIT", in.Conversation, p.user, retention()).Scan(&p.conversation)
	}
	if err != nil {
		fail(w, 409, "Conversazione inesistente o già in uso.")
		return
	}
	var raw []byte
	var history []chatTurn
	if tx.QueryRowContext(ctx, `SELECT coalesce(json_agg(t ORDER BY t.id),'[]') FROM (SELECT id,question,answer FROM assistant_turns WHERE conversation_id=$1 ORDER BY id DESC LIMIT 3)t`, p.conversation).Scan(&raw) != nil || json.Unmarshal(raw, &history) != nil {
		unavailable(w)
		return
	}
	if in.Mode == "full" {
		p.terminal = o.consoles.lookup(p)
		if p.terminal == nil || !p.terminal.valid(p) {
			fail(w, 403, "Full Access scaduto. Conferma di nuovo per usare la console.")
			return
		}
		p.allow["console:session"] = []string{"*"}
	} else {
		if g := o.consoles.lookup(p); g != nil {
			g.close("revoked")
		}
		if in.Mode != "copilot" {
			p.model = "observer"
			for _, t := range planTools {
				delete(p.allow, t.scope)
			}
		}
	}
	reply, err := o.respond(ctx, p, in.Message, history)
	if err != nil {
		fail(w, 503, err.Error())
		return
	}
	if reply.Answer == "" || sensitiveInput.MatchString(reply.Answer) {
		fail(w, 422, "La risposta non può essere mostrata in sicurezza.")
		return
	}
	reply.Conversation = p.conversation
	refs, _ := json.Marshal(reply.Sources)
	_, err = tx.ExecContext(ctx, "INSERT INTO assistant_turns(conversation_id,question,answer,model,sources) VALUES($1,$2,$3,$4,$5)", p.conversation, in.Message, reply.Answer, reply.Model, refs)
	if err == nil {
		_, err = tx.ExecContext(ctx, "UPDATE conversations SET updated_at=clock_timestamp(),title=CASE WHEN title='Nuova chat' THEN left($2,80) ELSE title END WHERE id=$1", p.conversation, in.Message)
	}
	if err != nil || tx.Commit() != nil {
		unavailable(w)
		return
	}
	json.NewEncoder(w).Encode(reply)
}
func (o observer) respond(ctx context.Context, p principal, q string, history []chatTurn) (chatReply, error) {
	r := chatReply{Model: "guided", Sources: []source{}}
	parts := strings.Fields(q)
	if len(parts) > 0 && p.client == "chat" {
		if parts[0] == "/console" {
			if !copilotEnabled() || o.consoles == nil {
				r.Answer = "La console AI non è disponibile."
				return r, nil
			}
			if !p.terminal.matches(p) {
				return askPermission(r, "full", "La console consente di eseguire comandi su tutti gli host abilitati."), nil
			}
			if len(parts) < 3 {
				r.Answer = "Full Access è attivo. Descrivi il compito oppure usa `/console ID_HOST comando`."
				return r, nil
			}
			args, _ := json.Marshal(object{"resource": parts[1], "command": strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(q), "/console")), parts[1]))})
			obs, err := o.read(ctx, p, "host_console", args)
			if err != nil {
				return r, err
			}
			r.cite(obs)
			r.Answer = fmt.Sprintf("Host #%s · codice %v\n\n```text\n%s\n```", parts[1], obs.Items[0]["exit_code"], obs.Items[0]["output"])
			return r, nil
		}
		if (parts[0] == "/stack" || parts[0] == "/ripristina") && !p.allow.permits("docker:plan", "") && copilotEnabled() && o.engine != nil {
			return askPermission(r, "copilot", "Posso preparare un piano da verificare prima di applicare modifiche."), nil
		}
	}
	if len(parts) > 0 && (parts[0] == "/diagnosi" || parts[0] == "/ripristina") {
		return o.serviceQuestion(ctx, p, parts)
	}
	if strings.TrimSpace(q) == "/esito" {
		f, err := o.lastOutcome(ctx, p)
		if err == sql.ErrNoRows {
			r.Answer = "Nessun intervento concluso in questa conversazione. Segui nella scheda i piani ancora in corso."
			return r, nil
		}
		if err != nil {
			return r, missingRead
		}
		r.Answer = f.text()
		return r, nil
	}
	if f := strings.Fields(q); len(f) == 4 && f[0] == "/stack" && p.allow.permits("docker:plan", f[1]) {
		args, _ := json.Marshal(object{"resource": f[1], "action": "docker." + f[2], "container": "", "stack": f[3]})
		obs, err := o.read(ctx, p, "stack_plan", args)
		if err != nil {
			return r, err
		}
		r.cite(obs)
		r.Answer = fmt.Sprintf("Ho preparato il piano **%s** per lo stack **%s**. Controlla i container e le possibili interruzioni con **Esamina piano** prima di confermare. Nessun comando è stato inviato.", obs.Items[0]["resource"], f[3])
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
			detail = "L’agent non ha inviato segnali recenti."
			if item["online"] == true {
				detail = "L’agent è online."
			}
		case "network_status":
			detail = "Nessun indirizzo rilevato"
			if addr, ok := item["address"].(string); ok {
				detail = addr
			}
			if networks, ok := item["interfaces"].([]any); ok {
				for _, n := range networks {
					if network, ok := n.(map[string]any); ok && network["up"] == true {
						detail += fmt.Sprintf(" · %v attiva", network["name"])
					}
				}
			}
		case "project_status":
			detail = "Nessuna release sana registrata"
			if last, ok := item["healthy"].(map[string]any); ok {
				detail = fmt.Sprintf("L’ultima release sana è la #%v, verificata il %s.", last["run"], chatDate(last["at"]))
			}
			if item["deployment"] != nil {
				detail += " Ultimo deploy " + stateLabel(item["deployment"]) + "."
			}
		case "docker_status":
			detail = fmt.Sprintf("%v · %v", item["container"], item["state"])
			if item["update_available"] == true && item["update_stale"] != true {
				detail += " · aggiornamento segnalato"
			}
		case "certificate_status":
			detail = "Il certificato scade il " + chatDate(item["expires_at"]) + "."
		case "operation_status":
			detail = fmt.Sprintf("%v · %v", item["action"], item["state"])
		case "service_diagnose":
			detail = stateLabel(item["status"])
			for _, check := range []struct{ tool, label string }{{"dns_status", "DNS"}, {"proxy_status", "proxy"}, {"certificate_status", "certificato"}} {
				switch v := item[check.tool].(type) {
				case string:
					if v == "scope_required" {
						detail += " · manca il permesso per " + check.label
					}
				case []map[string]any:
					for _, fact := range v {
						if fact["aligned"] == false {
							detail += " · " + check.label + " da riallineare"
						}
						if fact["enabled"] == false {
							detail += " · proxy disattivato"
						}
					}
				}
			}
			if item["status"] == "down" || item["status"] == "error" {
				detail += ". Controlla il container e la destinazione del proxy."
			}
		default:
			detail = "confronto non disponibile"
			if item["aligned"] == true {
				detail = "configurazione allineata"
			} else if item["aligned"] == false {
				detail = "configurazione diversa da quella prevista"
			}
		}
		if item["stale"] == true {
			detail += " · dato non aggiornato"
		}
		lines = append(lines, label+" · "+detail)
	}
	if len(lines) == 0 {
		lines = append(lines, "Non ho trovato dati disponibili per questa verifica.")
	}
	for _, verb := range []string{"riavvia", "spegni", "arresta", "avvia ", "esegui", "correggi", "ripristina", "console", "risolvi"} {
		if strings.Contains(strings.ToLower(q), verb) {
			if !p.terminal.matches(p) && copilotEnabled() && verb == "console" && o.consoles != nil {
				return askPermission(r, "full", "Per usare la shell serve Full Access."), nil
			}
			if !p.allow.permits("docker:plan", "") && copilotEnabled() && o.engine != nil {
				return askPermission(r, "copilot", "Per preparare modifiche serve il permesso Operazioni."), nil
			}
			lines = append(lines, "Con le risposte guidate usa /stack o /ripristina per preparare un piano.")
			break
		}
	}
	r.Answer = strings.Join(lines, "\n")
	return r, nil
}
func chatDate(v any) string {
	t, err := time.Parse(time.RFC3339Nano, fmt.Sprint(v))
	if err != nil {
		return "giorno non disponibile"
	}
	return t.UTC().Format("02/01/2006 alle 15:04 UTC")
}
func stateLabel(value any) string {
	label := fmt.Sprint(value)
	if text, ok := map[string]string{"healthy": "verificato", "rolled_back": "ripristinato", "manual": "da verificare manualmente", "blocked": "bloccato", "running": "in corso", "queued": "in coda", "up": "raggiungibile", "down": "non raggiungibile", "maintenance": "in manutenzione", "error": "in errore", "unknown": "stato sconosciuto"}[label]; ok {
		return text
	}
	return label
}
func (o observer) guidedRead(ctx context.Context, p principal, q string) (observation, error) {
	text := strings.ToLower(q)
	name := "host_status"
	for _, rule := range [][]string{{"service_diagnose", "irraggiungib", "non raggiungib", "non risponde", "non funziona"}, {"project_status", "deploy", "release", "build", "progett", "studio"}, {"certificate_status", "certificat", "tls"}, {"docker_status", "docker", "container", "aggiornament"}, {"network_status", "rete", "interfac", "porte"}, {"dns_status", "dns"}, {"proxy_status", "proxy"}, {"service_diagnose", "servizi", "offline", "raggiungib"}, {"operation_status", "job", "operazion"}} {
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
