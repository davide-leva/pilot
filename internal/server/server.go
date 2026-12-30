package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	instance "pilot/internal/settings"

	"pilot/internal/agents"
	"pilot/internal/catalog"
	"pilot/internal/operations"
	"pilot/internal/secrets"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"
)

func Bootstrap(ctx context.Context, db *sql.DB, password string) error {
	var exists bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM users)").Scan(&exists); err != nil || exists {
		return err
	}
	if password == "" {
		return nil
	}
	if len(password) < 12 || len(password) > 72 {
		return errors.New("PILOT_ADMIN_PASSWORD deve contenere da 12 a 72 byte")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, "WITH initialized AS (UPDATE pilot_setup SET step=7,code_hash=NULL,expires_at=NULL,pending_factor=NULL,pending_recovery=NULL WHERE step=1 RETURNING step) INSERT INTO users(username,password_hash) SELECT 'admin',$1 FROM initialized ON CONFLICT DO NOTHING", string(hash))
	return err
}

type api struct {
	db    *sql.DB
	slots chan struct{}
}

func Router(db *sql.DB, web fs.FS, hub *agents.Hub, engine *operations.Engine, vault *secrets.Vault) http.Handler {
	a := api{db, make(chan struct{}, 2)}
	o := observer{api: a, vault: vault, engine: engine}
	if hub != nil {
		o.archive = hub.LogsBroker
		o.consoles = &consoleRegistry{db: db, hub: hub, active: map[string]*consoleGrant{}}
	}
	r := chi.NewRouter()
	o.mcpRoutes(r, mcpSettings())
	r.Route("/api", func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("Content-Type", "application/json")
				next.ServeHTTP(w, r)
			})
		})
		r.Get("/schemas/pilot.json", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/schema+json")
			w.Write(pilotSchema)
		})
		r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if db.PingContext(ctx) != nil {
				unavailable(w)
				return
			}
			json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		})
		r.Get("/maintenance/preview", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, catalog.MaintenanceHTML())
		})
		r.Post("/login", func(w http.ResponseWriter, r *http.Request) { a.login(w, r, vault) })
		r.Post("/login/otp", a.verifyLogin(vault))
		r.Get("/setup/status", a.setupStatus)
		if vault != nil {
			r.Post("/setup/prepare", a.enrollAdmin(vault, true))
			r.Post("/setup/admin", a.enrollAdmin(vault, false))
			a.setupRoutes(r, hub, vault)
			a.backupRoutes(r)
		}
		a.inventory(r)
		a.volumeRoutes(r, hub)
		r.Get("/notifications", a.authorized(a.notifications))
		r.Put("/notifications", a.authorized(a.notifications))
		r.Group(func(r chi.Router) {
			r.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if instance.Get("PILOT_AI_ENABLED") != "1" {
						fail(w, 404, "Assistente disattivato")
						return
					}
					next.ServeHTTP(w, r)
				})
			})
			o.chatRoutes(r)
		})
		if vault != nil {
			a.secretRoutes(r, vault)
			a.pveRoutes(r, vault)
			a.catalogRoutes(r, vault, engine)
			if web != nil {
				if _, err := fs.Stat(web, "pilot-old-import"); err == nil {
					r.Post("/services/import", a.admin(a.importLegacyService))
				}
			}
		}
		if engine != nil {
			a.operations(r, engine)
			a.reviewRoutes(r)
		}
		r.Get("/session", a.session)
		r.Get("/dashboard/layout", a.authorized(a.dashboardLayout))
		r.Put("/dashboard/layout", a.authorized(a.dashboardLayout))
		r.Get("/dashboard/cards", a.authorized(a.dashboardCards))
		r.Put("/dashboard/cards", a.authorized(a.dashboardCards))
		if hub != nil {
			r.Get("/console/{id}", a.console(hub, o.consoles))
			r.Post("/files", a.admin(a.hostFiles(hub)))
			r.Post("/files/zip", a.admin(a.filesZIP(hub)))
			r.Get("/logs/stream", a.authorized(a.logStream(hub.LogsBroker)))
			r.Post("/agents/{id}/update", a.admin(a.updateAgent))
			r.Delete("/agents/{id}", a.admin(func(w http.ResponseWriter, r *http.Request) {
				err := hub.Remove(r.Context(), chi.URLParam(r, "id"), r.Context().Value(userKey{}).(int64))
				if errors.Is(err, sql.ErrNoRows) {
					fail(w, 404, "Agent già rimosso o non trovato")
					return
				}
				if err != nil {
					unavailable(w)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			r.Get("/agents", a.authorized(func(w http.ResponseWriter, r *http.Request) {
				rows, err := hub.List(r.Context())
				if err != nil {
					unavailable(w)
					return
				}
				w.Write(rows)
			}))
			r.Post("/agents/invitations", a.authorized(func(w http.ResponseWriter, r *http.Request) {
				inv, err := hub.SetupInvite(r.Context(), "")
				if err != nil {
					unavailable(w)
					return
				}
				json.NewEncoder(w).Encode(inv)
			}))
		}
		r.Post("/logout", a.session)
		r.NotFound(func(w http.ResponseWriter, r *http.Request) { fail(w, 404, "Funzione non disponibile") })
	})
	r.Handle("/*", http.FileServerFS(web))
	return r
}

func fail(w http.ResponseWriter, status int, message string) {
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"message": message})
}
func unavailable(w http.ResponseWriter) { fail(w, 503, "Database non disponibile") }

