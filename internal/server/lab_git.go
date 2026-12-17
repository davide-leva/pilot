package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"time"

	"pilot/internal/catalog"
	"pilot/internal/projects"
	"pilot/internal/secrets"
)

// A push selects a preview only. It never authorizes a release.
func (a api) labPush(w http.ResponseWriter, r *http.Request) {
	key := os.Getenv("LAB_HOOK")
	data, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write(data)
	sig, err := hex.DecodeString(r.Header.Get("X-Gitea-Signature"))
	if len(key) < 32 || err != nil || e != nil || !hmac.Equal(mac.Sum(nil), sig) {
		fail(w, 403, "Firma non valida")
		return
	}
	var push struct {
		Ref, After string
		Repository struct {
			ID   int64
			Name string `json:"full_name"`
		}
	}
	if r.Header.Get("X-Gitea-Event") != "push" || json.Unmarshal(data, &push) != nil || push.Repository.Name != labRepo || push.Repository.ID < 1 || push.Ref != "refs/heads/main" || !regexp.MustCompile("^[a-f0-9]{40}$").MatchString(push.After) {
		fail(w, 400, "Evento inatteso")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if !verifyCommit(labReader(ctx), push.Repository.ID, push.After) {
		fail(w, 409, "Commit non verificato")
		return
	}
	if _, err = a.db.ExecContext(ctx, "INSERT INTO lab_pushes(repo_id,sha) VALUES($1,$2) ON CONFLICT DO NOTHING", push.Repository.ID, push.After); err != nil {
		unavailable(w)
		return
	}
	w.Write([]byte(`{"verified":true}`))
}

func (a api) labGitStatus(w http.ResponseWriter, r *http.Request, v *secrets.Vault) {
	var data []byte
	if a.db.QueryRowContext(r.Context(), `SELECT coalesce((SELECT row_to_json(t) FROM (SELECT sha,received_at FROM lab_pushes ORDER BY received_at DESC LIMIT 1)t),'{}')`).Scan(&data) != nil {
		unavailable(w)
		return
	}
	status := map[string]any{"https": false, "ssh": false}
	if json.Unmarshal(data, &status) != nil {
		unavailable(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	var rev string
	const endpoint = "http://npm:81"
	if a.db.QueryRowContext(ctx, "SELECT revision FROM providers WHERE kind='npm' AND endpoint=$1", endpoint).Scan(&rev) == nil {
		token, err := v.ProviderToken(ctx, ctx.Value(userKey{}).(int64), "npm", endpoint, rev, nil)
		defer clear(token)
		if err == nil {
			adapter := catalog.Adapter{Endpoint: endpoint, Token: string(token)}
			status["https"], status["ssh"] = adapter.GiteaChecks(ctx)
		}
	}
	json.NewEncoder(w).Encode(status)
}

const labRepo = "pilotlab/studio"

type gitRead func(string, any) bool

func labReader(ctx context.Context) gitRead {
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(path string, dst any) bool {
		req, _ := http.NewRequestWithContext(ctx, "GET", "http://gitea:3000/api/v1/repos/"+labRepo+path, nil)
		res, err := client.Do(req)
		if err != nil {
			return false
		}
		defer res.Body.Close()
		return res.StatusCode == 200 && json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(dst) == nil
	}
}

func verifyCommit(get gitRead, id int64, sha string) bool {
	var repo struct {
		ID   int64
		Name string `json:"full_name"`
	}
	var commit struct{ SHA string }
	return get("", &repo) && repo.ID == id && repo.Name == labRepo && get("/git/commits/"+sha, &commit) && commit.SHA == sha
}

func projectFile(get gitRead, sha, path string) []byte {
	var f struct{ Type, Path, Encoding, Content string }
	if !get("/contents/"+path+"?ref="+sha, &f) || f.Path != path || f.Type != "file" || f.Encoding != "base64" || len(f.Content) > 90000 {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(f.Content)
	if err != nil {
		return nil
	}
	return data
}

func (a api) labProjects(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	var id int64
	var sha string
	var received time.Time
	// Keep the original repository identity even if the same name is reused.
	err := a.db.QueryRowContext(ctx, `SELECT repo_id,sha,received_at FROM lab_pushes
 WHERE repo_id=(SELECT repo_id FROM lab_pushes ORDER BY received_at,repo_id LIMIT 1)
 ORDER BY received_at DESC,sha LIMIT 1`).Scan(&id, &sha, &received)
	if err == sql.ErrNoRows {
		w.Write([]byte("[]"))
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	get := labReader(ctx)
	if !verifyCommit(get, id, sha) {
		fail(w, 409, "Pilot non riesce a verificare il repository e il commit su Gitea.")
		return
	}
	policy := projects.Policy{Name: "studio", Host: "pilot-lab-agent", Stack: "studio", Branch: "main", Workflow: "build", Service: "studio", Image: "gitea:3000/pilotlab/studio", Variable: "API_KEY", Ref: "secret://studio/api-key"}
	config := projectFile(get, sha, ".pilot/pilot.yml")
	stack := projectFile(get, sha, ".pilot/compose.yml")
	issue := "Pilot non riesce a leggere entrambi i file .pilot a questo commit."
	if config != nil && stack != nil {
		issue = policy.Check(config, stack)
	}
	var present bool
	if a.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM secrets WHERE ref=$1)", policy.Ref).Scan(&present) != nil {
		unavailable(w)
		return
	}
	json.NewEncoder(w).Encode([]any{map[string]any{
		"repo": labRepo, "repo_id": id, "sha": sha, "received_at": received, "policy": policy, "issue": issue, "secret_present": present,
	}})
}
