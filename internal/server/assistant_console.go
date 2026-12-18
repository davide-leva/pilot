package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	pb "pilot/api/proto"
	"pilot/internal/agents"
)

type consoleRegistry struct {
	sync.Mutex
	hub    *agents.Hub
	db     *sql.DB
	active map[string]*consoleGrant
}

const chatGrace = 90 * time.Second

var chatView = regexp.MustCompile("^[a-f0-9]{32}$")

type consoleGrant struct {
	view                    string
	seen                    atomic.Int64
	diagnostic              bool
	tools                   []string
	output                  string
	history                 []string
	serial                  sync.Mutex
	journal                 bool
	registry                *consoleRegistry
	id, conversation, model string
	user, host              int64
	session                 [32]byte
	expires                 time.Time
	ctx                     context.Context
	cancel                  context.CancelFunc
	term                    *agents.Terminal
	mu                      sync.Mutex
	activity                string
}

func (g *consoleGrant) audit(event string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := g.registry.db.ExecContext(ctx, `INSERT INTO assistant_console_events(delegation,owner_id,conversation_id,client,model,host_id,expires_at,event) VALUES($1,$2,$3,'chat',$4,$5,$6,$7)`, g.id, g.user, g.conversation, g.model, g.host, g.expires, event)
	return err == nil
}
func (g *consoleGrant) matches(p principal) bool {
	return g != nil && p.client == "chat" && g.view == p.view && g.live() && g.session == p.session && g.user == p.user && g.conversation == p.conversation && g.ctx.Err() == nil && time.Now().Before(g.expires)
}
func (c *consoleRegistry) lookup(p principal) *consoleGrant {
	if c == nil {
		return nil
	}
	c.Lock()
	defer c.Unlock()
	if g := c.active[p.conversation]; g.matches(p) {
		return g
	}
	return nil
}
func (g *consoleGrant) close(reason string) {
	c := g.registry
	c.Lock()
	if c.active[g.conversation] != g {
		c.Unlock()
		return
	}
	delete(c.active, g.conversation)
	g.cancel()
	c.Unlock()
	g.audit(reason)
}
func (g *consoleGrant) live() bool {
	return g.view == "" || time.Since(time.UnixMilli(g.seen.Load())) < chatGrace
}
func (g *consoleGrant) valid() bool {
	var ok bool
	return g.live() && copilotEnabled() && g.registry.db.QueryRowContext(g.ctx, `SELECT EXISTS(SELECT FROM sessions s JOIN users u ON u.id=s.user_id JOIN agents a ON a.host_id=$3 WHERE s.token_hash=$1 AND s.expires_at>now() AND u.id=$2 AND u.username='admin' AND 'console.assistant.v1'=ANY(a.capabilities) AND a.last_seen>now()-interval '30 seconds')`, g.session[:], g.user, g.host).Scan(&ok) == nil && ok
}
func (g *consoleGrant) watch() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-g.ctx.Done():
			g.close("expired")
			return
		case <-g.term.Done:
			g.close("disconnected")
			return
		case <-ticker.C:
			if !g.valid() {
				g.close("revoked")
				return
			}
		}
	}
}
func (c *consoleRegistry) open(p principal, host int64, duration time.Duration, diagnostic, journal bool, tools ...string) (*consoleGrant, error) {
	until := time.Now().Add(duration)
	if p.view != "" {
		if !chatView.MatchString(p.view) || duration != 0 || c.db.QueryRow("SELECT expires_at FROM sessions WHERE token_hash=$1 AND user_id=$2 AND expires_at>now()", p.session[:], p.user).Scan(&until) != nil {
			return nil, deniedRead
		}
	}
	ctx, cancel := context.WithDeadline(context.Background(), until)
	g := &consoleGrant{view: p.view, diagnostic: diagnostic, registry: c, id: fmt.Sprintf("%x", randomID()), conversation: p.conversation, session: p.session, user: p.user, host: host, model: os.Getenv("PILOT_AI_PROVIDER") + "/" + os.Getenv("PILOT_AI_MODEL"), expires: until, ctx: ctx, cancel: cancel, activity: "Sessione pronta"}
	g.seen.Store(time.Now().UnixMilli())
	success := false
	defer func() {
		if !success {
			cancel()
		}
	}()
	if !g.valid() {
		return nil, deniedRead
	}
	if len(tools) > 24 || diagnostic && journal && p.view == "" {
		return nil, deniedRead
	}
	for _, name := range tools {
		var exists bool
		if diagnostic && strings.HasPrefix(name, "fix-") || !agents.ConsoleTool.MatchString(name) || c.db.QueryRowContext(ctx, "SELECT $1=ANY(capabilities) FROM agents WHERE host_id=$2", "console.tool."+name, host).Scan(&exists) != nil || !exists {
			return nil, deniedRead
		}
		g.tools = append(g.tools, name)
	}
	if journal {
		if c.db.QueryRowContext(ctx, "SELECT 'console.journal-test.v1'=ANY(capabilities) FROM agents WHERE host_id=$1", host).Scan(&g.journal) != nil || !g.journal {
			return nil, deniedRead
		}
	}
	term, err := c.hub.OpenConsole(ctx, host)
	// A revoked session closes the agent RPC. Allow the replacement channel
	// to register, without retrying an input or taking an occupied console.
	for i := 0; err == agents.ErrConsolePending && i < 25; i++ {
		select {
		case <-ctx.Done():
			return nil, deniedRead
		case <-time.After(200 * time.Millisecond):
		}
		if !g.valid() {
			return nil, deniedRead
		}
		term, err = c.hub.OpenConsole(ctx, host)
	}
	if err != nil {
		return nil, err
	}
	g.term = term
	timeout := time.After(5 * time.Second)
	select {
	case term.Input <- &pb.TerminalInput{Assistant: true, Cols: 100, Rows: 30}:
	case <-term.Done:
		return nil, missingRead
	case <-timeout:
		return nil, missingRead
	}
	select {
	case out := <-term.Output:
		if !out.Ready || out.Account != "pilot-ai" {
			return nil, deniedRead
		}
	case <-term.Done:
		return nil, missingRead
	case <-timeout:
		return nil, missingRead
	}
	c.Lock()
	defer c.Unlock()
	grantEvent := "granted"
	if diagnostic {
		grantEvent += ":diagnostic"
	}
	if journal {
		grantEvent += ":journal"
	}
	if p.view != "" {
		grantEvent += ":chat"
	}
	if c.active[p.conversation] != nil || !g.valid() || !g.audit(grantEvent) {
		return nil, deniedRead
	}
	c.active[p.conversation] = g
	success = true
	go g.watch()
	return g, nil
}
func randomID() []byte { var b [16]byte; rand.Read(b[:]); return b[:] }

