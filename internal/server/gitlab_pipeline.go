package server

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"text/template"

	"pilot/internal/projects"
)

//go:embed gitlab-ci.yml.tmpl
var gitLabSource string
var gitLabTemplate = template.Must(template.New("gitlab").Parse(gitLabSource))
var registryPrefix = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(:[0-9]+)?(/[a-z0-9_][a-z0-9._-]*)+$`)

func (p pipelineInput) gitLabPipeline(ctx context.Context, g gitAPI, apply bool) (map[string]string, error) {
	c := projects.Connector{Origin: p.Origin, Repository: projects.Repository{ID: p.RepoID, Name: p.Repo}, Policy: projects.Policy{GitLab: true}}
	invalid := errors.New("Verifica progetto, ramo, nome del job e parametri della build GitLab.")
	if !c.ValidSource() || p.RepoID <= 0 || p.CreateOrg || p.Password != "" || p.AdminToken != "" {
		return nil, invalid
	}
	switch p.Workflow {
	case "image", "services", "stages", "types", "before_script", "after_script", "variables", "cache", "include", "workflow", "default", "spec", "pages":
		return nil, invalid
	}
	test, ok := p.buildOptions()
	if !ok || p.Runner != "" && !pipelineSlug.MatchString(p.Runner) {
		return nil, invalid
	}
	for _, part := range strings.Split(p.Branch, "/") {
		if !pipelineSlug.MatchString(part) || strings.Contains(part, "..") {
			return nil, invalid
		}
	}
	project, err := g.gitLabProject(ctx, c.Repository)
	if err != nil {
		return nil, err
	}
	prefix := strings.ToLower(project.Registry)
	if project.Archived || !registryPrefix.MatchString(prefix) {
		return nil, errors.New("Verifica che il progetto GitLab sia attivo e il Container Registry abilitato.")
	}
	var workflow bytes.Buffer
	if err := gitLabTemplate.Execute(&workflow, workflowData{pipelineInput: p, Test: test}); err != nil {
		return nil, err
	}
	result := map[string]string{"image": prefix + "/" + p.Package, "workflow": workflow.String()}
	if !apply {
		return result, nil
	}
	repo := gitLabPath(p.RepoID)
	var base projects.Branch
	if g.call(ctx, "GET", repo+"/repository/branches/"+url.PathEscape(p.Branch), nil, &base) != 200 || base.Name != p.Branch || len(base.Commit.ID) != 40 {
		return nil, errors.New("Ramo GitLab non disponibile.")
	}
	if g.call(ctx, "GET", repo+"/repository/files/.gitlab-ci.yml?ref="+url.QueryEscape(base.Commit.ID), nil, nil) != 404 {
		return nil, errors.New("Impossibile creare .gitlab-ci.yml. Verifica i permessi o integra l’anteprima nel file esistente.")
	}
	branch := "pilot-ci-" + strings.ToLower(rand.Text()[:12])
	title := "Pilot CI · " + p.Workflow
	commit := object{"branch": branch, "start_sha": base.Commit.ID, "commit_message": title, "actions": []object{{"action": "create", "file_path": ".gitlab-ci.yml", "content": workflow.String()}}}
	if g.call(ctx, "POST", repo+"/repository/commits", commit, nil) != 201 {
		return nil, errors.New("Creazione del ramo GitLab non confermata. Verifica i permessi di scrittura.")
	}
	var mr struct {
		URL string `json:"web_url"`
	}
	if g.call(ctx, "POST", repo+"/merge_requests", object{"source_branch": branch, "target_branch": p.Branch, "title": title, "remove_source_branch": true}, &mr) != 201 || !strings.HasPrefix(mr.URL, p.Origin+"/"+p.Repo+"/-/merge_requests/") {
		return nil, errors.New("Merge request non confermata. Controlla il ramo " + branch + " su GitLab.")
	}
	return map[string]string{"pull": mr.URL}, nil
}
