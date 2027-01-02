package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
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
	GitLab      bool   `json:"gitlab,omitempty"`
	ID          string `json:"id"`
	Repo        string `json:"repo"`
	RepoID      int64  `json:"repo_id"`
	Branch      string `json:"branch"`
	Environment string `json:"environment,omitempty"`
	Scope       string `json:"scope,omitempty"`
}
type repositoryIndex struct {
	GitLab   bool                `json:"gitlab,omitempty"`
	Projects []repositoryProject `json:"projects"`
	Warning  string              `json:"warning,omitempty"`

	Origin  string              `json:"origin"`
	Items   []repositorySummary `json:"items"`
	Partial bool                `json:"partial"`
}

const gitSettings = `coalesce(settings->>'PILOT_GIT_PROVIDER','gitea')='gitlab',
 coalesce(settings->>(CASE WHEN settings->>'PILOT_GIT_PROVIDER'='gitlab' THEN 'PILOT_GITLAB_URL' ELSE 'PILOT_GITEA_URL' END),'')`

func (a api) gitReader(ctx context.Context, v *secrets.Vault) (string, bool, []byte, error) {
	// Keep the saved provider and its credential paired during reconfiguration.
	settingLock.Lock()
	var origin string
	var gitlab bool
	err := a.db.QueryRowContext(ctx, "SELECT "+gitSettings+" FROM pilot_setup").Scan(&gitlab, &origin)
	var token []byte
	if err == nil && origin != "" {
		if gitlab {
			token, err = v.GitLabToken(ctx)
		} else {
			token, err = v.GiteaToken(ctx)
		}
	}
	settingLock.Unlock()
	return origin, gitlab, token, err
}

func (a api) repositories(v *secrets.Vault) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		origin, gitlab, token, err := a.gitReader(ctx, v)
		defer clear(token)
		index := repositoryIndex{GitLab: gitlab, Origin: origin, Items: []repositorySummary{}, Projects: []repositoryProject{}}
		if err != nil {
			index.Warning = "Impossibile leggere la configurazione Git."
		}
		configs, err := a.configurations(ctx)
		if err != nil {
			unavailable(w)
			return
		}
		for _, p := range configs {
			row := repositoryProject{GitLab: p.GitLab, ID: p.Name, Repo: p.Origin + "/" + p.Repo, RepoID: p.RepoID, Branch: p.Branch, Environment: p.Environment}
			if p.Imported {
				row.Scope = scopeOf(projects.Connector{Policy: p.Policy, Origin: p.Origin, Repository: projects.Repository{ID: p.RepoID, Name: p.Repo}})
			}
			index.Projects = append(index.Projects, row)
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
		return errors.New("Verifica l’origine Git e il token nelle impostazioni.")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	failed := errors.New("Impossibile leggere i repository Git. Verifica la connessione.")
	seen := map[int64]bool{}
	for page := 1; page <= 20; page++ {
		path, auth := "/api/v1/user/repos?limit=50&page=", "token "
		if index.GitLab {
			path, auth = "/api/v4/projects?membership=true&simple=true&per_page=50&page=", "Bearer "
		}
		req, err := http.NewRequestWithContext(ctx, "GET", index.Origin+path+strconv.Itoa(page), nil)
		if err != nil {
			return failed
		}
		req.Header.Set("Authorization", auth+token)
		res, err := client.Do(req)
		if err != nil {
			return failed
		}
		var items []repositorySummary
		dec := json.NewDecoder(http.MaxBytesReader(nil, res.Body, 8<<20))
		if index.GitLab {
			var batch []struct {
				ID         int64
				Name       string `json:"path_with_namespace"`
				Branch     string `json:"default_branch"`
				Visibility string
			}
			err = dec.Decode(&batch)
			if batch != nil {
				items = make([]repositorySummary, 0, len(batch))
			}
			for _, p := range batch {
				items = append(items, repositorySummary{ID: p.ID, Name: p.Name, Branch: p.Branch, Private: p.Visibility != "public"})
			}
		} else {
			err = dec.Decode(&items)
		}
		res.Body.Close()
		if res.StatusCode == 401 || res.StatusCode == 403 {
			return errors.New("Il provider Git ha negato l’accesso. Verifica il token e i permessi di lettura.")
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