func (a api) login(w http.ResponseWriter, r *http.Request, v *secrets.Vault) {
	var body struct{ Username, Password, OTP string }
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF || body.Username == "" || body.Password == "" || len(body.Password) > 72 {
		fail(w, 400, "Controlla nome utente e password")
		return
	}
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		fail(w, 429, "Riprova tra poco")
		return
	}
	ctx := r.Context()
	var id int64
	var hash string
	// B01 has a single administrator. Compare the hash even for an unknown name.
	if err := a.db.QueryRowContext(ctx, "SELECT id,password_hash FROM users WHERE username='admin'").Scan(&id, &hash); err != nil {
		unavailable(w)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(body.Password)) != nil || body.Username != "admin" {
		fail(w, 401, "Credenziali non valide")
		return
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	// Serialize login and changes to the second factor.
	var factor []byte
	if tx.QueryRowContext(ctx, "SELECT factor FROM users WHERE id=$1 AND password_hash=$2 FOR UPDATE", id, hash).Scan(&factor) != nil {
		unavailable(w)
		return
	}
	if factor != nil {
		if body.OTP == "" {
			challenge := rand.Text()
			if _, err = tx.ExecContext(ctx, "DELETE FROM login_challenges WHERE expires_at<=now()"); err != nil {
				unavailable(w)
				return
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO login_challenges(digest,user_id) VALUES($1,$2)", codeHash(challenge), id); err != nil || tx.Commit() != nil {
				unavailable(w)
				return
			}
			w.WriteHeader(http.StatusAccepted)
			json.NewEncoder(w).Encode(object{"challenge": challenge})
			return
		}
		// Existing API clients may supply both factors in one request.
		if !consumeFactor(ctx, tx, v, id, factor, body.OTP) {
			fail(w, 401, "Credenziali non valide")
			return
		}
	}
	issueSession(w, r, tx, id)
}