var consoleMetric = regexp.MustCompile(`^[a-z][a-z0-9_]{0,30}=-?[0-9]{1,10}([.][0-9]{1,3})?$`)

func (g *consoleGrant) commands() []string {
	commands := []string{"status", "verify", "diagnose"}
	if !g.diagnostic {
		commands = append(commands, "repair", "recover")
	}
	return append(commands, g.tools...)
}
func (g *consoleGrant) run(ctx context.Context, p principal, cmd string) (int, error) {
	if cmd == "recover" || cmd == "diagnose" {
		return 0, deniedRead
	}
	if !(slices.Contains(g.commands(), cmd) || cmd == "journal-test" && g.journal) || !g.matches(p) || !g.valid() || !g.audit("input:"+cmd) {
		return 0, deniedRead
	}
	g.mu.Lock()
	g.output = ""
	g.activity = "In corso · " + cmd
	g.mu.Unlock()
	deadline, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	complete := false
	defer func() {
		if !complete {
			g.close("interrupted")
		}
	}()
	select {
	case <-deadline.Done():
		return 0, missingRead
	case <-g.ctx.Done():
		return 0, deniedRead
	case <-g.term.Done:
		return 0, missingRead
	case g.term.Input <- &pb.TerminalInput{Input: []byte(cmd + "\n")}:
	}
	var buf string
	var metrics []string
	for len(buf) < 2048 {
		select {
		case <-deadline.Done():
			return 0, missingRead
		case <-g.ctx.Done():
			return 0, deniedRead
		case <-g.term.Done:
			return 0, missingRead
		case frame := <-g.term.Output:
			buf += string(frame.Output)
			for strings.Contains(buf, "\n") {
				var line string
				line, buf, _ = strings.Cut(buf, "\n")
				if agents.ConsoleTool.MatchString(cmd) && len(metrics) < 12 && consoleMetric.MatchString(strings.TrimSpace(line)) {
					metrics = append(metrics, strings.TrimSpace(line))
				}
				prefix := "pilot-result " + cmd + " "
				if !strings.HasPrefix(line, prefix) {
					continue
				}
				code, err := strconv.Atoi(strings.TrimSpace(line[len(prefix):]))
				if err != nil || code < 0 || code > 255 || !g.matches(p) || !g.audit(fmt.Sprintf("exit:%s:%d", cmd, code)) {
					return 0, missingRead
				}
				g.mu.Lock()
				g.activity = fmt.Sprintf("%s · codice %d", cmd, code)
				g.output = strings.Join(metrics, "\n")
				g.history = append(g.history, strings.TrimSpace(g.activity+"\n"+g.output))
				if len(g.history) > 8 {
					g.history = g.history[1:]
				}
				g.mu.Unlock()
				complete = true
				return code, nil
			}
		}
	}
	return 0, missingRead
}

