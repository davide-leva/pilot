package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"pilot/internal/catalog"
	"pilot/internal/projects"
	"pilot/internal/secrets"
)

type hookState struct {
	URL        string     `json:"url"`
	Registered bool       `json:"registered"`
	Issue      string     `json:"issue,omitempty"`
	Received   *time.Time `json:"received_at,omitempty"`
	Local      bool       `json:"local,omitempty"`
}

type remoteHook struct {
	ID     int64
	Type   string
	Active bool
	Events []string
	Config struct {
		URL         string
		ContentType string `json:"content_type"`
	}
}

func hookBinding(c projects.Connector) string {
	if c.GitLab {
		return fmt.Sprintf("gitlab/%s/%d/%s", c.Origin, c.Repository.ID, c.Name)
	}
	return fmt.Sprintf("%s/%d/%s", c.Origin, c.Repository.ID, c.Name)
}

func (a api) hookState(ctx context.Context, c projects.Connector) (hookState, error) {
	var s hookState
	var base, origin, previous string
	var gitlab bool
	var id sql.NullInt64
	err := a.db.QueryRowContext(ctx, `SELECT coalesce(settings->>'url',''),`+gitSettings+`,h.hook_id,coalesce(h.callback,''),coalesce(h.issue,''),h.received_at
 FROM pilot_setup LEFT JOIN project_webhooks h ON h.project=$1`, c.Name).Scan(&base, &gitlab, &origin, &id, &previous, &s.Issue, &s.Received)
	if err != nil {
		return s, err
	}
	if gitlab != c.GitLab || origin != c.Origin {
		s.Issue = "Il provider Git configurato non corrisponde al repository."
		return s, nil
	}
	if !catalog.ValidEndpoint(base) {
		s.Issue = "Configura l’URL pubblico di Pilot nelle impostazioni dell’istanza."
		return s, nil
	}
	u, _ := url.Parse(base)
	s.Local = strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback()
	provider := "gitea"
	if c.GitLab {
		if u.Scheme != "https" {
			s.Issue = "Configura un URL pubblico HTTPS per i webhook GitLab."
			return s, nil
		}
		provider = "gitlab"
	}
	s.URL = strings.TrimRight(base, "/") + "/api/projects/" + c.Name + "/" + provider
	if previous != s.URL {
		s.Received = nil
	}
	s.Registered = id.Valid && previous == s.URL && s.Issue == ""
	return s, nil
}

func (a api) signingKey(ctx context.Context, v *secrets.Vault, c projects.Connector) ([]byte, error) {
	var sealed []byte
	if err := a.db.QueryRowContext(ctx, "SELECT signing_key FROM project_webhooks WHERE project=$1", c.Name).Scan(&sealed); err != nil {
		return nil, err
	}
	return v.OpenGiteaHook(hookBinding(c), sealed)
}

func hookProblem(code int) error {
	switch code {
	case 401:
		return errors.New("Token Gitea non valido. Aggiornalo nelle impostazioni del provider.")
	case 403:
		return errors.New("Accesso negato. Verifica write:repository e i permessi di gestione webhook su Gitea.")
	case 404:
		return errors.New("Repository o webhook non accessibile al token del provider.")
	case 422:
		return errors.New("Gitea ha rifiutato il webhook. Controlla l’URL pubblico e gli eventi supportati.")
	}
	return errors.New("Registrazione del webhook non confermata dal provider Git. Riprova.")
}

