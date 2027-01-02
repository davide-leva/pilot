package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"pilot/internal/projects"
)

func gitLabPath(id int64) string { return fmt.Sprintf("/projects/%d", id) }

func (g gitAPI) gitLabProject(ctx context.Context, repo projects.Repository) (projects.GitLabProject, error) {
	var p projects.GitLabProject
	if g.call(ctx, "GET", gitLabPath(repo.ID), nil, &p) != 200 || !p.Matches(repo) {
		return p, errors.New("GitLab non conferma l’identità del progetto.")
	}
	return p, nil
}

type gitLabHook struct {
	ID       int64
	URL      string
	Push     bool `json:"push_events"`
	Pipeline bool `json:"pipeline_events"`
	SSL      bool `json:"enable_ssl_verification"`
}

func ensureGitLabHook(ctx context.Context, g gitAPI, repo projects.Repository, callback, previous string, id int64, key []byte) (int64, error) {
	if _, err := g.gitLabProject(ctx, repo); err != nil {
		return 0, err
	}
	path := gitLabPath(repo.ID) + "/hooks"
	var match int64
	for page := 1; page <= 20; page++ {
		var hooks []gitLabHook
		if g.call(ctx, "GET", fmt.Sprintf("%s?per_page=100&page=%d", path, page), nil, &hooks) != 200 || hooks == nil {
			return 0, errors.New("Verifica i permessi di gestione webhook su GitLab.")
		}
		for _, h := range hooks {
			if h.URL != callback && !(id > 0 && id == h.ID && h.URL == previous) {
				continue
			}
			if h.ID < 1 || match != 0 {
				return 0, errors.New("Webhook GitLab in conflitto.")
			}
			match = h.ID
		}
		if len(hooks) < 100 {
			break
		}
		if page == 20 {
			return 0, errors.New("Elenco webhook GitLab incompleto.")
		}
	}
	method, status := "POST", 201
	if match > 0 {
		method, status = "PUT", 200
		path += fmt.Sprintf("/%d", match)
	}
	data := object{"url": callback, "token": string(key), "push_events": true, "pipeline_events": true, "enable_ssl_verification": true}
	var saved gitLabHook
	if g.call(ctx, method, path, data, &saved) != status || saved.ID <= 0 || match != 0 && saved.ID != match || saved.URL != callback || !saved.Push || !saved.Pipeline || !saved.SSL {
		return 0, errors.New("GitLab non ha confermato il webhook. Controlla URL, certificato e permessi.")
	}
	return saved.ID, nil
}

func (g gitAPI) removeGitLabHook(ctx context.Context, repo projects.Repository, id int64, callback string) bool {
	if _, err := g.gitLabProject(ctx, repo); err != nil {
		return false
	}
	path := fmt.Sprintf("%s/hooks/%d", gitLabPath(repo.ID), id)
	var hook gitLabHook
	if g.call(ctx, "GET", path, nil, &hook) != 200 || hook.ID != id || hook.URL != callback {
		return false
	}
	status := g.call(ctx, "DELETE", path, nil, nil)
	return status == 200 || status == 204
}

func (a api) gitLabWorkflow(w http.ResponseWriter, r *http.Request, c projects.Connector, data []byte) {
	var event struct {
		Kind       string `json:"object_kind"`
		Ref, After string
		Project    projects.GitLabProject
		Pipeline   struct {
			ID                       int64
			SHA, Ref, Status, Source string
			Tag                      bool
		} `json:"object_attributes"`
	}
	if json.Unmarshal(data, &event) != nil || !event.Project.Matches(c.Repository) {
		fail(w, 409, "Progetto GitLab non verificato")
		return
	}
	ctx := r.Context()
	switch r.Header.Get("X-Gitlab-Event") {
	case "Push Hook":
		if event.Kind != "push" || event.Ref != "refs/heads/"+c.Branch || event.After == "0000000000000000000000000000000000000000" {
			w.WriteHeader(204)
			return
		}
		a.recordPush(w, ctx, c, event.After)
	case "Pipeline Hook":
		p := event.Pipeline
		if event.Kind != "pipeline" || p.Ref != c.Branch || p.Tag || p.Source != "push" || (p.Status != "success" && p.Status != "failed" && p.Status != "canceled") {
			w.WriteHeader(204)
			return
		}
		e, ok := c.GitLabEvent(ctx, p.ID)
		if !ok || e.Run.SHA != p.SHA || e.Run.Conclusion != p.Status {
			fail(w, 409, "Pipeline o job GitLab non confermato")
			return
		}
		status, err := a.recordBuild(ctx, c, e)
		if err != nil {
			unavailable(w)
			return
		}
		json.NewEncoder(w).Encode(object{"status": status})
	default:
		fail(w, 400, "Evento GitLab inatteso")
	}
}

func checkGitLabBuild(ctx context.Context, db *sql.DB, g gitAPI, c projects.Connector) (map[string]any, error) {
	if _, err := g.gitLabProject(ctx, c.Repository); err != nil {
		return nil, err
	}
	path := gitLabPath(c.Repository.ID)
	var head projects.Branch
	if g.call(ctx, "GET", path+"/repository/branches/"+url.PathEscape(c.Branch), nil, &head) != 200 || head.Name != c.Branch || len(head.Commit.ID) != 40 {
		return nil, errors.New("Ramo GitLab non disponibile.")
	}
	var pipelines []struct {
		ID                       int64
		SHA, Status, Ref, Source string
	}
	q := url.Values{"ref": {c.Branch}, "sha": {head.Commit.ID}, "source": {"push"}, "per_page": {"50"}}
	if g.call(ctx, "GET", path+"/pipelines?"+q.Encode(), nil, &pipelines) != 200 {
		return nil, errors.New("Impossibile leggere le pipeline GitLab.")
	}
	out := map[string]any{"sha": head.Commit.ID, "tasks_http": 200, "artifacts_http": 200}
	for _, p := range pipelines {
		if p.SHA != head.Commit.ID || p.Ref != c.Branch || p.Source != "push" {
			continue
		}
		if out["status"] == nil {
			out["status"] = p.Status
			out["number"] = p.ID
		}
		if p.Status != "success" {
			continue
		}
		e, ok := c.GitLabEvent(ctx, p.ID)
		if !ok || e.Run.SHA != head.Commit.ID || e.Run.Conclusion != "success" {
			continue
		}
		result := c.Verify(ctx, e)
		out["release"], out["issue"], out["artifact_run"] = result.Status, result.Issue, p.ID
		if result.Status == "verified" {
			if err := (api{db: db}).saveCheckedBuild(ctx, c, e.Run, result); err != nil {
				return nil, err
			}
		}
		break
	}
	return out, nil
}
