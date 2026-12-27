package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"pilot/internal/catalog"
	"pilot/internal/projects"
	"strconv"
	"strings"
	"time"

	"pilot/internal/secrets"
)

type repositorySummary struct {
	ID      int64  `json:"id"`
	Name    string `json:"full_name"`
	Branch  string `json:"default_branch"`
	Private bool   `json:"private"`
}
type repositoryProject struct {
	ID          string `json:"id"`
	Repo        string `json:"repo"`
	RepoID      int64  `json:"repo_id"`
	Branch      string `json:"branch"`
	Environment string `json:"environment,omitempty"`
	Scope       string `json:"scope,omitempty"`
}
type repositoryIndex struct {
	Projects []repositoryProject `json:"projects"`
	Warning  string              `json:"warning,omitempty"`

	Origin  string              `json:"origin"`
	Items   []repositorySummary `json:"items"`
	Partial bool                `json:"partial"`
}

func (a api) giteaReader(ctx context.Context, v *secrets.Vault) (string, []byte, error) {
	// Keep the saved provider and its credential paired during reconfiguration.
	settingLock.Lock()
	var origin string
	err := a.db.QueryRowContext(ctx, "SELECT COALESCE(settings->>'PILOT_GITEA_URL','') FROM pilot_setup").Scan(&origin)
	var token []byte
	if err == nil && origin != "" {
		token, err = v.GiteaToken(ctx)
	}
	settingLock.Unlock()
	return origin, token, err
}

func (a api) repositories(v *secrets.Vault) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		origin, token, err := a.giteaReader(ctx, v)
		defer clear(token)
		index := repositoryIndex{Origin: origin, Items: []repositorySummary{}, Projects: []repositoryProject{}}
		if err != nil {
			index.Warning = "Impossibile leggere la configurazione Gitea."
		}
		configs, err := a.configurations(ctx)
		if err != nil {
			unavailable(w)
			return
		}
		for _, p := range configs {
			row := repositoryProject{ID: p.Name, Repo: p.Origin + "/" + p.Repo, RepoID: p.RepoID, Branch: p.Branch, Environment: p.Environment}
			if p.Imported {
				row.Scope = scopeOf(projects.Connector{Policy: p.Policy, Origin: p.Origin, Repository: projects.Repository{ID: p.RepoID, Name: p.Repo}})
			}
			index.Projects = append(index.Projects, row)
		}
		if catalog.Lab {
			c, e := a.studio(ctx)
			if e == nil {
				index.Projects = append(index.Projects, repositoryProject{ID: c.Name, Repo: "http://127.0.0.1:8191/" + c.Repository.Name, RepoID: c.Repository.ID, Branch: c.Branch})
			} else if e != sql.ErrNoRows {
				unavailable(w)
				return
			}
		}
		if origin != "" && index.Warning == "" {
			if err := index.fetch(ctx, string(token)); err != nil {
				index.Warning = err.Error()
				index.Items = []repositorySummary{}
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(index)
	}
}

func (index *repositoryIndex) fetch(ctx context.Context, token string) error {
	u, err := url.Parse(index.Origin)
	if err != nil || !secureEndpoint(index.Origin) || u.Path != "" || token == "" {
		return errors.New("Verifica l’origine Gitea e il token nelle impostazioni.")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	failed := errors.New("Impossibile leggere i repository Gitea. Verifica la connessione.")
	seen := map[int64]bool{}
	for page := 1; page <= 20; page++ {
		req, err := http.NewRequestWithContext(ctx, "GET", index.Origin+"/api/v1/user/repos?limit=50&page="+strconv.Itoa(page), nil)
		if err != nil {
			return failed
		}
		req.Header.Set("Authorization", "token "+token)
		res, err := client.Do(req)
		if err != nil {
			return failed
		}
		var items []repositorySummary
		err = json.NewDecoder(http.MaxBytesReader(nil, res.Body, 4<<20)).Decode(&items)
		res.Body.Close()
		if res.StatusCode == 401 || res.StatusCode == 403 {
			return errors.New("Gitea ha negato l’accesso. Verifica il token e i permessi di lettura.")
		}
		if res.StatusCode != 200 || err != nil || items == nil {
			return failed
		}
		before := len(index.Items)
		for _, item := range items {
			if !seen[item.ID] && item.ID > 0 {
				seen[item.ID] = true
				index.Items = append(index.Items, item)
			}
		}
		// Never forward the token to a URL supplied in a pagination header.
		link := res.Header.Get("Link")
		total, _ := strconv.Atoi(res.Header.Get("X-Total-Count"))
		if len(items) == 0 || (!strings.Contains(link, `rel="next"`) && total <= len(index.Items) && (len(items) < 50 || link != "" || total > 0)) {
			return nil
		}
		if before == len(index.Items) {
			break
		}
	}
	index.Partial = true
	return nil
}