// Retry an interrupted creation by matching the exact callback, never by
// repository alone. After a URL change only move the recorded Pilot hook.
func ensureHook(ctx context.Context, g gitAPI, repo projects.Repository, callback, previous string, id int64, key []byte) (int64, error) {
	if g.gitlab {
		return ensureGitLabHook(ctx, g, repo, callback, previous, id, key)
	}
	path := "/repos/" + repo.Name
	var current projects.Repository
	if code := g.call(ctx, "GET", path, nil, &current); code != 200 {
		return 0, hookProblem(code)
	}
	if current != repo {
		return 0, errors.New("L’identità del repository Git è cambiata.")
	}
	path += "/hooks"
	var match int64
	for page := 1; page <= 20; page++ {
		var hooks []remoteHook
		if code := g.call(ctx, "GET", fmt.Sprintf("%s?limit=50&page=%d", path, page), nil, &hooks); code != 200 || hooks == nil {
			return 0, hookProblem(code)
		}
		for _, h := range hooks {
			if h.Config.URL != callback && !(id > 0 && id == h.ID && previous != "" && previous == h.Config.URL) {
				continue
			}
			if h.Type != "gitea" || h.ID < 1 || match != 0 && match != h.ID {
				return 0, errors.New("Webhook in conflitto su Gitea. Controlla la destinazione prima di riprovare.")
			}
			match = h.ID
		}
		if len(hooks) < 50 {
			break
		}
		if page == 20 {
			return 0, errors.New("Elenco webhook Gitea incompleto.")
		}
	}
	data := map[string]any{"active": true, "events": []string{"push", "workflow_run"}, "branch_filter": "*", "config": map[string]string{"url": callback, "content_type": "json", "secret": string(key), "http_method": "post"}}
	method := "POST"
	if match != 0 {
		method = "PATCH"
		path += fmt.Sprintf("/%d", match)
	} else {
		data["type"] = "gitea"
	}
	var saved remoteHook
	code := g.call(ctx, method, path, data, &saved)
	if code != 200 && code != 201 {
		return 0, hookProblem(code)
	}
	if saved.ID <= 0 || match != 0 && saved.ID != match || saved.Type != "gitea" || !saved.Active || saved.Config.URL != callback || saved.Config.ContentType != "json" || !slices.Contains(saved.Events, "push") || !slices.Contains(saved.Events, "workflow_run") {
		return 0, hookProblem(0)
	}
	return saved.ID, nil
}

var hookLock sync.Mutex

func (a api) syncHook(ctx context.Context, v *secrets.Vault, name string) (hookState, error) {
	hookLock.Lock()
	defer hookLock.Unlock()
	c, err := a.project(ctx, name)
	if err != nil || !c.Imported || !c.ValidSource() {
		return hookState{}, errors.New("Progetto importato non disponibile.")
	}
	state, err := a.hookState(ctx, c)
	if err != nil || state.URL == "" {
		return state, err
	}
	origin, gitlab, token, err := a.gitReader(ctx, v)
	defer clear(token)
	if err != nil || gitlab != c.GitLab || origin != c.Origin || len(token) == 0 {
		return hookState{}, errors.New("Verifica il provider Git.")
	}
	// Persist the key before contacting Gitea so retries can reuse it.
	sealed := v.SealGiteaHook(hookBinding(c), []byte(rand.Text()+rand.Text()))
	if _, err = a.db.ExecContext(ctx, "INSERT INTO project_webhooks(project,signing_key) VALUES($1,$2) ON CONFLICT DO NOTHING", name, sealed); err != nil {
		return hookState{}, err
	}
	key, err := a.signingKey(ctx, v, c)
	if err != nil {
		return hookState{}, err
	}
	defer clear(key)
	var id int64
	var previous string
	if err = a.db.QueryRowContext(ctx, "SELECT coalesce(hook_id,0),callback FROM project_webhooks WHERE project=$1", name).Scan(&id, &previous); err != nil {
		return hookState{}, err
	}
	g := gitAPI{gitlab: gitlab, origin: origin, token: string(token), client: gitClient()}
	saved, problem := ensureHook(ctx, g, c.Repository, state.URL, previous, id, key)
	if problem != nil {
		state.Registered = false
		state.Issue = problem.Error()
		_, err = a.db.ExecContext(ctx, "UPDATE project_webhooks SET issue=$2 WHERE project=$1", name, state.Issue)
		return state, err
	}
	_, err = a.db.ExecContext(ctx, `UPDATE project_webhooks SET hook_id=$2,callback=$3,issue='',received_at=CASE WHEN callback=$3 AND hook_id=$2 THEN received_at END WHERE project=$1`, name, saved, state.URL)
	if err != nil {
		return hookState{}, err
	}
	return a.hookState(ctx, c)
}

func (a api) registerHook(v *secrets.Vault) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		state, err := a.syncHook(ctx, v, chi.URLParam(r, "project"))
		if err != nil {
			unavailable(w)
			return
		}
		json.NewEncoder(w).Encode(state)
	}
}

func (a api) syncImportedHooks(v *secrets.Vault) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	configs, err := a.configurations(ctx)
	if err != nil {
		return
	}
	for _, p := range configs {
		if p.Imported && ctx.Err() == nil {
			_, _ = a.syncHook(ctx, v, p.Name)
		}
	}
}

// RegisterProjectHook lets an operator reconcile a project imported before
// automatic registration, without reimporting its deployment policy.
func RegisterProjectHook(ctx context.Context, db *sql.DB, v *secrets.Vault, name string) (hookState, error) {
	return (api{db: db}).syncHook(ctx, v, name)
}
