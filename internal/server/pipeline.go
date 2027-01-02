package server

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"text/template"
	"time"

	"pilot/internal/secrets"
)

//go:embed pipeline.yml.tmpl
var pipelineSource string

var workflowTemplate = template.Must(template.New("pipeline").Funcs(template.FuncMap{
	"secrets": func(key string) string { return "{{ secrets." + key + " }}" },
}).Parse(pipelineSource))

type pipelineInput struct {
	GitLab                                                                        bool
	Origin, Repo, Branch, Workflow, Runner, Dockerfile, Context, Platform, Checks string
	RepoID                                                                        int64
	Org, Package, User, Password, OTP, AdminToken                                 string
	CreateOrg, Latest                                                             bool
	Visibility                                                                    string
}
type workflowData struct {
	pipelineInput
	Image, Registry, Secret, Test string
}

var pipelineSlug = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,99}$`)
var pipelinePath = regexp.MustCompile(`^([a-zA-Z0-9_.][a-zA-Z0-9_.-]*/)*[a-zA-Z0-9_.][a-zA-Z0-9_.-]*$`)
var packageSlug = regexp.MustCompile(`^[a-z0-9]+([._-][a-z0-9]+)*$`)

var pipelineTests = map[string]string{"none": "", "go": "go test ./...", "npm": "npm ci && npm test", "make": "make test"}

func (p pipelineInput) buildOptions() (string, bool) {
	test, ok := pipelineTests[p.Checks]
	if !ok || !packageSlug.MatchString(p.Package) || !pipelineSlug.MatchString(p.Workflow) || (p.Platform != "linux/amd64" && p.Platform != "linux/arm64") || p.Dockerfile == "." {
		return "", false
	}
	for _, path := range []string{p.Context, p.Dockerfile} {
		if !pipelinePath.MatchString(path) || strings.Contains(path, "..") {
			return "", false
		}
	}
	return test, true
}

func (p pipelineInput) render(secret string) (string, string, error) {
	invalid := errors.New("Verifica nomi, percorsi relativi, architettura e organizzazione.")
	u, err := url.Parse(p.Origin)
	owner, repo, ok := strings.Cut(p.Repo, "/")
	test, known := p.buildOptions()
	if err != nil || !secureEndpoint(p.Origin) || p.Origin != "https://"+u.Host || !ok || p.RepoID <= 0 || !known ||
		(p.CreateOrg && p.Visibility != "private" && p.Visibility != "public") ||
		!packageSlug.MatchString(strings.ToLower(p.Org)) {
		return "", "", invalid
	}
	for _, name := range []string{owner, repo, p.Branch, p.Workflow, p.Runner, p.User, p.Org, p.Package} {
		if !pipelineSlug.MatchString(name) || strings.Contains(name, "..") {
			return "", "", invalid
		}
	}
	registry := strings.ToLower(u.Host)
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(:[0-9]+)?$`).MatchString(registry) {
		return "", "", invalid
	}
	image := registry + "/" + strings.ToLower(p.Org) + "/" + p.Package
	var b bytes.Buffer
	err = workflowTemplate.Execute(&b, workflowData{p, image, registry, secret, test})
	return b.String(), image, err
}

type gitAPI struct {
	gitlab                             bool
	origin, token, user, password, otp string
	client                             *http.Client
}

