package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"pilot/internal/projects"
	"pilot/internal/secrets"
)

type projectSettings struct {
	Values    map[string]string `json:"-"`
	Revision  int64             `json:"revision"`
	Allowed   bool              `json:"allowed"`
	Resources bool              `json:"resources"`
	Automatic bool              `json:"automatic"`
}
type projectQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func scopeOf(c projects.Connector) string {
	data, _ := json.Marshal([]any{c.Origin, c.Repository, c.Policy})
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
func (a api) configurations(ctx context.Context) ([]projects.Configuration, error) {
	raw := os.Getenv("PILOT_PROJECTS")
	configs, err := projects.Configurations(raw)
	if err != nil {
		return nil, err
	}
	var stored []byte
	if err = a.db.QueryRowContext(ctx, "SELECT coalesce(json_agg(config ORDER BY name),'[]') FROM project_configs").Scan(&stored); err != nil {
		return nil, err
	}
	extra, err := projects.Configurations(string(stored))
	if err != nil {
		return nil, err
	}
	for _, p := range extra {
		found := false
		for _, c := range configs {
			if c.Name == p.Name {
				found = true
			}
		}
		if !found {
			configs = append(configs, p)
		}
	}
	return configs, nil
}
func (a api) project(ctx context.Context, name string) (projects.Connector, error) {
	configs, err := a.configurations(ctx)
	if err != nil {
		return projects.Connector{}, err
	}
	for _, p := range configs {
		if p.Name == name {
			return projects.Connector{Policy: p.Policy, Origin: p.Origin, Repository: projects.Repository{ID: p.RepoID, Name: p.Repo}}, nil
		}
	}
	return projects.Connector{}, sql.ErrNoRows
}
func (a api) saveImport(w http.ResponseWriter, r *http.Request, p projects.Configuration, v *secrets.Vault, automatic bool) {
	raw, _ := json.Marshal(p)
	if _, err := projects.Configurations("[" + string(raw) + "]"); err != nil {
		fail(w, 400, "Verifica il repository HTTPS, gli identificativi e i riferimenti ai secret.")
		return
	}
	ctx := r.Context()
	previous, err := a.project(ctx, p.Name)
	refresh := err == nil && previous.Imported && previous.GitLab == p.GitLab && previous.Origin == p.Origin && previous.Repository.ID == p.RepoID && previous.Repository.Name == p.Repo && previous.Branch == p.Branch && previous.Environment == p.Environment
	if !refresh && err != sql.ErrNoRows {
		fail(w, 409, "Nome già usato. Ogni ambiente deve avere un nome univoco.")
		return
	}
	if refresh && (previous.RegistryPrivate != p.PrivateRegistry || p.PrivateRegistry && strings.Split(previous.Image, "/")[0] != strings.Split(p.Image, "/")[0]) {
		fail(w, 409, "Il registro privato è cambiato. Usa un nuovo nome e credenziali dedicate.")
		return
	}
	// An existing vault token must not be sent to a different Git origin.
	var used bool
	if err := a.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM secrets WHERE split_part(ref,'/',3)=$1)", "git-"+p.Name).Scan(&used); err != nil || used && !refresh {
		fail(w, 409, "Scegli un nome senza credenziali preesistenti.")
		return
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	var count int
	if _, err = tx.ExecContext(ctx, "LOCK TABLE project_configs IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		unavailable(w)
		return
	}
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM project_configs").Scan(&count); err != nil || count >= 100 && !refresh {
		fail(w, 409, "Limite dei progetti raggiunto.")
		return
	}
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM project_configs WHERE config->>'Host'=$1 AND config->>'Stack'=$2 AND name<>$3)`, p.Host, p.Stack, p.Name).Scan(&used); err != nil || used {
		fail(w, 409, "Stack già associato su questo host.")
		return
	}
	if refresh {
		var current projects.Configuration
		var stored []byte
		next := projects.Connector{Policy: p.Policy, Repository: previous.Repository, Origin: p.Origin}
		if tx.QueryRowContext(ctx, "SELECT config FROM project_configs WHERE name=$1", p.Name).Scan(&stored) != nil || json.Unmarshal(stored, &current) != nil || current.RepoID != p.RepoID || current.Origin != p.Origin || scopeOf(projects.Connector{Policy: current.Policy, Repository: previous.Repository, Origin: p.Origin}) != scopeOf(previous) {
			fail(w, 409, "Progetto cambiato. Ricarica la pagina.")
			return
		}
		if scopeOf(next) == scopeOf(previous) {
			fail(w, 409, "Questo ambiente è già aggiornato.")
			return
		}
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM deployments WHERE project=$1 AND state IN ('queued','running'))", p.Name).Scan(&used); err != nil || used {
			fail(w, 409, "Attendi la conclusione del deploy.")
			return
		}
		if _, err = tx.ExecContext(ctx, "UPDATE project_settings SET project=$3,revision=revision+1,allowed=false,automatic=false,resources=false WHERE scope IN ($1,$2)", scopeOf(previous), scopeOf(next), p.Name); err != nil {
			unavailable(w)
			return
		}
		if len(previous.Variables) > 0 || len(next.Variables) > 0 {
			// Carry only inputs still declared by the same imported environment.
			fields, _ := json.Marshal(next.Variables)
			if _, err = tx.ExecContext(ctx, `INSERT INTO project_settings(scope,project,variable_values)
   SELECT $2,$3,coalesce(jsonb_object_agg(key,value),'{}') FROM project_settings s, jsonb_each(s.variable_values)
   WHERE s.scope=$1 AND $4::jsonb ? key
   ON CONFLICT(scope) DO UPDATE SET variable_values=excluded.variable_values`, scopeOf(previous), scopeOf(next), p.Name, fields); err != nil {
				unavailable(w)
				return
			}
		}
		if _, err = tx.ExecContext(ctx, "UPDATE project_configs SET config=$2 WHERE name=$1", p.Name, raw); err != nil {
			unavailable(w)
			return
		}
	} else if _, err = tx.ExecContext(ctx, "INSERT INTO project_configs(name,config) VALUES($1,$2)", p.Name, raw); err != nil {
		fail(w, 409, "Progetto già presente.")
		return
	}
	if automatic {
		target := projects.Connector{Policy: p.Policy, Origin: p.Origin, Repository: projects.Repository{ID: p.RepoID, Name: p.Repo}}
		if _, err = tx.ExecContext(ctx, `INSERT INTO project_settings(scope,project,allowed,automatic,resources) VALUES($1,$2,true,true,$3)
  ON CONFLICT(scope) DO UPDATE SET project=excluded.project,revision=project_settings.revision+1,allowed=true,automatic=true,resources=excluded.resources`, scopeOf(target), p.Name, p.Domain != ""); err != nil {
			unavailable(w)
			return
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", ctx.Value(userKey{}), "Project import · "+p.Name); err != nil || tx.Commit() != nil {
		unavailable(w)
		return
	}
	// The import is durable before making an external write. A failed hook
	// registration can be retried without resetting deployment approvals.
	hookCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
	defer cancel()
	state, err := a.syncHook(hookCtx, v, p.Name)
	if err != nil {
		state = hookState{Issue: "Registrazione webhook da riprovare."}
	}
	json.NewEncoder(w).Encode(map[string]any{"id": p.Name, "webhook": state})
}
func settings(ctx context.Context, q projectQuery, c projects.Connector) (projectSettings, error) {
	var s projectSettings
	var raw []byte
	err := q.QueryRowContext(ctx, "SELECT revision,allowed,resources,automatic,variable_values FROM project_settings WHERE scope=$1", scopeOf(c)).Scan(&s.Revision, &s.Allowed, &s.Resources, &s.Automatic, &raw)
	if err == nil {
		err = json.Unmarshal(raw, &s.Values)
	}
	if err == sql.ErrNoRows {
		err = nil
	}
	return s, err
}

// Offer only secrets explicitly bound to this host and stack or service.
func sources(ctx context.Context, q projectQuery, c projects.Connector) (map[string]secrets.Pin, error) {
	service := c.Service
	// A binding for just one service cannot grant access to the entire stack.
	if len(c.Services) > 1 {
		service = ""
	}
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT s.id,s.ref,s.version FROM secret_bindings b
 JOIN secrets s ON s.id=b.secret_id JOIN docker_environments d ON d.id=b.env_id JOIN hosts h ON h.id=d.host_id JOIN agents a ON a.host_id=h.id
 WHERE h.hostname=$1 AND d.local_id='local' AND b.stack=$2 AND b.service IN ('',$3)
 AND s.ref NOT IN ('secret://pilot/openai','secret://assistant/openai','secret://pilot/gitea','secret://pilot/gitlab') AND s.ref NOT LIKE 'secret://monitor/%' AND s.ref NOT LIKE 'secret://git-%' AND NOT EXISTS(SELECT 1 FROM providers WHERE secret_id=s.id)
 AND (SELECT count(*) FROM hosts h JOIN agents a ON a.host_id=h.id WHERE h.hostname=$1)=1`, c.Host, c.Stack, service)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	choices := map[string]secrets.Pin{}
	for rows.Next() {
		var p secrets.Pin
		if err = rows.Scan(&p.ID, &p.Ref, &p.Version); err != nil {
			return nil, err
		}
		choices[p.ID] = p
	}
	return choices, rows.Err()
}
func projectPins(ctx context.Context, q projectQuery, c projects.Connector, choices map[string]secrets.Pin) (map[string]secrets.Pin, error) {
	pins := map[string]secrets.Pin{}
	for name, ref := range c.Secrets {
		var link string
		err := q.QueryRowContext(ctx, "SELECT secret_id FROM project_secrets WHERE scope=$1 AND variable=$2", scopeOf(c), name).Scan(&link)
		if err == nil {
			p := choices[link]
			p.ID = link
			pins[name] = p
			continue
		}
		if err != sql.ErrNoRows {
			return nil, err
		}
		p := secrets.Pin{Ref: ref}
		err = q.QueryRowContext(ctx, "SELECT id,version FROM secrets WHERE ref=$1", ref).Scan(&p.ID, &p.Version)
		if err != nil && err != sql.ErrNoRows {
			return nil, err
		}
		pins[name] = p
	}
	return pins, nil
}

