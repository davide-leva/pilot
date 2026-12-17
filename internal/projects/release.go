package projects

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

type Repository struct {
	ID   int64  `json:"id"`
	Name string `json:"full_name"`
}

type Run struct {
	ID                              int64  `json:"id"`
	Attempt                         int64  `json:"run_attempt"`
	SHA                             string `json:"head_sha"`
	Branch                          string `json:"head_branch"`
	Path, Event, Status, Conclusion string
	Repository                      Repository
}
type Event struct {
	Action     string
	Repository Repository
	Workflow   struct{ Path string }
	Run        Run `json:"workflow_run"`
}

type Connector struct {
	Policy
	Repository                   Repository
	Origin, Token, RegistryToken string
	InsecureLab                  bool
}

var commitPattern = regexp.MustCompile("^[a-f0-9]{40}$")
var digestPattern = regexp.MustCompile("^sha256:[a-f0-9]{64}$")

func Signed(body []byte, signature string, key []byte) bool {
	sig, err := hex.DecodeString(signature)
	mac := hmac.New(sha256.New, key)
	mac.Write(body)
	return len(key) >= 32 && err == nil && hmac.Equal(mac.Sum(nil), sig)
}

func (c Connector) Accept(e Event) bool {
	r := e.Run
	return e.Action == "completed" && e.Repository == c.Repository && r.Repository == c.Repository &&
		e.Workflow.Path == ".gitea/workflows/"+c.Workflow+".yml" && r.Path == c.Workflow+".yml@refs/heads/"+c.Branch &&
		r.ID > 0 && r.Attempt >= 0 && r.Event == "push" && r.Status == "completed" && r.Conclusion != "" &&
		r.Branch == c.Branch && commitPattern.MatchString(r.SHA)
}

func limited(reader io.Reader, max int64) []byte {
	data, err := io.ReadAll(io.LimitReader(reader, max+1))
	if err != nil || int64(len(data)) > max {
		return nil
	}
	return data
}

