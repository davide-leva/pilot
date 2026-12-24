package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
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
	ctx                           context.Context
	cancel                        context.CancelFunc
	mu                            sync.Mutex
	history                       []string
}

func (g *consoleGrant) matches(p principal) bool {
	return g != nil && p.client == "chat" && g.view != "" && g.view == p.view && p.session == g.session && p.conversation == g.conversation && p.user == g.user && g.ctx.Err() == nil && time.Now().Before(g.expires) && time.Since(time.UnixMilli(g.seen.Load())) < chatGrace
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
	var ok bool
	return g.matches(p) && copilotEnabled() && g.registry.db.QueryRowContext(g.ctx, `SELECT EXISTS(SELECT FROM sessions s JOIN users u ON u.id=s.user_id JOIN conversations c ON c.owner_id=u.id WHERE s.token_hash=$1 AND s.expires_at>now() AND u.id=$2 AND u.username='admin' AND c.id=$3)`, g.session[:], g.user, g.conversation).Scan(&ok) == nil && ok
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
			if !g.valid(p) {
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
		Full          bool
		Renew, Revoke string
	}
	if o.consoles == nil || !copilotEnabled() || !chatView.MatchString(p.view) || !bodyJSON(w, r, &in) {
		fail(w, 403, "Accesso non disponibile")
		return
	}
	p.conversation = chi.URLParam(r, "id")
	g := o.consoles.lookup(p)
	if in.Revoke != "" {
		if g != nil && g.id == in.Revoke {
			g.close("revoked")
		}
		json.NewEncoder(w).Encode(object{"revoked": true})
		return
	}
	if in.Renew != "" {
		if g == nil || g.id != in.Renew || !g.valid(p) {
			fail(w, 409, "Sessione terminata")
			return
		}
		g.seen.Store(time.Now().UnixMilli())
	} else {
		if !in.Full || g != nil {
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
		} else if o.db.QueryRowContext(ctx, "SELECT id FROM conversations WHERE id::text=$1 AND owner_id=$2 AND updated_at>now()-$3::int*interval '1 day'", p.conversation, p.user, retention()).Scan(&p.conversation) != nil {
			fail(w, 404, "Conversazione non disponibile")
			return
		}
		life, cancel := context.WithDeadline(context.Background(), expiry)
		var id [16]byte
		rand.Read(id[:])
		g = &consoleGrant{registry: o.consoles, id: fmt.Sprintf("%x", id), conversation: p.conversation, session: p.session, user: p.user, view: p.view, ctx: life, cancel: cancel, expires: expiry, model: instance.Get("PILOT_AI_PROVIDER") + "/" + instance.Get("PILOT_AI_MODEL")}
		g.seen.Store(time.Now().UnixMilli())
		c := o.consoles
		c.Lock()
		if c.active[p.conversation] != nil || !g.audit(0, "*", "granted:full") {
			c.Unlock()
			cancel()
			fail(w, 409, "Full Access non disponibile o già attivo in un’altra scheda")
			return
		}
		c.active[p.conversation] = g
		c.Unlock()
		go g.watch(p)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	json.NewEncoder(w).Encode(object{"id": g.id, "conversation_id": g.conversation, "history": g.history})
}
func (g *consoleGrant) record(text string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.history = append(g.history, text)
	if len(g.history) > 16 {
		g.history = g.history[1:]
	}
}

func (g *consoleGrant) run(ctx context.Context, p principal, key, command string) (object, error) {
	host, err := strconv.ParseInt(key, 10, 64)
	if err != nil || host <= 0 || strconv.FormatInt(host, 10) != key || !p.allow.permits("hosts:read", key) || !g.valid(p) {
		return nil, deniedRead
	}
	if len(command) > 8192 || strings.TrimSpace(command) == "" || sensitiveInput.MatchString(command) || strings.ContainsRune(command, 0) {
		return nil, badRead
	}
	var ok bool
	if g.registry.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM agents WHERE host_id=$1 AND 'console.shell.v1'=ANY(capabilities) AND last_seen>now()-interval '30 seconds')", host).Scan(&ok) != nil || !ok {
		return nil, missingRead
	}
	step, cancel := context.WithTimeout(ctx, 32*time.Second)
	defer cancel()
	stop := context.AfterFunc(g.ctx, cancel)
	defer stop()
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
	g.record(fmt.Sprintf("Host #%d · $ %s", host, command))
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
		if !g.valid(p) || !out.Completed || out.Failed || !g.audit(host, out.Account, fmt.Sprintf("exit:%d", out.ExitCode)) {
			return nil, missingRead
		}
		output := strings.ToValidUTF8(string(out.Output), "�")
		if sensitiveInput.MatchString(output) {
			output = "[Output oscurato per possibile presenza di credenziali]"
		}
		g.record(fmt.Sprintf("Host #%d · %s · codice %d\n%s", host, out.Account, out.ExitCode, output))
		return object{"resource": key, "account": out.Account, "exit_code": out.ExitCode, "output": output, "truncated": out.Truncated}, nil
	}
}

type accessReview struct {
	Level  string `json:"level"`
	Reason string `json:"reason"`
}

func askPermission(r chatReply, level, reason string) chatReply {
	r.Permission = &accessReview{level, reason}
	r.Answer = "Per proseguire mi serve il permesso **Operazioni**."
	if level == "full" {
		r.Answer = "Per usare la console mi serve **Full Access**."
	}
	return r
}
