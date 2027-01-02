package server

import (
	"context"
	"encoding/json"
	"net/http"
	"pilot/internal/projects"
	"pilot/internal/secrets"
	"time"
)

type importRequest struct {
	Repo        string `json:"repo"`
	GitLab      *bool  `json:"gitlab"`
	Automatic   bool   `json:"automatic"`
	RepoID      int64  `json:"repo_id"`
	Branch      string `json:"branch"`
	Environment string `json:"environment"`
	SHA         string `json:"sha"`
}

func (a api) repositoryImport(v *secrets.Vault, save bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in importRequest
		if !bodyJSON(w, r, &in) || in.RepoID <= 0 || save && (in.Environment == "" || in.SHA == "" || in.Branch == "") {
			fail(w, 400, "Seleziona repository, ramo e ambiente.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		origin, gitlab, token, err := a.gitReader(ctx, v)
		defer clear(token)
		index := repositoryIndex{GitLab: gitlab, Origin: origin}
		if err != nil || index.fetch(ctx, string(token)) != nil {
			fail(w, 502, "Verifica l’accesso al provider Git.")
			return
		}
		c := projects.Connector{Policy: projects.Policy{GitLab: gitlab}, Origin: origin, Token: string(token)}
		for _, item := range index.Items {
			if item.ID == in.RepoID {
				c.Repository = projects.Repository{ID: item.ID, Name: item.Name}
				break
			}
		}
		if in.GitLab != nil && *in.GitLab != gitlab || in.Repo != "" && in.Repo != origin+"/"+c.Repository.Name {
			fail(w, 409, "Provider cambiato. Aggiorna i repository.")
			return
		}
		if !c.ValidSource() {
			fail(w, 404, "Repository Git HTTPS non disponibile.")
			return
		}
		branches, err := c.Branches(ctx)
		if err != nil {
			fail(w, 502, "Impossibile leggere i rami dal provider Git.")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if in.Branch == "" {
			json.NewEncoder(w).Encode(map[string]any{"branches": branches})
			return
		}
		for _, b := range branches {
			if b.Name != in.Branch {
				continue
			}
			if save && in.SHA != b.Commit.ID {
				break
			}
			envs, err := c.Environments(ctx, b.Commit.ID)
			if err != nil {
				fail(w, 422, "Cartella .pilot assente o non leggibile su questo ramo.")
				return
			}
			choices := []projects.Policy{}
			for _, env := range envs {
				if save && env != in.Environment {
					continue
				}
				cfg, err := c.Import(ctx, b, env)
				if err != nil {
					continue
				}
				if save {
					a.saveImport(w, r, cfg, v, in.Automatic)
					return
				}
				choices = append(choices, cfg.Policy)
			}
			if ctx.Err() != nil {
				fail(w, 504, "Tempo di lettura Git scaduto.")
				return
			}
			if save || len(choices) == 0 {
				fail(w, 422, "Nessun ambiente valido. Controlla pilot.yml e compose.yml in .pilot/<ambiente> e il ramo del trigger.")
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"choices": choices, "sha": b.Commit.ID})
			return
		}
		fail(w, 409, "Il ramo è cambiato o non è disponibile. Aggiorna la selezione.")
	}
}
