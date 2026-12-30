package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
)

type chatInput struct {
	Mode, Message     string
	Conversation      string `json:"conversation_id"`
	History           json.RawMessage
	Async, Background bool
}
type taskAction struct {
	Step  string `json:"step"`
	At    int64  `json:"at"`
	State string `json:"state"`
}
type taskStatus struct {
	Title        string       `json:"title,omitempty"`
	Started      int64        `json:"started_at"`
	Actions      []taskAction `json:"actions,omitempty"`
	Partial      string       `json:"partial,omitempty"`
	ID           string       `json:"task_id"`
	Step         string       `json:"step"`
	Calls        int          `json:"calls"`
	Retries      int          `json:"retries"`
	InputTokens  int64        `json:"input_tokens,omitempty"`
	OutputTokens int64        `json:"output_tokens,omitempty"`
	CachedTokens int64        `json:"cached_tokens,omitempty"`
	ModelRounds  int          `json:"model_rounds,omitempty"`
	Tokens       int64        `json:"tokens"`
	Microcents   int64        `json:"microcents"`
	Done         bool         `json:"done"`
	Error        string       `json:"error,omitempty"`
	Reply        *chatReply   `json:"reply,omitempty"`
}
type chatTask struct {
	lang chatLanguage
	sync.Mutex
	stream  bool
	status  taskStatus
	owner   int64
	session [32]byte
	cancel  context.CancelFunc
	db      *sql.DB
}
type taskKey struct{}

func currentTask(ctx context.Context) *chatTask { t, _ := ctx.Value(taskKey{}).(*chatTask); return t }
func progress(ctx context.Context, step string, call, retry bool) {
	if t := currentTask(ctx); t != nil {
		t.Lock()
		defer t.Unlock()
		t.status.Partial = ""
		state := "done"
		if retry {
			state = "warning"
		}
		t.finishAction(state)
		step = t.lang.diagnostic(step)
		t.status.Step = step
		t.status.Actions = append(t.status.Actions, taskAction{Step: step, At: time.Now().UnixMilli(), State: "running"})
		if len(t.status.Actions) > 100 {
			t.status.Actions = t.status.Actions[1:]
		}
		if call {
			t.status.Calls++
		}
		if retry {
			t.status.Retries++
		}
	}
}

// Caller holds the task lock. Only expose tool names and fixed progress messages.
func (t *chatTask) finishAction(state string) {
	rows := t.status.Actions
	if n := len(rows); n > 0 && rows[n-1].State == "running" {
		rows[n-1].State = state
	}
}
func toolFinished(ctx context.Context, obs observation) {
	if t := currentTask(ctx); t != nil {
		t.Lock()
		defer t.Unlock()
		state := "done"
		for _, item := range obs.Items {
			if item["state"] == "blocked" || item["published"] == false || item["exit_code"] != nil && item["exit_code"] != int32(0) {
				state = "warning"
			}
		}
		t.finishAction(state)
		t.status.Step = "Analizzo i risultati"
	}
}
func (t *chatTask) snapshot() taskStatus {
	t.Lock()
	defer t.Unlock()
	s := t.status
	s.Actions = slices.Clone(s.Actions)
	return s
}
func (t *chatTask) watch(ctx context.Context) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			var ok bool
			if t.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=$1 AND s.user_id=$2 AND u.username='admin' AND s.expires_at>now())", t.session[:], t.owner).Scan(&ok) != nil || !ok {
				t.cancel()
				return
			}
		}
	}
}