func (o observer) consoleAccess(w http.ResponseWriter, r *http.Request, p principal) {
	p.conversation = chi.URLParam(r, "id")
	var owned bool
	if !copilotEnabled() || o.consoles == nil || o.db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT FROM conversations WHERE id::text=$1 AND owner_id=$2 AND updated_at>now()-$3::int*interval '1 day')", p.conversation, p.user, retention()).Scan(&owned) != nil || !owned {
		fail(w, 403, "Delega non disponibile")
		return
	}
	g := o.consoles.lookup(p)
	if r.Method == "POST" {
		var in struct {
			Host       int64
			UntilClose bool `json:"until_close"`
			Renew      string
			Diagnostic *bool
			Minutes    int
			Revoke     string
			Journal    bool
			Tools      []string
		}
		if !bodyJSON(w, r, &in) {
			fail(w, 400, "Richiesta non valida")
			return
		}
		if in.Renew != "" {
			if g == nil || g.view == "" || g.id != in.Renew {
				fail(w, 409, "Sessione terminata")
				return
			}
			g.seen.Store(time.Now().UnixMilli())
		} else if in.Revoke != "" {
			if g == nil || g.id != in.Revoke {
				fail(w, 409, "Sessione terminata")
				return
			}
			g.close("revoked")
			g = nil
		} else {
			timed := !in.UntilClose && p.view == "" && (in.Minutes == 1 || in.Minutes == 5)
			chat := in.UntilClose && in.Minutes == 0 && chatView.MatchString(p.view)
			if g != nil || in.Host <= 0 || !(timed || chat) {
				fail(w, 409, "Delega non valida")
				return
			}
			var err error
			g, err = o.consoles.open(p, in.Host, time.Duration(in.Minutes)*time.Minute, in.Diagnostic == nil || *in.Diagnostic, in.Journal, in.Tools...)
			if err != nil {
				if err == agents.ErrConsolePending || err == agents.ErrConsoleBusy {
					fail(w, 409, err.Error())
					return
				}
				fail(w, 409, "Terminale dedicato non disponibile. Controlla l’agent e riprova.")
				return
			}
		}
	}
	list := []object{}
	if g != nil {
		g.mu.Lock()
		list = append(list, object{"id": g.id, "until_close": g.view != "", "host": g.host, "expires": g.expires, "activity": g.activity, "history": slices.Clone(g.history), "diagnostic": g.diagnostic, "commands": g.commands(), "journal": g.journal})
		g.mu.Unlock()
	}
	json.NewEncoder(w).Encode(list)
}

func sessionDigest(r *http.Request) [32]byte {
	return sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
}

// A review is transient UI state. Only the authenticated grant endpoint
// can open a terminal, and restoring a saved turn never requests a grant.
type consoleTarget struct {
	Scope        string   `json:"scope,omitempty"`
	Reason       string   `json:"reason,omitempty"`
	Capabilities []string `json:"capabilities"`
	Journal      bool     `json:"journal"`
	Host         int64    `json:"host_id"`
	Name         string   `json:"hostname"`
}

