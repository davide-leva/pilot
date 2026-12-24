package secrets

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrInvalid      = errors.New("riferimento, valore o associazione non validi")
	ErrConflict     = errors.New("riferimento o variabile già in uso")
	ErrStale        = errors.New("secret modificato o non disponibile, aggiorna la pagina")
	ErrBound        = errors.New("rimuovi prima tutte le associazioni")
	ErrTarget       = errors.New("destinazione assente o inventario non recente")
	ErrDenied       = errors.New("accesso ai secret non autorizzato")
	projectPattern  = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{0,47}$")
	refPattern      = regexp.MustCompile(`^secret://[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,62}/[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,126}$`)
	variablePattern = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,127}$`)
)

type Binding struct {
	Env      int64  `json:"env_id"`
	Stack    string `json:"stack"`
	Service  string `json:"service"`
	Variable string `json:"variable"`
}

func (b Binding) valid() bool {
	return b.Env > 0 && len(b.Stack) > 0 && len(b.Stack) <= 255 && len(b.Service) <= 255 && variablePattern.MatchString(b.Variable)
}

type Change struct {
	Ref      string   `json:"ref,omitempty"`
	Value    string   `json:"value,omitempty"`
	Revision int64    `json:"revision,omitempty"`
	Binding  *Binding `json:"binding,omitempty"`
}

func admin(ctx context.Context, db *sql.DB, user int64) error {
	var ok bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND username='admin')", user).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrDenied
	}
	return nil
}

func (v *Vault) List(ctx context.Context, user int64, targets bool) (json.RawMessage, error) {
	if err := admin(ctx, v.db, user); err != nil {
		return nil, err
	}
	query := `SELECT s.id,s.ref,s.version,s.revision,s.updated_at,coalesce((SELECT json_agg(kind) FROM providers WHERE secret_id=s.id),'[]') providers,
 coalesce((SELECT json_agg(json_build_object('env_id',b.env_id,'hostname',h.hostname,'stack',b.stack,'service',b.service,'variable',b.variable)
 ORDER BY b.env_id,b.stack,b.service,b.variable) FROM secret_bindings b JOIN docker_environments d ON b.env_id=d.id JOIN hosts h ON h.id=d.host_id WHERE b.secret_id=s.id),'[]') bindings,
 (SELECT json_agg(t) FROM (SELECT e.action,e.version,e.occurred_at,u.username FROM secret_events e JOIN users u ON e.actor_id=u.id WHERE e.secret_id=s.id ORDER BY e.id DESC LIMIT 20)t) events
 FROM secrets s ORDER BY s.ref`
	if targets {
		query = "SELECT env_id,hostname,stack,service FROM secret_targets ORDER BY hostname,stack,service"
	}
	var data json.RawMessage
	err := v.db.QueryRowContext(ctx, "SELECT coalesce(json_agg(items),'[]') FROM ("+query+")items").Scan(&data)
	return data, err
}

func (v *Vault) Apply(ctx context.Context, user int64, id, action string, c Change) (string, error) {
	if err := admin(ctx, v.db, user); err != nil {
		return "", err
	}
	writesValue := action == "create" || action == "rotate"
	binds := action == "bind" || action == "unbind"
	if writesValue != (c.Value != "") || len(c.Value) > 16384 || binds != (c.Binding != nil) || binds && !c.Binding.valid() {
		return "", ErrInvalid
	}
	if action == "create" {
		if id != "" || c.Revision != 0 || !refPattern.MatchString(c.Ref) {
			return "", ErrInvalid
		}
		id = rand.Text()
	} else if id == "" || c.Ref != "" || c.Revision <= 0 {
		return "", ErrInvalid
	}
	tx, err := v.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	ref, version := c.Ref, int64(1)
	if action != "create" {
		err = tx.QueryRowContext(ctx, "SELECT ref,version FROM secrets WHERE id=$1 AND revision=$2 FOR UPDATE", id, c.Revision).Scan(&ref, &version)
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrStale
		}
		if err != nil {
			return "", err
		}
	}
	switch action {
	case "create", "rotate":
		if action == "rotate" {
			version++
		}
		sealed := v.aead.Seal(nil, nil, []byte(c.Value), aad(id, ref, version))
		if action == "create" {
			_, err = tx.ExecContext(ctx, "INSERT INTO secrets(id,ref,ciphertext) VALUES($1,$2,$3)", id, ref, sealed)
		} else {
			_, err = tx.ExecContext(ctx, "UPDATE secrets SET ciphertext=$2,version=$3 WHERE id=$1", id, sealed, version)
		}
	case "bind", "unbind":
		b := c.Binding
		if action == "bind" {
			var exists bool
			err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM secret_targets WHERE env_id=$1 AND stack=$2 AND ($3='' OR service=$3))", b.Env, b.Stack, b.Service).Scan(&exists)
			if err != nil {
				return "", err
			}
			if !exists {
				return "", ErrTarget
			}
			_, err = tx.ExecContext(ctx, "INSERT INTO secret_bindings(secret_id,env_id,stack,service,variable) VALUES($1,$2,$3,$4,$5)", id, b.Env, b.Stack, b.Service, b.Variable)
		} else {
			var result sql.Result
			result, err = tx.ExecContext(ctx, "DELETE FROM secret_bindings WHERE secret_id=$1 AND env_id=$2 AND stack=$3 AND service=$4 AND variable=$5", id, b.Env, b.Stack, b.Service, b.Variable)
			if err == nil {
				n, e := result.RowsAffected()
				if e != nil {
					return "", e
				}
				if n != 1 {
					return "", ErrStale
				}
			}
		}
	case "delete":
		_, err = tx.ExecContext(ctx, "DELETE FROM secrets WHERE id=$1", id)
	default:
		return "", ErrInvalid
	}
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) {
			switch pg.Code {
			case "23505":
				return "", ErrConflict
			case "23503":
				return "", ErrBound
			}
		}
		return "", err
	}
	if action == "rotate" {
		// Discard the freshness of reads made with the previous token, including in-flight requests.
		if _, err = tx.ExecContext(ctx, "UPDATE providers SET healthy=false,checked_at=NULL,revision=$1 WHERE secret_id=$2", rand.Text(), id); err != nil {
			return "", err
		}
	}
	if action != "create" && action != "delete" {
		if _, err = tx.ExecContext(ctx, "UPDATE secrets SET updated_at=now(),revision=revision+1 WHERE id=$1", id); err != nil {
			return "", err
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO secret_events(secret_id,ref,actor_id,action,version) VALUES($1,$2,$3,$4,$5)", id, ref, user, action, version); err != nil {
		return "", err
	}
	return id, tx.Commit()
}

// Resolve is internal to authorized executors. Pin both the secret identity and
// version, and require the exact destination approved by the operator.
func (v *Vault) Resolve(ctx context.Context, user int64, id string, version int64, b Binding) ([]byte, error) {
	if err := admin(ctx, v.db, user); err != nil {
		return nil, err
	}
	var ref string
	var encrypted []byte
	err := v.db.QueryRowContext(ctx, `SELECT s.ref,s.ciphertext FROM secrets s JOIN secret_bindings b ON s.id=b.secret_id
 WHERE s.id=$1 AND s.version=$2 AND b.env_id=$3 AND b.stack=$4 AND b.service=$5 AND b.variable=$6`, id, version, b.Env, b.Stack, b.Service, b.Variable).Scan(&ref, &encrypted)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDenied
	}
	if err != nil {
		return nil, err
	}
	return v.aead.Open(nil, nil, encrypted, aad(id, ref, version))
}

// ProviderToken resolves only the binding saved for this exact destination.
// A concurrent change of provider cannot redirect an in-flight credential.
func (v *Vault) ProviderToken(ctx context.Context, user int64, kind, endpoint, revision string, tx *sql.Tx) ([]byte, error) {
	query := v.db.QueryRowContext
	if tx != nil {
		query = tx.QueryRowContext
	}
	var id, ref string
	var encrypted []byte
	var version int64
	err := query(ctx, `SELECT s.id,s.ref,s.version,s.ciphertext FROM providers p JOIN secrets s ON s.id=p.secret_id
 WHERE p.kind=$1 AND p.endpoint=$2 AND p.revision=$3 AND EXISTS(SELECT 1 FROM users WHERE id=$4 AND username='admin')`, kind, endpoint, revision, user).Scan(&id, &ref, &version, &encrypted)
	if err != nil {
		return nil, err
	}
	return v.aead.Open(nil, nil, encrypted, aad(id, ref, version))
}

// TelegramToken is restricted to the notification worker's fixed vault reference.
func (v *Vault) TelegramToken(ctx context.Context) ([]byte, error) {
	return v.readSystem(ctx, "secret://monitor/telegram")
}

// ProjectCredential cannot be used to resolve application secrets.
func (v *Vault) ProjectCredential(ctx context.Context, project, kind string) ([]byte, error) {
	if !projectPattern.MatchString(project) || (kind != "hook" && kind != "reader" && kind != "registry") {
		return nil, ErrDenied
	}
	return v.readSystem(ctx, "secret://git-"+project+"/"+kind)
}

func (v *Vault) readSystem(ctx context.Context, ref string) ([]byte, error) {
	var id string
	var version int64
	var ciphertext []byte
	if err := v.db.QueryRowContext(ctx, "SELECT id,version,ciphertext FROM secrets WHERE ref=$1", ref).Scan(&id, &version, &ciphertext); err != nil {
		return nil, err
	}
	return v.aead.Open(nil, nil, ciphertext, aad(id, ref, version))
}

// AssistantKey is reserved for the fixed OpenAI endpoint.
func (v *Vault) AssistantKey(ctx context.Context) ([]byte, error) {
	return v.readSystem(ctx, "secret://assistant/openai")
}

func (v *Vault) NotificationToken(ctx context.Context, channel string) ([]byte, error) {
	switch channel {
	case "Webhook", "Gotify":
		return v.readSystem(ctx, "secret://monitor/"+strings.ToLower(channel))
	default:
		return nil, errors.New("canale non valido")
	}
}

// SaveIntegration binds a new credential and its destination in the same
// transaction. Never rotate a secret already shared with a provider or stack.
func (v *Vault) SaveIntegration(ctx context.Context, tx *sql.Tx, user int64, ref, value string) error {
	switch ref {
	case "secret://pilot/cloudflare", "secret://pilot/npm", "secret://assistant/openai", "secret://monitor/telegram", "secret://monitor/gotify", "secret://monitor/webhook", "secret://git-pilot_setup/reader":
	default:
		return ErrDenied
	}
	var id, action string
	var version int64
	err := tx.QueryRowContext(ctx, "SELECT id,version FROM secrets WHERE ref=$1 FOR UPDATE", ref).Scan(&id, &version)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		id = rand.Text()
		action = "create"
	case err != nil:
		return err
	default:
		action = "rotate"
	}
	version++
	sealed := v.aead.Seal(nil, nil, []byte(value), aad(id, ref, version))
	if action == "create" {
		_, err = tx.ExecContext(ctx, "INSERT INTO secrets(id,ref,ciphertext) VALUES($1,$2,$3)", id, ref, sealed)
	} else {
		var result sql.Result
		result, err = tx.ExecContext(ctx, `UPDATE secrets SET ciphertext=$2,version=$3,revision=revision+1,updated_at=now() WHERE id=$1
 AND NOT EXISTS(SELECT FROM providers WHERE secret_id=$1 AND 'secret://pilot/'||kind<>$4) AND NOT EXISTS(SELECT FROM secret_bindings WHERE secret_id=$1)`, id, sealed, version, ref)
		if err == nil {
			if n, _ := result.RowsAffected(); n != 1 {
				return ErrBound
			}
		}
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO secret_events(secret_id,ref,actor_id,action,version) VALUES($1,$2,$3,$4,$5)", id, ref, user, action, version)
	return err
}