func (a api) verifyLogin(v *secrets.Vault) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Challenge, OTP string }
		if !bodyJSON(w, r, &in) || in.Challenge == "" || in.OTP == "" {
			fail(w, 400, "Inserisci il codice")
			return
		}
		ctx := r.Context()
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			unavailable(w)
			return
		}
		defer tx.Rollback()
		digest := codeHash(in.Challenge)
		var id int64
		var factor []byte
		var attempts int
		err = tx.QueryRowContext(ctx, `SELECT u.id,u.factor,c.attempts FROM users u JOIN login_challenges c ON c.user_id=u.id
 WHERE c.digest=$1 AND c.expires_at>clock_timestamp() AND u.factor IS NOT NULL FOR UPDATE OF u,c`, digest).Scan(&id, &factor, &attempts)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 410, "Verifica scaduta. Accedi di nuovo.")
			return
		}
		if err != nil {
			unavailable(w)
			return
		}
		valid := consumeFactor(ctx, tx, v, id, factor, in.OTP)
		if valid || attempts <= 1 {
			_, err = tx.ExecContext(ctx, "DELETE FROM login_challenges WHERE digest=$1", digest)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE login_challenges SET attempts=attempts-1 WHERE digest=$1", digest)
		}
		if err != nil {
			unavailable(w)
			return
		}
		if valid {
			issueSession(w, r, tx, id)
			return
		}
		if tx.Commit() != nil {
			unavailable(w)
			return
		}
		if attempts <= 1 {
			fail(w, 410, "Troppi tentativi. Accedi di nuovo.")
			return
		}
		fail(w, 401, "Codice non valido o già usato. Riprova.")
	}
}

func issueSession(w http.ResponseWriter, r *http.Request, tx *sql.Tx, id int64) {
	ctx := r.Context()
	token := make([]byte, 32)
	rand.Read(token)
	value := base64.RawURLEncoding.EncodeToString(token)
	digest := sha256.Sum256([]byte(value))
	if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at<=now()"); err != nil {
		unavailable(w)
		return
	}
	var expiry time.Time
	if err := tx.QueryRowContext(ctx, "INSERT INTO sessions(token_hash,user_id,expires_at) VALUES($1,$2,now()+interval '12 hours') RETURNING expires_at", digest[:], id).Scan(&expiry); err != nil || tx.Commit() != nil {
		unavailable(w)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"token": value, "expires_at": expiry})
}

func (a api) session(w http.ResponseWriter, r *http.Request) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || token == "" {
		fail(w, 401, "Accesso richiesto")
		return
	}
	digest := sha256.Sum256([]byte(token))
	if r.Method == http.MethodPost {
		if _, err := a.db.ExecContext(r.Context(), "DELETE FROM sessions WHERE token_hash=$1", digest[:]); err != nil {
			unavailable(w)
			return
		}
		w.WriteHeader(204)
		return
	}
	var user string
	var expiry time.Time
	err := a.db.QueryRowContext(r.Context(), "SELECT username,expires_at FROM sessions JOIN users ON users.id=sessions.user_id WHERE token_hash=$1 AND expires_at>now()", digest[:]).Scan(&user, &expiry)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 401, "Sessione scaduta")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	provider := ""
	if user == "admin" && instance.Get("PILOT_AI_ENABLED") == "1" {
		switch instance.Get("PILOT_AI_PROVIDER") {
		case "openai":
			provider = "OpenAI"
		case "ollama":
			provider = "Ollama"
		case "", "guided":
			provider = "Risposte guidate"
		}
	}
	model := ""
	if provider == "OpenAI" || provider == "Ollama" {
		model = instance.Get("PILOT_AI_MODEL")
	}
	json.NewEncoder(w).Encode(map[string]any{"username": user, "expires_at": expiry, "assistant": provider, "model": model, "copilot": provider != "" && copilotEnabled()})
}

func (a api) admin(fn http.HandlerFunc) http.HandlerFunc {
	return a.authorized(func(w http.ResponseWriter, r *http.Request) {
		var ok bool
		if a.db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT FROM users WHERE username='admin' AND id=$1)", r.Context().Value(userKey{})).Scan(&ok) != nil || !ok {
			fail(w, 403, "Accesso riservato all’amministratore")
			return
		}
		fn(w, r)
	})
}

func (a api) authorized(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			fail(w, 401, "Accesso richiesto")
			return
		}
		digest := sha256.Sum256([]byte(token))
		var user int64
		err := a.db.QueryRowContext(r.Context(), "SELECT user_id FROM sessions WHERE token_hash=$1 AND expires_at>now()", digest[:]).Scan(&user)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			unavailable(w)
			return
		}
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 401, "Sessione scaduta")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), userKey{}, user)))
	}
}

//go:embed pilot.schema.json
var pilotSchema []byte