func (a api) projectEdit(w http.ResponseWriter, r *http.Request) {
	var in struct {
		projectSettings
		Variables map[string]string `json:"variables"`
		Variable  string
		SecretID  string `json:"secret_id"`
	}
	if !bodyJSON(w, r, &in) {
		fail(w, 400, "Richiesta non valida.")
		return
	}
	ctx := r.Context()
	c, err := a.project(ctx, chi.URLParam(r, "project"))
	if err != nil {
		fail(w, 404, "Progetto non disponibile.")
		return
	}
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	scope := scopeOf(c)
	var revision int64
	if in.Revision == 0 {
		err = tx.QueryRowContext(ctx, "INSERT INTO project_settings(scope,project) VALUES($1,$2) ON CONFLICT DO NOTHING RETURNING revision", scope, c.Name).Scan(&revision)
	} else {
		err = tx.QueryRowContext(ctx, "UPDATE project_settings SET revision=revision+1 WHERE scope=$1 AND revision=$2 RETURNING revision", scope, in.Revision).Scan(&revision)
	}
	if err != nil {
		fail(w, 409, "Il progetto è cambiato. Aggiorna la pagina.")
		return
	}
	if in.Variables != nil {
		if in.Variable != "" || in.SecretID != "" || len(c.Variables) == 0 || len(in.Variables) != len(c.Variables) {
			fail(w, 400, "Variabili non valide.")
			return
		}
		for key, value := range in.Variables {
			if _, ok := c.Variables[key]; !ok || strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\x00\r\n") {
				fail(w, 400, "Compila tutte le variabili dichiarate.")
				return
			}
		}
		if _, err := c.PublishedPorts(in.Variables); err != nil {
			fail(w, 400, err.Error())
			return
		}
		data, _ := json.Marshal(in.Variables)
		_, err = tx.ExecContext(ctx, "UPDATE project_settings SET variable_values=$2 WHERE scope=$1", scope, data)
	} else if in.Variable != "" {
		if _, ok := c.Secrets[in.Variable]; !ok {
			fail(w, 400, "Variabile non autorizzata.")
			return
		}
		choices, e := sources(ctx, tx, c)
		if e != nil {
			unavailable(w)
			return
		}
		if in.SecretID == "" {
			_, err = tx.ExecContext(ctx, "DELETE FROM project_secrets WHERE scope=$1 AND variable=$2", scope, in.Variable)
		} else if _, ok := choices[in.SecretID]; ok {
			_, err = tx.ExecContext(ctx, `INSERT INTO project_secrets VALUES($1,$2,$3) ON CONFLICT(scope,variable) DO UPDATE SET secret_id=excluded.secret_id`, scope, in.Variable, in.SecretID)
		} else {
			fail(w, 403, "Il secret non appartiene alla destinazione autorizzata.")
			return
		}
	} else {
		if in.Automatic && (!in.Allowed || c.Domain != "" && !in.Resources) || in.Resources && c.Domain == "" {
			fail(w, 400, "Permessi non compatibili con il progetto.")
			return
		}
		_, err = tx.ExecContext(ctx, "UPDATE project_settings SET allowed=$2,resources=$3,automatic=$4 WHERE scope=$1", scope, in.Allowed, in.Resources, in.Automatic)
	}
	if err != nil {
		unavailable(w)
		return
	}
	message := "Project permissions · " + c.Name + " " + in.Variable
	if in.Variables != nil {
		message = "Project variables · " + c.Name
	}
	finishCatalog(w, r, tx, message, "projects")
}