// Never follow provider-controlled URLs or forward credentials to a redirect.
// Gitea may redirect the archive to a signed /zip/raw route on its public
// origin. Only the query is needed on our configured internal origin.
func fetch(ctx context.Context, endpoint, auth string, archive bool) []byte {
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	if strings.Contains(req.URL.Path, "/manifests/") {
		req.Header.Set("Accept", "application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if archive && res.StatusCode == 302 {
		loc, err := res.Location()
		if err != nil || loc.Path != req.URL.Path+"/raw" || loc.Query().Get("sig") == "" {
			return nil
		}
		return fetch(ctx, endpoint+"/raw?"+loc.RawQuery, "", false)
	}
	if res.StatusCode != 200 {
		return nil
	}
	return limited(res.Body, 1<<20)
}
func (c Connector) git(ctx context.Context, path string) []byte {
	return fetch(ctx, c.Origin+"/api/v1/repos/"+c.Repository.Name+path, "token "+c.Token, strings.HasSuffix(path, "/zip"))
}

func (c Connector) File(ctx context.Context, sha, path string) []byte {
	var f struct{ Type, Path, Encoding, Content string }
	if !commitPattern.MatchString(sha) || json.Unmarshal(c.git(ctx, "/contents/"+path+"?ref="+sha), &f) != nil || f.Path != path || f.Type != "file" || f.Encoding != "base64" || len(f.Content) > 90000 {
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(f.Content)
	if err != nil || len(raw) > 65536 {
		return nil
	}
	return raw
}

type receipt struct {
	SHA, Image, Digest string
	RunID              int64 `json:"run_id"`
}

func (c Connector) artifact(ctx context.Context, r Run) string {
	var list struct {
		Total     int `json:"total_count"`
		Artifacts []struct {
			ID      int64
			Name    string
			Expired bool
			Run     struct {
				ID      int64
				RepoID  int64  `json:"repository_id"`
				Attempt int64  `json:"run_attempt"`
				SHA     string `json:"head_sha"`
			} `json:"workflow_run"`
		}
	}
	if json.Unmarshal(c.git(ctx, fmt.Sprintf("/actions/runs/%d/artifacts?name=pilot-release", r.ID)), &list) != nil || list.Total != 1 || len(list.Artifacts) != 1 {
		return ""
	}
	a := list.Artifacts[0]
	if a.Name != "pilot-release" || a.ID <= 0 || a.Expired || a.Run.ID != r.ID || a.Run.RepoID != c.Repository.ID || a.Run.Attempt != r.Attempt || a.Run.SHA != r.SHA {
		return ""
	}
	raw := c.git(ctx, fmt.Sprintf("/actions/artifacts/%d/zip", a.ID))
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(z.File) != 1 || z.File[0].Name != "release.json" || !z.File[0].Mode().IsRegular() {
		return ""
	}
	file, err := z.File[0].Open()
	if err != nil {
		return ""
	}
	defer file.Close()
	var b receipt
	if json.Unmarshal(limited(file, 4096), &b) != nil || b.RunID != r.ID || b.SHA != r.SHA || b.Image != c.Image || !digestPattern.MatchString(b.Digest) {
		return ""
	}
	return b.Digest
}

func hash(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }
func (c Connector) verifyImage(ctx context.Context, sha, digest string) bool {
	if !digestPattern.MatchString(digest) {
		return false
	}
	host, path, ok := strings.Cut(c.Image, "/")
	if !ok {
		return false
	}
	scheme := "https://"
	if c.InsecureLab {
		scheme = "http://"
	}
	registry := scheme + host + "/v2/" + path
	auth := ""
	if c.RegistryToken != "" {
		auth = "Bearer " + c.RegistryToken
	}
	raw := fetch(ctx, registry+"/manifests/"+digest, auth, false)
	var manifest struct {
		SchemaVersion int
		Config        struct{ Digest string }
		Layers        []struct{ Digest string }
	}
	if len(raw) == 0 || hash(raw) != digest || json.Unmarshal(raw, &manifest) != nil || manifest.SchemaVersion != 2 || !digestPattern.MatchString(manifest.Config.Digest) || len(manifest.Layers) == 0 {
		return false
	}
	for _, l := range manifest.Layers {
		if !digestPattern.MatchString(l.Digest) {
			return false
		}
	}
	config := fetch(ctx, registry+"/blobs/"+manifest.Config.Digest, auth, false)
	var img struct {
		Config struct{ Labels map[string]string }
	}
	return hash(config) == manifest.Config.Digest && json.Unmarshal(config, &img) == nil && img.Config.Labels["org.opencontainers.image.revision"] == sha
}

type Result struct {
	Status, Digest, Issue string
	Irreversible          bool
}

func (c Connector) Verify(ctx context.Context, e Event) Result {
	r := e.Run
	var actual Run
	if !c.Accept(e) || !c.Commit(ctx, r.SHA) ||
		json.Unmarshal(c.git(ctx, "/actions/runs/"+strconv.FormatInt(r.ID, 10)), &actual) != nil || actual != r {
		return Result{Status: "blocked", Issue: "Gitea non conferma l’esecuzione e il commit indicati."}
	}
	if r.Conclusion == "cancelled" {
		return Result{Status: "failed", Issue: "Gitea ha annullato la build. La release precedente resta invariata."}
	}
	if r.Conclusion != "success" {
		return Result{Status: "failed", Issue: "Il workflow si è concluso senza successo. La release precedente resta invariata."}
	}
	config := c.File(ctx, r.SHA, c.Directory()+"pilot.yml")
	var m manifest
	issue := c.inspect(ctx, r.SHA, config)
	if issue != "" {
		return Result{Status: "blocked", Issue: issue}
	}
	digest := c.artifact(ctx, r)
	if digest == "" {
		return Result{Status: "blocked", Issue: "L’artefatto della build non conferma il digest per questo commit."}
	}
	if !c.verifyImage(ctx, r.SHA, digest) {
		return Result{Status: "blocked", Issue: "Il digest o la revisione dell’immagine non sono verificabili nel registro."}
	}
	if !decode(config, &m) {
		return Result{Status: "blocked", Issue: "Manifest non valido."}
	}
	return Result{Status: "verified", Digest: digest, Irreversible: m.Deploy.Irreversible}
}

func (c Connector) Inspect(ctx context.Context, sha string) string {
	return c.inspect(ctx, sha, c.File(ctx, sha, c.Directory()+"pilot.yml"))
}
func (c Connector) inspect(ctx context.Context, sha string, config []byte) string {
	if issue := c.Check(config, c.File(ctx, sha, c.Directory()+"compose.yml")); issue != "" {
		return issue
	}
	var proxy, monitor []byte
	if c.Domain != "" {
		proxy = c.File(ctx, sha, c.Directory()+"proxy.yml")
	}
	if c.Monitor {
		monitor = c.File(ctx, sha, c.Directory()+"monitoring.yml")
	}
	return c.CheckResources(proxy, monitor)
}

func (c Connector) Commit(ctx context.Context, sha string) bool {
	var repo Repository
	var commit struct{ SHA string }
	return commitPattern.MatchString(sha) && json.Unmarshal(c.git(ctx, ""), &repo) == nil && repo == c.Repository && json.Unmarshal(c.git(ctx, "/git/commits/"+sha), &commit) == nil && commit.SHA == sha
}