func (g gitAPI) call(ctx context.Context, method, path string, body, out any) int {
	var data []byte
	if body != nil {
		data, _ = json.Marshal(body)
	}
	base, auth := "/api/v1", "token "
	if g.gitlab {
		base, auth = "/api/v4", "Bearer "
	}
	req, err := http.NewRequestWithContext(ctx, method, g.origin+base+path, bytes.NewReader(data))
	if err != nil {
		return 0
	}
	if g.token != "" {
		req.Header.Set("Authorization", auth+g.token)
	} else {
		req.SetBasicAuth(g.user, g.password)
		if g.otp != "" {
			req.Header.Set("X-Gitea-OTP", g.otp)
		}
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := g.client.Do(req)
	if err != nil {
		return 0
	}
	defer res.Body.Close()
	if out != nil && res.StatusCode >= 200 && res.StatusCode < 300 && json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(out) != nil {
		return 0
	}
	return res.StatusCode
}

func gitClient() *http.Client {
	return &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (a api) organizations(v *secrets.Vault) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		origin, gitlab, token, err := a.gitReader(ctx, v)
		defer clear(token)
		if err != nil || !secureEndpoint(origin) || len(token) == 0 {
			unavailable(w)
			return
		}
		g := gitAPI{gitlab: gitlab, origin: origin, token: string(token), client: gitClient()}
		names := []string{}
		for page := 1; page <= 20; page++ {
			var items []struct {
				Username, Name string
				FullPath       string `json:"full_path"`
			}
			route := "/user/orgs?limit=50&page="
			if gitlab {
				route = "/groups?per_page=50&page="
			}
			if g.call(ctx, "GET", route+strconv.Itoa(page), nil, &items) != 200 {
				fail(w, 502, "Verifica i permessi di lettura delle organizzazioni. Puoi inserire il nome manualmente.")
				return
			}
			for _, item := range items {
				name := item.Username
				if gitlab {
					name = item.FullPath
				}
				if name == "" {
					name = item.Name
				}
				if name != "" {
					names = append(names, name)
				}
			}
			if len(items) < 50 {
				break
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(names)
	}
}

func (a api) pipeline(v *secrets.Vault, apply bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p pipelineInput
		if !bodyJSON(w, r, &p) {
			fail(w, 400, "Configurazione non valida.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 50*time.Second)
		defer cancel()
		origin, gitlab, token, err := a.gitReader(ctx, v)
		defer clear(token)
		if err != nil || origin != p.Origin || gitlab != p.GitLab || origin == "" {
			fail(w, 409, "Provider cambiato. Aggiorna i repository.")
			return
		}
		if gitlab {
			result, err := p.gitLabPipeline(ctx, gitAPI{origin: origin, gitlab: true, token: string(token), client: gitClient()}, apply)
			if err != nil {
				fail(w, 422, err.Error())
				return
			}
			json.NewEncoder(w).Encode(result)
			return
		}
		suffix := strings.ToUpper(rand.Text()[:12])
		if !apply {
			suffix = "PREVIEW"
		}
		key := "PILOT_PUSH_" + suffix
		workflow, image, err := p.render(key)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if !apply {
			json.NewEncoder(w).Encode(map[string]string{"workflow": workflow, "image": image})
			return
		}
		if p.Password == "" {
			fail(w, 400, "Inserisci la password Gitea per creare il token.")
			return
		}
		result, err := p.publish(ctx, gitClient(), key, workflow)
		if err != nil {
			fail(w, 502, err.Error())
			return
		}
		json.NewEncoder(w).Encode(result)
	}
}

func (p pipelineInput) publish(ctx context.Context, client *http.Client, key, workflow string) (map[string]string, error) {
	publisher := gitAPI{origin: p.Origin, user: p.User, password: p.Password, otp: p.OTP, client: client}
	admin := publisher
	admin.token = p.AdminToken
	repo := "/repos/" + p.Repo
	var info struct {
		ID          int64
		FullName    string `json:"full_name"`
		Permissions struct{ Admin bool }
		Archived    bool
	}
	if admin.call(ctx, "GET", repo, nil, &info) != 200 || info.ID != p.RepoID || info.FullName != p.Repo || !info.Permissions.Admin || info.Archived {
		return nil, errors.New("Verifica l’identità del repository e l’accesso amministrativo Gitea.")
	}
	var user struct{ Login string }
	if publisher.call(ctx, "GET", "/user", nil, &user) != 200 || !strings.EqualFold(user.Login, p.User) {
		return nil, errors.New("Verifica utente, password e codice OTP di Gitea.")
	}
	contents := repo + "/contents/"
	ref := "?ref=" + url.QueryEscape(p.Branch)
	var dockerfile struct{ Type string }
	if admin.call(ctx, "GET", contents+p.Dockerfile+ref, nil, &dockerfile) != 200 || dockerfile.Type != "file" {
		return nil, errors.New("Dockerfile non trovato sul ramo selezionato.")
	}
	if p.Context != "." {
		var directory []json.RawMessage
		if admin.call(ctx, "GET", contents+p.Context+ref, nil, &directory) != 200 {
			return nil, errors.New("Cartella di build non disponibile.")
		}
	}
	path := contents + ".gitea/workflows/" + p.Workflow + ".yml"
	if admin.call(ctx, "GET", path+ref, nil, nil) != 404 {
		return nil, errors.New("Workflow già presente o non verificabile. Scegli un altro nome.")
	}
	if admin.call(ctx, "GET", repo+"/actions/secrets?limit=1", nil, nil) != 200 {
		return nil, errors.New("Verifica Actions e i permessi di gestione dei secret nel repository.")
	}
	note := ""
	if p.CreateOrg {
		if publisher.call(ctx, "POST", "/orgs", map[string]string{"username": p.Org, "visibility": p.Visibility}, nil) != 201 {
			return nil, errors.New("Creazione organizzazione non confermata. Verifica nome e permessi in Gitea.")
		}
		note = " Organizzazione creata: " + p.Org + "."
	} else if publisher.call(ctx, "GET", "/orgs/"+p.Org+"/members/"+p.User, nil, nil) != 204 {
		return nil, errors.New("Verifica che l’account del runner sia membro dell’organizzazione.")
	}
	branch := "pilot-" + p.Package + "-" + strings.ToLower(strings.TrimPrefix(key, "PILOT_PUSH_"))
	file := map[string]string{"content": base64.StdEncoding.EncodeToString([]byte(workflow)), "branch": p.Branch, "new_branch": branch, "message": "Configura pubblicazione Pilot per " + p.Package}
	if admin.call(ctx, "POST", path, file, nil) != 201 {
		return nil, errors.New("Creazione del ramo " + branch + " non confermata." + note)
	}
	note += " Ramo: " + branch + "."
	tokens := "/users/" + p.User + "/tokens"
	var created struct {
		ID   int64
		SHA1 string
	}
	status := publisher.call(ctx, "POST", tokens, map[string]any{"name": branch, "scopes": []string{"write:package"}}, &created)
	if status != 201 || created.ID <= 0 || created.SHA1 == "" {
		return nil, errors.New("Token non confermato. Controlla e revoca l’eventuale token " + branch + " in Gitea." + note)
	}
	secretPath := repo + "/actions/secrets/" + key
	status = admin.call(ctx, "PUT", secretPath, map[string]string{"data": created.SHA1}, nil)
	if status != 201 && status != 204 {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if publisher.call(cleanup, "DELETE", tokens+"/"+strconv.FormatInt(created.ID, 10), nil, nil) == 204 {
			note += " Token revocato."
		} else {
			note += " Revoca il token " + branch + " in Gitea."
		}
		return nil, errors.New("Salvataggio del secret " + key + " non confermato." + note)
	}
	var pr struct{ Number int64 }
	if admin.call(ctx, "POST", repo+"/pulls", map[string]string{"base": p.Branch, "head": branch, "title": "Configura pubblicazione Pilot per " + p.Package}, &pr) != 201 || pr.Number <= 0 {
		return nil, errors.New("Pull request non confermata. Verifica il ramo e aprila in Gitea. Secret " + key + " attivo, token " + branch + "." + note)
	}
	return map[string]string{"pull": fmt.Sprintf("%s/%s/pulls/%d", p.Origin, p.Repo, pr.Number), "secret": key, "token": branch}, nil
}
