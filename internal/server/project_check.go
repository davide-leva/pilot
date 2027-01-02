package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-chi/chi/v5"
	"net/http"
	"net/url"
	"pilot/internal/projects"
	"pilot/internal/secrets"
	"strings"
	"time"
)

// CheckBuild recovers a release at branch HEAD. It cannot enqueue an automatic deployment.
func CheckBuild(ctx context.Context, db *sql.DB, v *secrets.Vault, name string) (map[string]any, error) {
	a := api{db: db}
	c, err := a.project(ctx, name)
	if err != nil || !c.Imported || !c.ValidSource() {
		return nil, errors.New("Progetto importato non disponibile.")
	}
	origin, gitlab, token, err := a.gitReader(ctx, v)
	defer clear(token)
	if err != nil || gitlab != c.GitLab || origin != c.Origin || len(token) == 0 {
		return nil, errors.New("Controlla il provider Git usato per importare il progetto.")
	}
	g := gitAPI{gitlab: gitlab, origin: origin, token: string(token), client: gitClient()}
	if gitlab {
		c.Token = g.token
		return checkGitLabBuild(ctx, db, g, c)
	}
	path := "/repos/" + c.Repository.Name
	var repo projects.Repository
	if g.call(ctx, "GET", path, nil, &repo) != 200 || repo != c.Repository {
		return nil, errors.New("Il provider Git non conferma il repository.")
	}
	var tasks struct {
		Runs []struct {
			Workflow      string `json:"workflow_id"`
			Branch        string `json:"head_branch"`
			SHA           string `json:"head_sha"`
			Number        int64  `json:"run_number"`
			Status, Event string
		} `json:"workflow_runs"`
	}
	var artifacts struct {
		Items []struct {
			Name    string
			Expired bool
			Run     struct {
				ID  int64
				SHA string `json:"head_sha"`
			} `json:"workflow_run"`
		} `json:"artifacts"`
	}
	out := map[string]any{}
	out["tasks_http"] = g.call(ctx, "GET", path+"/actions/tasks?limit=50", nil, &tasks)
	out["artifacts_http"] = g.call(ctx, "GET", path+"/actions/artifacts?name=pilot-release&limit=50", nil, &artifacts)
	var head struct{ Commit struct{ ID string } }
	if g.call(ctx, "GET", path+"/branches/"+url.PathEscape(c.Branch), nil, &head) != 200 || len(head.Commit.ID) != 40 {
		return nil, errors.New("Ramo non disponibile su Gitea.")
	}
	out["sha"] = head.Commit.ID
	for _, task := range tasks.Runs {
		if task.SHA != head.Commit.ID || task.Event != "push" || strings.TrimPrefix(task.Branch, "refs/heads/") != c.Branch {
			continue
		}
		out["workflow"] = task.Workflow
		if task.Workflow != c.Workflow+".yml" {
			continue
		}
		out["number"], out["status"] = task.Number, task.Status
		break
	}
	for _, item := range artifacts.Items {
		if item.Name != "pilot-release" || item.Run.SHA != head.Commit.ID || item.Expired {
			continue
		}

		var r projects.Run
		if g.call(ctx, "GET", fmt.Sprintf("%s/actions/runs/%d", path, item.Run.ID), nil, &r) != 200 || r.ID != item.Run.ID || r.SHA != head.Commit.ID {
			continue
		}
		event := projects.Event{Action: "completed", Repository: repo, Run: r}
		event.Workflow.Path = ".gitea/workflows/" + c.Workflow + ".yml"
		if !c.Accept(event) {
			continue
		}
		out["artifact_run"] = item.Run.ID
		c.Token = g.token
		result := c.Verify(ctx, event)
		out["release"] = result.Status
		out["issue"] = result.Issue
		if result.Status == "verified" {
			if err := a.saveCheckedBuild(ctx, c, r, result); err != nil {
				return nil, err
			}
		}

		break
	}
	return out, nil
}

func (a api) checkBuild(v *secrets.Vault) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		result, err := CheckBuild(ctx, a.db, v, chi.URLParam(r, "project"))
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		json.NewEncoder(w).Encode(result)
	}
}

// A manual recovery can repair a previously blocked verification of the same
// immutable run. Never replace a verified release or copy automatic grants.
func (a api) saveCheckedBuild(ctx context.Context, c projects.Connector, r projects.Run, result projects.Result) error {
	policy, _ := json.Marshal(c.Policy)
	pins, _ := json.Marshal(result.Digests)
	saved, err := a.db.ExecContext(ctx, `INSERT INTO project_builds(project,origin,repo_id,run_id,attempt,sha,policy,status,digest,digests,irreversible)
 VALUES($1,$2,$3,$4,$5,$6,$7,'verified',$8,$9,$10)
 ON CONFLICT(project,origin,repo_id,run_id,attempt) DO UPDATE SET status='verified',digest=excluded.digest,digests=excluded.digests,irreversible=excluded.irreversible,issue='',auto_revision=NULL
 WHERE project_builds.status='blocked' AND project_builds.policy=excluded.policy AND project_builds.sha=excluded.sha`, c.Name, c.Origin, c.Repository.ID, r.ID, r.Attempt, r.SHA, policy, result.Digest, pins, result.Irreversible)
	if err != nil {
		return errors.New("Salvataggio della release non riuscito.")
	}
	if n, err := saved.RowsAffected(); err != nil || n == 0 {
		var same bool
		if err := a.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM project_builds WHERE project=$1 AND origin=$2 AND repo_id=$3 AND run_id=$4 AND attempt=$5 AND sha=$6 AND policy=$7 AND status='verified' AND digests=$8)`, c.Name, c.Origin, c.Repository.ID, r.ID, r.Attempt, r.SHA, policy, pins).Scan(&same); err != nil || !same {
			return errors.New("Esecuzione già registrata con dati diversi. Avvia una nuova build.")
		}
	}
	return nil
}
