package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"pilot/internal/projects"
	"pilot/internal/secrets"
)

func (a api) unlinkProject(v *secrets.Vault) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := chi.URLParam(r, "project")
		ctx := r.Context()
		hookLock.Lock()
		defer hookLock.Unlock()
		c, err := a.project(ctx, name)
		if err != nil || !c.Imported || !c.ValidSource() || r.Header.Get("If-Match") != scopeOf(c) {
			fail(w, 409, "Il progetto non è più disponibile o è cambiato. Aggiorna i repository.")
			return
		}
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			unavailable(w)
			return
		}
		defer tx.Rollback()
		var raw []byte
		var hook int64
		var callback string
		err = tx.QueryRowContext(ctx, `SELECT p.config,coalesce(h.hook_id,0),coalesce(h.callback,'')
    FROM project_configs p LEFT JOIN project_webhooks h ON h.project=p.name
    WHERE p.name=$1 FOR UPDATE OF p`, name).Scan(&raw, &hook, &callback)
		if err != nil && err != sql.ErrNoRows {
			unavailable(w)
			return
		}
		var stored projects.Configuration
		if err != nil || json.Unmarshal(raw, &stored) != nil || !stored.Imported || stored.RepoID != c.Repository.ID || stored.Repo != c.Repository.Name || stored.Origin != c.Origin || scopeOf(projects.Connector{Origin: stored.Origin, Repository: c.Repository, Policy: stored.Policy}) != scopeOf(c) {
			fail(w, 409, "Il progetto importato è cambiato. Aggiorna i repository.")
			return
		}
		// Serialize with the automatic deployment worker before testing for active jobs.
		if _, err = tx.ExecContext(ctx, "SELECT 1 FROM project_builds WHERE project=$1 FOR UPDATE", name); err != nil {
			unavailable(w)
			return
		}
		if _, err = tx.ExecContext(ctx, "SELECT 1 FROM deployments WHERE project=$1 FOR UPDATE", name); err != nil {
			unavailable(w)
			return
		}
		var active bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM deployments WHERE project=$1 AND state IN ('queued','running'))`, name).Scan(&active)
		if err != nil {
			unavailable(w)
			return
		}
		if active {
			fail(w, 409, "Attendi la conclusione del deploy prima di scollegare il progetto.")
			return
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM project_settings WHERE project=$1 OR scope=$2 OR scope IN (
    SELECT scope FROM deployments WHERE project=$1 UNION SELECT auto_scope FROM project_builds WHERE project=$1)`, name, scopeOf(c)); err != nil {
			unavailable(w)
			return
		}
		for _, q := range []string{
			"DELETE FROM deployments WHERE project=$1 AND state NOT IN ('queued','running')",
			"DELETE FROM project_builds WHERE project=$1",
			"DELETE FROM project_pushes WHERE project=$1",
		} {
			if _, err = tx.ExecContext(ctx, q, name); err != nil {
				unavailable(w)
				return
			}
		}
		result, err := tx.ExecContext(ctx, "DELETE FROM project_configs WHERE name=$1 AND NOT EXISTS(SELECT FROM deployments WHERE project=$1)", name)
		if err != nil {
			unavailable(w)
			return
		}
		if n, _ := result.RowsAffected(); n != 1 {
			fail(w, 409, "Deploy in corso. Riprova più tardi.")
			return
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", ctx.Value(userKey{}), "Project unlinked and deleted · "+name); err != nil || tx.Commit() != nil {
			unavailable(w)
			return
		}
		// The signing key was revoked by the cascade. Never delete an unrelated
		// remote hook, even if a repository was renamed or recreated.
		warning := ""
		if hook > 0 {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
			defer cancel()
			if !a.removeProjectHook(cleanup, v, c, hook, callback) {
				warning = fmt.Sprintf("Webhook Git #%d non rimosso. Controlla i webhook di %s.", hook, c.Repository.Name)
			}
		}
		json.NewEncoder(w).Encode(map[string]string{"id": name, "warning": warning})
	}
}

func (a api) removeProjectHook(ctx context.Context, v *secrets.Vault, c projects.Connector, id int64, callback string) bool {
	origin, gitlab, token, err := a.gitReader(ctx, v)
	defer clear(token)
	if err != nil || gitlab != c.GitLab || origin != c.Origin || len(token) == 0 || callback == "" {
		return false
	}
	g := gitAPI{gitlab: gitlab, origin: origin, token: string(token), client: gitClient()}
	if gitlab {
		return g.removeGitLabHook(ctx, c.Repository, id, callback)
	}
	path := "/repos/" + c.Repository.Name
	var repo projects.Repository
	if g.call(ctx, "GET", path, nil, &repo) != 200 || repo != c.Repository {
		return false
	}
	path += fmt.Sprintf("/hooks/%d", id)
	var hook remoteHook
	if g.call(ctx, "GET", path, nil, &hook) != 200 || hook.ID != id || hook.Config.URL != callback || hook.Type != "gitea" {
		return false
	}
	return g.call(ctx, "DELETE", path, nil, nil) == http.StatusNoContent
}