type injectionPlan struct {
	Run      int64                  `json:"run_id"`
	Attempt  int64                  `json:"attempt"`
	SHA      string                 `json:"sha"`
	Digest   string                 `json:"digest"`
	Revision int64                  `json:"revision"`
	Pins     map[string]secrets.Pin `json:"pins"`
}

// Re-read all grants and references in one snapshot. No client-supplied
// reference, version or destination is ever passed to the vault.
func (a api) withReleaseEnvironment(ctx context.Context, v *secrets.Vault, c projects.Connector, plan injectionPlan, consume func([][]byte) error) error {
	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	policy, _ := json.Marshal(c.Policy)
	var ok bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM project_builds WHERE project=$1 AND origin=$2 AND repo_id=$3 AND run_id=$4 AND attempt=$5 AND sha=$6 AND digest=$7 AND status='verified' AND policy=$8::jsonb)`, c.Name, c.Origin, c.Repository.ID, plan.Run, plan.Attempt, plan.SHA, plan.Digest, policy).Scan(&ok)
	if err != nil || !ok {
		return secrets.ErrDenied
	}
	s, err := settings(ctx, tx, c)
	if err != nil || s.Revision != plan.Revision {
		return secrets.ErrStale
	}
	if !s.Allowed || c.Domain != "" && !s.Resources {
		return secrets.ErrDenied
	}
	choices, err := sources(ctx, tx, c)
	if err != nil {
		return err
	}
	pins, err := projectPins(ctx, tx, c, choices)
	if err != nil || !maps.Equal(pins, plan.Pins) {
		return secrets.ErrStale
	}
	if _, err = c.PublishedPorts(s.Values); err != nil {
		return secrets.ErrInvalid
	}
	if err = v.WithEnvironment(ctx, tx, pins, func(env [][]byte) error {
		for key := range c.Variables {
			value := s.Values[key]
			if value == "" {
				return secrets.ErrInvalid
			}
			env = append(env, []byte(key+"="+value))
		}
		return consume(env)
	}); err != nil {
		return err
	}
	return tx.Commit()
}

func (a api) verifyInjection(v *secrets.Vault) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var plan injectionPlan
		if !bodyJSON(w, r, &plan) {
			fail(w, 400, "Piano non valido.")
			return
		}
		c, err := a.project(r.Context(), chi.URLParam(r, "project"))
		if err != nil {
			fail(w, 404, "Progetto non disponibile.")
			return
		}
		err = a.withReleaseEnvironment(r.Context(), v, c, plan, func(env [][]byte) error {
			if len(env) != len(c.Secrets)+len(c.Variables) {
				return secrets.ErrInvalid
			}
			for _, entry := range env {
				key, _, ok := bytes.Cut(entry, []byte("="))
				if !ok || !c.Declares(string(key)) {
					return secrets.ErrInvalid
				}
			}
			return nil
		})
		if err != nil {
			secretError(w, err)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"verified": true, "count": len(c.Secrets) + len(c.Variables)})
	}
}
