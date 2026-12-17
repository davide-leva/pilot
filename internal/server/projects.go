package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	"pilot/internal/catalog"
	"pilot/internal/projects"
	"pilot/internal/secrets"
)

func studioPolicy() projects.Policy {
	return projects.Policy{Name: "studio", Host: "pilot-lab-agent", Stack: "studio", Branch: "main", Workflow: "build", Service: "studio", Image: "registry:5000/pilotlab/studio", Secrets: map[string]string{"API_KEY": "secret://studio/api-key"}}
}

func (a api) studio(ctx context.Context) (projects.Connector, error) {
	var id int64
	err := a.db.QueryRowContext(ctx, "SELECT repo_id FROM lab_pushes ORDER BY received_at,repo_id LIMIT 1").Scan(&id)
	policy := studioPolicy()
	policy.Domain, policy.Provider = "release.pilot.test", "npm"
	policy.Port, policy.Publish = 9000, 9000
	policy.Healthcheck, policy.Rollback, policy.Monitor = true, true, true
	return projects.Connector{Policy: policy, Repository: projects.Repository{ID: id, Name: labRepo}, Origin: "http://gitea:3000", Token: os.Getenv("LAB_READER"), InsecureLab: true}, err
}

func (a api) labWorkflow(w http.ResponseWriter, r *http.Request) {
	c, err := a.studio(r.Context())
	if err != nil || chi.URLParam(r, "project") != c.Name {
		fail(w, 404, "Progetto non disponibile")
		return
	}
	a.workflow(w, r, c, []byte(os.Getenv("LAB_HOOK")))
}

func (a api) workflow(w http.ResponseWriter, r *http.Request, c projects.Connector, key []byte) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil || !projects.Signed(data, r.Header.Get("X-Gitea-Signature"), key) {
		fail(w, 403, "Firma non valida")
		return
	}
	if r.Header.Get("X-Gitea-Event") == "push" && !c.InsecureLab {
		var push struct {
			Ref, After string
			Repository projects.Repository
		}
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		if json.Unmarshal(data, &push) != nil || push.Repository != c.Repository || push.Ref != "refs/heads/"+c.Branch || !c.Commit(ctx, push.After) {
			fail(w, 409, "Push non verificato")
			return
		}
		if _, err = a.db.ExecContext(ctx, "INSERT INTO project_pushes(project,origin,repo_id,branch,sha) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING", c.Name, c.Origin, c.Repository.ID, c.Branch, push.After); err != nil {
			unavailable(w)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var e projects.Event
	if r.Header.Get("X-Gitea-Event") != "workflow_run" || json.Unmarshal(data, &e) != nil || e.Repository != c.Repository {
		fail(w, 400, "Evento inatteso")
		return
	}
	if e.Action != "completed" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !c.Accept(e) {
		fail(w, 409, "Il workflow non corrisponde al progetto.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	result, err := a.recordBuild(ctx, c, e)
	if err != nil {
		unavailable(w)
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"status": result})
}

func (a api) recordBuild(ctx context.Context, c projects.Connector, e projects.Event) (string, error) {
	var status string
	args := []any{c.Name, c.Origin, c.Repository.ID, e.Run.ID, e.Run.Attempt}
	const lookup = "SELECT status FROM project_builds WHERE project=$1 AND origin=$2 AND repo_id=$3 AND run_id=$4 AND attempt=$5"
	err := a.db.QueryRowContext(ctx, lookup, args...).Scan(&status)
	if err != sql.ErrNoRows {
		return status, err
	}
	result := c.Verify(ctx, e)
	policy, err := json.Marshal(c.Policy)
	if err != nil {
		return "", err
	}
	_, err = a.db.ExecContext(ctx, `INSERT INTO project_builds(project,origin,repo_id,run_id,attempt,sha,policy,status,digest,issue,irreversible,auto_scope,auto_revision)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,(SELECT revision FROM project_settings WHERE scope=$12 AND allowed AND automatic AND $8='verified')) ON CONFLICT DO NOTHING`, append(args, e.Run.SHA, policy, result.Status, result.Digest, result.Issue, result.Irreversible, scopeOf(c))...)
	if err != nil {
		return "", err
	}
	err = a.db.QueryRowContext(ctx, lookup, args...).Scan(&status)
	return status, err
}

func (a api) builds(ctx context.Context, c projects.Connector) (json.RawMessage, error) {
	policy, err := json.Marshal(c.Policy)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	err = a.db.QueryRowContext(ctx, `SELECT coalesce(json_agg(t),'[]') FROM (
 SELECT run_id,attempt,sha,received_at,status,issue,digest,irreversible,policy=$4::jsonb AS current_policy,policy->>'Image' AS image
 FROM project_builds WHERE project=$1 AND origin=$2 AND repo_id=$3 ORDER BY run_id DESC,attempt DESC LIMIT 30)t`, c.Name, c.Origin, c.Repository.ID, policy).Scan(&raw)
	if err != nil {
		return nil, err
	}
	var rows []map[string]any
	if err = json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row["current_policy"] == true && row["status"] == "verified" {
			digest, _ := row["digest"].(string)
			row["compose"] = c.ResolvedCompose(digest)
		}
	}
	return json.Marshal(rows)
}

func configuredProject(ctx context.Context, v *secrets.Vault, p projects.Configuration) (projects.Connector, error) {
	c := projects.Connector{Policy: p.Policy, Repository: projects.Repository{ID: p.RepoID, Name: p.Repo}, Origin: p.Origin}
	token, err := v.ProjectCredential(ctx, p.Name, "reader")
	if err != nil {
		return c, err
	}
	c.Token = string(token)
	clear(token)
	if p.PrivateRegistry {
		token, err = v.ProjectCredential(ctx, p.Name, "registry")
		c.RegistryToken = string(token)
		clear(token)
	}
	return c, err
}

func (a api) projectHook(v *secrets.Vault) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if catalog.Lab && chi.URLParam(r, "project") == "studio" {
			a.labWorkflow(w, r)
			return
		}
		configs, err := a.configurations(r.Context())
		if err != nil {
			unavailable(w)
			return
		}
		for _, p := range configs {
			if p.Name != chi.URLParam(r, "project") {
				continue
			}
			key, err := v.ProjectCredential(r.Context(), p.Name, "hook")
			if err != nil {
				unavailable(w)
				return
			}
			defer clear(key)
			c, err := configuredProject(r.Context(), v, p)
			if err != nil {
				unavailable(w)
				return
			}
			a.workflow(w, r, c, key)
			return
		}
		fail(w, 404, "Progetto non disponibile")
	}
}