func (o observer) consoleRequest(ctx context.Context, p principal, args []string) (chatReply, error) {
	r := chatReply{Model: "guided", Sources: []source{}}
	switch {
	case !copilotEnabled() || p.client != "chat":
		r.Answer = "La console richiede la modalità Copilot e una delega dell’amministratore."
	case len(args) == 0:
		r.Answer = "Scrivi `/console nome-host` oppure apri **Console host** sopra la conversazione. Scegli Solo diagnosi per `/console diagnose` o Diagnosi e intervento per `/console recover`."
	case len(args) != 1:
		r.Answer = "Usa `/console nome-host` per richiedere una delega. I comandi della sessione non accettano argomenti."
	case args[0] == "journal-test" && p.terminal.matches(p) && !p.terminal.journal:
		r.Answer = "Questa sessione non include il test del journal. Verifica le funzioni dell’host nel dialog Console host."
	case p.terminal.matches(p) && !slices.Contains(p.terminal.commands(), args[0]) && args[0] != "journal-test":
		r.Answer = "Questa delega non include il comando richiesto. Apri il terminale della sessione per consultare i comandi disponibili."
	case args[0] == "diagnose" || args[0] == "recover" || agents.ConsoleTool.MatchString(args[0]) || args[0] == "journal-test" || args[0] == "status" || args[0] == "repair" || args[0] == "verify":
		if p.terminal.matches(p) {
			return o.consoleCommand(ctx, p, args[0])
		}
		r.Answer = "Nessuna delega attiva in questa conversazione. Scrivi `/console nome-host` e conferma la sessione prima di riprovare."
	case p.terminal.matches(p):
		r.Answer = fmt.Sprintf("Hai già una sessione attiva sull’host #%d. Usa **Revoca** prima di richiedere una nuova delega.", p.terminal.host)
	default:
		var target consoleTarget
		var caps []byte
		var online, enabled bool
		err := o.db.QueryRowContext(ctx, `SELECT id,hostname,online,enabled,journal,to_json(capabilities) FROM (SELECT a.capabilities,h.id,h.hostname,count(*) OVER () matches,coalesce(a.last_seen>now()-interval '30 seconds',false) online,coalesce('console.assistant.v1'=ANY(a.capabilities),false) enabled,coalesce('console.journal-test.v1'=ANY(a.capabilities),false) journal
 FROM hosts h JOIN agents a ON a.host_id=h.id WHERE lower(h.hostname)=lower($1) OR h.id::text=$1
 ) candidates WHERE matches=1`, args[0]).Scan(&target.Host, &target.Name, &online, &enabled, &target.Journal, &caps)
		_ = json.Unmarshal(caps, &target.Capabilities)
		switch {
		case err == sql.ErrNoRows:
			r.Answer = "Non trovo un host univoco. Apri **Console host** per scegliere tra quelli disponibili."
		case err != nil:
			return r, missingRead
		case !online:
			r.Answer = "L’host è offline. Attendi che l’agent si riconnetta e riprova."
		case !enabled:
			r.Answer = "L’host non ha il terminale dedicato abilitato. Verifica la configurazione dell’agent con `--assistant-console`."
		default:
			r.ConsoleReview = &target
			r.Answer = fmt.Sprintf("Ho selezionato l’host #%d. Scegli i permessi e conferma qui in chat per aprire la console.", target.Host)
		}
	}
	return r, nil
}

func (o observer) consoleCommand(ctx context.Context, p principal, cmd string) (chatReply, error) {
	r := chatReply{Model: "guided"}
	if !p.terminal.matches(p) {
		return r, deniedRead
	}
	key := strconv.FormatInt(p.terminal.host, 10)

	args, _ := json.Marshal(object{"resource": key, "command": cmd})
	tool := "host_console"
	if cmd == "journal-test" {
		tool = "journal_test"
		args, _ = json.Marshal(object{"resource": key})
	}
	obs, err := o.read(ctx, p, tool, args)
	if err != nil {
		return r, err
	}
	r.cite(obs)
	r.Answer = fmt.Sprintf("Console host %s · **%s** ha restituito il codice %d.", key, cmd, obs.Items[0]["exit_code"])
	if output, _ := obs.Items[0]["output"].(string); output != "" {
		r.Answer += "\n\n```\n" + output + "\n```"
	}
	if cmd == "recover" || cmd == "diagnose" {
		result := obs.Items[0]
		r.Answer = consoleSummary(result)
		return r, nil
	}
	if cmd == "journal-test" {
		r.Answer = "Non ho potuto verificare la scrittura nel journal. Controlla journald e i permessi di pilot-ai."
		if obs.Items[0]["exit_code"] == 0 {
			r.Answer = "Ho scritto e riletto **Messaggio di test da Pilot** nel journal dell’host #" + key + " con il tag `pilot-test`."
		}
	} else if cmd == "repair" {
		check, err := o.consoleCommand(ctx, p, "verify")
		if err != nil {
			return r, err
		}
		r.Sources = append(r.Sources, check.Sources...)
		r.Answer += "\n\n" + check.Answer
	} else if cmd == "verify" {
		args, _ := json.Marshal(object{"resource": key})
		host, err := o.read(ctx, p, "host_status", args)
		if err != nil {
			return r, err
		}
		r.cite(host)
		r.Answer += " Il codice 0 indica che la verifica locale è riuscita. Controlla separatamente la raggiungibilità del servizio."
	}
	return r, nil
}

