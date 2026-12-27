package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	instance "pilot/internal/settings"

	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	pb "pilot/api/proto"
	"pilot/internal/agents"
)

const chatGrace = 90 * time.Second
const commandByteLimit = 8192
const commandTooLong requestLimit = "Il comando supera la lunghezza massima."

var commandSensitive = errors.New("Comando non eseguito. Rilevata una possibile credenziale o assegnazione sensibile.")
var commandInvalid = errors.New("Comando non eseguito. Usa un comando non vuoto senza caratteri di controllo.")

func validateConsoleCommand(command string) error {
	if sensitiveInput.MatchString(command) {
		return commandSensitive
	}
	if strings.TrimSpace(command) == "" || strings.IndexFunc(command, func(r rune) bool { return r < 32 && r != '\n' && r != '\t' || r == 127 }) >= 0 {
		return commandInvalid
	}
	if len(command) > commandByteLimit {
		return commandTooLong
	}
	return nil
}

var chatView = regexp.MustCompile("^[a-f0-9]{32}$")

func sessionDigest(r *http.Request) [32]byte {
	return sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
}

type consoleRegistry struct {
	sync.Mutex
	hub interface {
		OpenConsole(context.Context, int64) (*agents.Terminal, error)
	}
	db     *sql.DB
	active map[string]*consoleGrant
}
type consoleGrant struct {
	registry                      *consoleRegistry
	view, id, conversation, model string
	session                       [32]byte
	user                          int64
	expires                       time.Time
	seen                          atomic.Int64
	background, detached          atomic.Bool
	ctx                           context.Context
	cancel                        context.CancelFunc
	mu                            sync.Mutex
	shells                        map[int64]*sharedPTY
	legacy                        bool
}

func (g *consoleGrant) owns(p principal) bool {
	return g != nil && p.client == "chat" && g.view != "" && g.view == p.view && p.session == g.session && p.conversation == g.conversation && p.user == g.user && g.ctx.Err() == nil && time.Now().Before(g.expires)
}

func (g *consoleGrant) idle() bool {
	return !g.background.Load() && time.Since(time.UnixMilli(g.seen.Load())) >= chatGrace
}

func (g *consoleGrant) matches(p principal) bool {
	return g.owns(p) && !g.idle()
}

// An idle tab keeps its permission until logout, but cannot run commands
// or retain a live shell. Resume only on an authenticated heartbeat.
func (g *consoleGrant) stopIdleShells() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.idle() {
		for _, shell := range g.shells {
			shell.cancel()
		}
		g.shells = nil
	}
}

func (g *consoleGrant) renew(p principal, id string) bool {
	if g == nil || g.id != id || g.detached.Load() || !g.authorizedView(p) {
		return false
	}
	g.stopIdleShells()
	c := g.registry
	c.Lock()
	defer c.Unlock()
	if c.active[p.conversation] != g || !g.owns(p) || g.detached.Load() {
		return false
	}
	g.seen.Store(time.Now().UnixMilli())
	return true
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
func (g *consoleGrant) audit(host int64, account, event string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := g.registry.db.ExecContext(ctx, `INSERT INTO assistant_console_events(delegation,owner_id,conversation_id,client,model,host_id,expires_at,account,purpose,event) VALUES($1,$2,$3,'chat',$4,$5,$6,$7,'full-access',$8)`, g.id, g.user, g.conversation, g.model, host, g.expires, account, event)
	return err == nil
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
	g.audit(0, "*", reason)
}
func (g *consoleGrant) valid(p principal) bool {
	return !g.idle() && g.authorizedView(p)
}
func (g *consoleGrant) authorizedView(p principal) bool {
	var ok bool
	return g.owns(p) && copilotEnabled() && g.registry.db.QueryRowContext(g.ctx, `SELECT EXISTS(SELECT FROM sessions s JOIN users u ON u.id=s.user_id JOIN conversations c ON c.owner_id=u.id WHERE s.token_hash=$1 AND s.expires_at>now() AND u.id=$2 AND u.username='admin' AND c.id=$3 AND NOT c.archived)`, g.session[:], g.user, g.conversation).Scan(&ok) == nil && ok
}
func (g *consoleGrant) watch(p principal) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-g.ctx.Done():
			g.close("expired")
			return
		case <-tick.C:
			if g.idle() {
				g.stopIdleShells()
				continue
			}
			if !g.authorizedView(p) {
				g.close("revoked")
				return
			}
		}
	}
}