func (o observer) taskRoutes(r chi.Router, protect func(func(http.ResponseWriter, *http.Request, principal)) http.HandlerFunc) {
	slots := make(chan struct{}, 4)
	var jobs sync.Map
	for _, path := range []string{"/assistant/tasks/{task}", "/assistant/tasks/{task}/stop"} {
		r.Post(path, protect(func(w http.ResponseWriter, r *http.Request, p principal) {
			value, ok := jobs.Load(chi.URLParam(r, "task"))
			if !ok || value.(*chatTask).owner != p.user || value.(*chatTask).session != p.session {
				fail(w, 404, "Intervento non disponibile. Controlla la cronologia prima di riprovare.")
				return
			}
			task := value.(*chatTask)
			if strings.HasSuffix(path, "/stop") {
				task.cancel()
			} else if r.Header.Get("Accept") == "text/event-stream" {
				task.events(w, r)
				return
			}
			json.NewEncoder(w).Encode(task.snapshot())
		}))
	}
	r.Post("/assistant/messages", protect(func(w http.ResponseWriter, r *http.Request, p principal) {
		var in chatInput
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 200000))
		d.DisallowUnknownFields()
		if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF || in.Mode != "" && in.Mode != "observer" && in.Mode != "copilot" && in.Mode != "full" || strings.TrimSpace(in.Message) == "" || utf8.RuneCountInString(in.Message) > numberEnv("PILOT_AI_MESSAGE_CHARS", 32000, 32000) || sensitiveInput.MatchString(in.Message) {
			fail(w, 400, "Controlla la lunghezza della domanda e rimuovi eventuali credenziali.")
			return
		}
		select {
		case slots <- struct{}{}:
		default:
			fail(w, 429, "Assistente occupato. Riprova tra poco.")
			return
		}
		parent := r.Context()
		if in.Async {
			parent = context.Background()
		}
		ctx, cancel := context.WithTimeout(parent, time.Duration(numberEnv("PILOT_AI_TIMEOUT_SECONDS", 1800, 7200))*time.Second)
		task := &chatTask{lang: p.lang, stream: in.Async, owner: p.user, session: p.session, db: o.db, cancel: cancel, status: taskStatus{ID: rand.Text(), Started: time.Now().UnixMilli(), Step: p.lang.text("Analyzing your request")}}
		ctx = context.WithValue(ctx, taskKey{}, task)
		execute := func() int {
			defer func() { <-slots }()
			defer cancel()
			if in.Async {
				go task.watch(ctx)
			}
			reply, code, msg := o.message(ctx, p, in)
			if ctx.Err() != nil && code != 200 {
				msg = "Intervento interrotto. Verifica le operazioni già avviate prima di riprovare."
				if ctx.Err() == context.DeadlineExceeded {
					msg = "Tempo massimo dell’intervento raggiunto. Controlla le attività già avviate."
				}
			}
			task.Lock()
			task.status.Partial = ""
			if code == 200 {
				task.finishAction("done")
			} else {
				task.finishAction("warning")
			}
			task.status.Done = true
			task.status.Error = p.lang.diagnostic(msg)
			if code == 200 {
				task.status.Reply = &reply
			}
			task.Unlock()
			if in.Async {
				state := "completed"
				if code != 200 {
					state = "interrupted"
				} else if reply.partial {
					state = "partial"
				}
				status := task.snapshot()
				audit, stop := context.WithTimeout(context.Background(), 3*time.Second)
				defer stop()
				o.db.ExecContext(audit, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", p.user, fmt.Sprintf("AI task %s · Calls %d · Retries %d · Tokens %d", state, status.Calls, status.Retries, status.Tokens))
			}
			return code
		}
		if !in.Async {
			code := execute()
			if code != 200 {
				fail(w, code, task.status.Error)
				return
			}
			json.NewEncoder(w).Encode(task.status.Reply)
			return
		}
		id := task.status.ID
		jobs.Store(id, task)
		go func() { execute(); time.AfterFunc(15*time.Minute, func() { jobs.Delete(id) }) }()
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(object{"task_id": id})
	}))
}

func trimChatHistory(history []chatTurn) []chatTurn {
	// Keep the latest exchanges verbatim and bound older context with excerpts.
	for i := 0; i < len(history)-6; i++ {
		history[i].Question = excerpt(history[i].Question, 320)
		history[i].Answer = excerpt(history[i].Answer, 640)
	}
	return history
}

func (t *chatTask) reserveMonth(ctx context.Context, amount int64) (string, error) {
	if t == nil || amount <= 0 {
		return "", nil
	}
	cap := int64(numberEnv("PILOT_AI_MONTHLY_CENTS", 0, 100000000)) * 1000000
	var month string
	err := t.db.QueryRowContext(ctx, `INSERT INTO assistant_usage(month,microcents)
 SELECT date_trunc('month',now() AT TIME ZONE 'UTC')::date,$1::bigint WHERE $2::bigint=0 OR $1<=$2
 ON CONFLICT(month) DO UPDATE SET microcents=assistant_usage.microcents+excluded.microcents
 WHERE $2=0 OR assistant_usage.microcents+excluded.microcents<=$2 RETURNING month::text`, amount, cap).Scan(&month)
	if errors.Is(err, sql.ErrNoRows) {
		return "", requestLimit("Budget AI mensile insufficiente per la prossima chiamata.")
	}
	if err != nil {
		return "", errors.New("Verifica del budget mensile non disponibile.")
	}
	return month, nil
}
func (t *chatTask) account(month string, adjustment, cost, tokens int64) {
	if t == nil {
		return
	}
	if month != "" && adjustment != 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		t.db.ExecContext(ctx, "UPDATE assistant_usage SET microcents=microcents+$1 WHERE month=$2", adjustment, month)
	}
	t.Lock()
	defer t.Unlock()
	t.status.Microcents += cost
	t.status.Tokens += tokens
}

var toolLabel = regexp.MustCompile(`^[a-z_]{1,48}$`)

// Never stream shell arguments or console output as progress labels.
func actionLabel(call modelCall) string {
	if call.name != "host_console" {
		if !toolLabel.MatchString(call.name) {
			return "Verifica dello strumento"
		}
		return call.name
	}
	var args struct{ Command string }
	if json.Unmarshal(call.args, &args) != nil {
		return call.name
	}
	cmd := strings.ToLower(args.Command)
	switch {
	case strings.Contains(cmd, "compose up"):
		return "Avvio dello stack Compose"
	case strings.Contains(cmd, "compose config"):
		return "Verifica della configurazione Compose"
	case strings.Contains(cmd, "compose pull"):
		return "Download delle immagini Docker"
	case strings.Contains(cmd, "docker logs"):
		return "Lettura dei log Docker"
	case strings.Contains(cmd, "docker inspect") || strings.Contains(cmd, "docker ps"):
		return "Controllo dei container"
	case strings.Contains(cmd, "curl ") || strings.Contains(cmd, "wget "):
		return "Richiesta HTTP dalla console"
	case strings.Contains(cmd, "docker compose"):
		return "Operazione Docker Compose"
	default:
		return call.name
	}
}