func consoleSummary(result object) string {
	return fmt.Sprint(result["summary"]) + "\n\n```\n" + fmt.Sprint(result["output"]) + "\n```"
}

// The caller holds serial for the whole intervention. Each PTY input still
// revalidates the live grant, including the step between diagnosis and repair.
func (g *consoleGrant) sequence(ctx context.Context, p principal, cmd string) (object, error) {
	if !slices.Contains(g.commands(), cmd) {
		return nil, deniedRead
	}
	var lines []string
	step := func(name string) (int, error) {
		code, e := g.run(ctx, p, name)
		if e != nil {
			return 0, e
		}
		g.mu.Lock()
		output := g.output
		g.mu.Unlock()
		lines = append(lines, strings.TrimSpace(fmt.Sprintf("%s · codice %d\n%s", name, code, output)))
		return code, nil
	}
	probe := func() (bool, error) {
		status, e := step("status")
		if e != nil {
			return false, e
		}
		verify, e := step("verify")
		if e != nil {
			return false, e
		}
		if slices.Contains(g.tools, "diag-http") {
			httpCode, e := step("diag-http")
			if e != nil {
				return false, e
			}
			if httpCode != 0 {
				verify = 1
			}
		}
		return status == 0 && verify == 0, nil
	}
	healthy, e := probe()
	if e != nil {
		return nil, e
	}
	summary := "I controlli locali sono riusciti. Non è stato necessario intervenire."
	if !healthy {
		summary = "I controlli locali indicano un problema. Non ho modificato il servizio."
		if cmd == "recover" {
			code, e := step("repair")
			if e != nil {
				return nil, e
			}
			healthy, e = probe()
			if e != nil {
				return nil, e
			}
			switch {
			case !healthy:
				summary = "Ho tentato un ripristino. I controlli locali continuano a fallire. Esamina i log prima di riprovare."
			case code != 0:
				summary = "Il comando di ripristino ha segnalato un errore, ma i controlli locali successivi sono riusciti."
			default:
				summary = "Dopo il ripristino il servizio ha superato i controlli locali. La raggiungibilità esterna resta da verificare."
			}
		}
	}
	return object{"resource": strconv.FormatInt(g.host, 10), "command": cmd, "output": strings.Join(lines, "\n"), "exit_code": map[bool]int{true: 0, false: 1}[healthy], "summary": summary}, nil
}

// A model can only propose a review. The browser confirms through consoleAccess.
func (o observer) requestConsole(ctx context.Context, p principal, r chatReply, args json.RawMessage) (chatReply, error) {
	var in struct{ Resource, Scope, Reason string }
	var fields map[string]json.RawMessage
	if json.Unmarshal(args, &fields) != nil || len(fields) != 3 || json.Unmarshal(args, &in) != nil || !slices.Contains([]string{"diagnostic", "repair", "journal"}, in.Scope) || strings.TrimSpace(in.Reason) == "" || len([]rune(in.Reason)) > 300 || sensitiveInput.MatchString(in.Reason) {
		return r, badRead
	}
	id, err := strconv.ParseInt(in.Resource, 10, 64)
	if err != nil || id < 1 || !p.allow.permits("hosts:read", in.Resource) {
		return r, deniedRead
	}
	review, err := o.consoleRequest(ctx, p, []string{in.Resource})
	if err != nil {
		return r, err
	}
	r.Answer = review.Answer
	if target := review.ConsoleReview; target != nil {
		if target.Host != id {
			return r, deniedRead
		}
		if in.Scope == "journal" && !target.Journal {
			r.Answer = "Questo host non dispone dello strumento per la prova del journal."
			return r, nil
		}
		target.Scope, target.Reason = in.Scope, in.Reason
		r.ConsoleReview = target
		r.Answer = fmt.Sprintf("Per proseguire mi serve la console dell’host #%d. Puoi autorizzarmi qui sotto oppure rifiutare.", id)
	}
	return r, nil
}