// Full Access is attached to one live chat, never to a stored preference.
// The host is resolved separately for every invocation.
func (o observer) consoleAccess(w http.ResponseWriter, r *http.Request, p principal) {
	ctx := r.Context()
	var in struct {
		Full                  bool
		Renew, Revoke, Detach string
	}
	if o.consoles == nil || !copilotEnabled() || !chatView.MatchString(p.view) || !bodyJSON(w, r, &in) {
		fail(w, 403, "Accesso non disponibile")
		return
	}
	p.conversation = chi.URLParam(r, "id")
	c := o.consoles
	c.Lock()
	g := c.active[p.conversation]
	if !g.owns(p) {
		g = nil
	}
	c.Unlock()
	if in.Detach != "" {
		if g != nil && g.id == in.Detach {
			g.detached.Store(true)
			if !g.background.Load() {
				g.close("revoked")
			}
		}
		json.NewEncoder(w).Encode(object{"detached": true})
		return
	}
	if in.Revoke != "" {
		if g != nil && g.id == in.Revoke {
			g.close("revoked")
		}
		json.NewEncoder(w).Encode(object{"revoked": true})
		return
	}
	if in.Renew != "" {
		if !g.renew(p, in.Renew) {
			fail(w, 409, "Sessione terminata")
			return
		}
	} else {
		if !in.Full || (g != nil && !g.idle()) {
			fail(w, 409, "Conferma Full Access")
			return
		}
		var expiry time.Time
		if o.db.QueryRowContext(ctx, "SELECT expires_at FROM sessions WHERE token_hash=$1 AND user_id=$2 AND expires_at>now()", p.session[:], p.user).Scan(&expiry) != nil {
			fail(w, 403, "Sessione scaduta")
			return
		}
		if p.conversation == "new" {
			if o.db.QueryRowContext(ctx, "INSERT INTO conversations(owner_id,title) VALUES($1,'Nuova chat') RETURNING id", p.user).Scan(&p.conversation) != nil {
				unavailable(w)
				return
			}
		} else if o.db.QueryRowContext(ctx, "SELECT id FROM conversations WHERE NOT archived AND id::text=$1 AND owner_id=$2 AND updated_at>now()-$3::int*interval '1 day'", p.conversation, p.user, retention()).Scan(&p.conversation) != nil {
			fail(w, 404, "Conversazione non disponibile")
			return
		}
		life, cancel := context.WithDeadline(context.Background(), expiry)
		var id [16]byte
		rand.Read(id[:])
		g = &consoleGrant{registry: o.consoles, id: fmt.Sprintf("%x", id), conversation: p.conversation, session: p.session, user: p.user, view: p.view, ctx: life, cancel: cancel, expires: expiry, model: instance.Get("PILOT_AI_PROVIDER") + "/" + instance.Get("PILOT_AI_MODEL")}
		g.seen.Store(time.Now().UnixMilli())
		c.Lock()
		previous := c.active[p.conversation]
		if (previous != nil && !previous.idle()) || !g.audit(0, "*", "granted:full") {
			c.Unlock()
			cancel()
			fail(w, 409, "Full Access non disponibile o già attivo in un’altra scheda")
			return
		}
		if previous != nil {
			previous.cancel()
		}
		c.active[p.conversation] = g
		c.Unlock()
		if previous != nil {
			previous.audit(0, "*", "expired")
		}
		go g.watch(p)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	live := []object{}
	for _, s := range g.shells {
		if s.ctx.Err() == nil {
			live = append(live, object{"host": s.host, "name": s.name, "id": s.id})
		}
	}
	json.NewEncoder(w).Encode(object{"id": g.id, "conversation_id": g.conversation, "terminals": live, "legacy": g.legacy})
}

func (g *consoleGrant) run(ctx context.Context, p principal, key, command string) (object, error) {
	host, err := strconv.ParseInt(key, 10, 64)
	if err != nil || host <= 0 || strconv.FormatInt(host, 10) != key || !p.allow.permits("hosts:read", key) || !g.valid(p) {
		return nil, deniedRead
	}
	if err := validateConsoleCommand(command); err != nil {
		return nil, err
	}
	var interactive bool
	var name string
	if g.registry.db.QueryRowContext(ctx, "SELECT 'console.shell.pty.v1'=ANY(a.capabilities),h.hostname FROM agents a JOIN hosts h ON h.id=a.host_id WHERE a.host_id=$1 AND 'console.shell.v1'=ANY(a.capabilities) AND a.last_seen>now()-interval '30 seconds'", host).Scan(&interactive, &name) != nil {
		return nil, missingRead
	}
	step, cancel := context.WithTimeout(ctx, time.Duration(numberEnv("PILOT_AI_COMMAND_SECONDS", 300, 1800))*time.Second)
	defer cancel()
	stop := context.AfterFunc(g.ctx, cancel)
	defer stop()
	if interactive {
		return g.interactive(step, p, host, name, key, command)
	}
	g.mu.Lock()
	g.legacy = true
	g.mu.Unlock()
	term, err := g.registry.hub.OpenConsole(step, host)
	for i := 0; err == agents.ErrConsolePending && i < 12; i++ {
		select {
		case <-step.Done():
			return nil, deniedRead
		case <-time.After(150 * time.Millisecond):
		}
		term, err = g.registry.hub.OpenConsole(step, host)
	}
	if err != nil {
		return nil, missingRead
	}
	if !g.audit(host, "*", "command:"+fmt.Sprintf("%x", sha256.Sum256([]byte(command)))) || !g.valid(p) {
		return nil, deniedRead
	}
	select {
	case <-step.Done():
		return nil, deniedRead
	case <-term.Done:
		return nil, missingRead
	case term.Input <- &pb.TerminalInput{Assistant: true, Cols: 100, Rows: 30, Shell: command}:
	}
	select {
	case <-step.Done():
		return nil, deniedRead
	case <-term.Done:
		return nil, missingRead
	case out := <-term.Output:
		return g.result(p, host, key, out)
	}
}
func (g *consoleGrant) result(p principal, host int64, key string, out *pb.TerminalOutput) (object, error) {
	if out == nil || !g.valid(p) || !out.Completed || out.Failed || !g.audit(host, out.Account, fmt.Sprintf("exit:%d", out.ExitCode)) {
		return nil, missingRead
	}
	output := strings.ToValidUTF8(string(out.Output), "�")
	redacted := sensitiveInput.MatchString(output)
	if redacted {
		output = "[Output oscurato per possibile presenza di credenziali]"
	}
	limit := min(consoleOutputLimit(), len(out.Output))
	if out.Truncated || len(output) > consoleOutputLimit() {
		if !redacted {
			output = excerpt(output, min(16384, consoleOutputLimit(), len(output)-1))
		}
		return object{"resource": key, "account": out.Account, "exit_code": out.ExitCode, "output": output, "truncated": true, "limit_bytes": limit, "redacted": redacted}, nil
	}
	return object{"resource": key, "account": out.Account, "exit_code": out.ExitCode, "output": output, "truncated": false}, nil
}

type accessReview struct {
	Level  string `json:"level"`
	Reason string `json:"reason"`
}

func (l chatLanguage) askPermission(r chatReply, level, reason string) chatReply {
	r.Permission = &accessReview{level, reason}
	r.Answer = l.text("I need **Operations** permission to continue.")
	if level == "full" {
		r.Answer = l.text("I need **Full Access** to use the console.")
	}
	return r
}
