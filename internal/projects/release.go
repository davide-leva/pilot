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
	"net/url"
	"regexp"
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
	matches := e.Workflow.Path == ".gitea/workflows/"+c.Workflow+".yml" && r.Path == c.Workflow+".yml@refs/heads/"+c.Branch
	if c.GitLab {
		matches = e.Workflow.Path == ".gitlab-ci.yml" && r.Path == c.Workflow && (r.Conclusion != "success" || r.Attempt > 0)
	}
	return e.Action == "completed" && e.Repository == c.Repository && r.Repository == c.Repository &&
		matches &&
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

func fetch(ctx context.Context, endpoint, auth string, archive bool) []byte {
	return fetchData(ctx, endpoint, auth, archive, false)
}

// Gitea may redirect archives to a signed /zip/raw route on its public origin.
// Only the query is needed on our configured internal origin.
func fetchData(ctx context.Context, endpoint, auth string, archive, allowCDN bool) []byte {
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	if strings.Contains(req.URL.Path, "/manifests/") {
		req.Header.Set("Accept", "application/vnd.oci.image.manifest.v1+json, application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.v2+json")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if allowCDN && (res.StatusCode == 302 || res.StatusCode == 307) {
		loc, err := res.Location()
		if err != nil {
			return nil
		}
		return fetchCDN(ctx, loc)
	}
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
	if c.GitLab {
		return c.gitLabFile(ctx, sha, path)
	}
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
	Images             []struct{ Service, Image, Digest string }
	SHA, Image, Digest string
	RunID              int64 `json:"run_id"`
}

func (c Connector) artifact(ctx context.Context, r Run) (map[string]string, string) {
	if c.GitLab {
		base := fmt.Sprintf("%s/api/v4/projects/%d/jobs/%d/artifacts/", c.Origin, c.Repository.ID, r.Attempt)
		raw := fetchData(ctx, base+"release.json", "Bearer "+c.Token, false, true)
		if raw == nil {
			raw = fetchData(ctx, base+"pilot-artifact/release.json", "Bearer "+c.Token, false, true)
		}
		return c.readReceipt(raw, r)
	}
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
		return nil, "Pilot richiede un solo artefatto pilot-release per la build."
	}
	a := list.Artifacts[0]
	if a.Name != "pilot-release" || a.ID <= 0 || a.Expired || a.Run.ID != r.ID || a.Run.RepoID != c.Repository.ID || !artifactAttemptMatches(a.Run.Attempt, r.Attempt) || a.Run.SHA != r.SHA {
		return nil, "L’artefatto è scaduto o non corrisponde al repository, al tentativo o al commit."
	}
	raw := c.git(ctx, fmt.Sprintf("/actions/artifacts/%d/zip", a.ID))
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if len(raw) == 0 {
		return nil, "Download di pilot-release non riuscito."
	}
	if err != nil {
		return nil, "Il contenuto di pilot-release non è un archivio ZIP."
	}
	if len(z.File) != 1 || z.File[0].Name != "release.json" || !z.File[0].Mode().IsRegular() {
		return nil, "L’archivio deve contenere il solo file release.json."
	}
	file, err := z.File[0].Open()
	if err != nil {
		return nil, "Impossibile aprire release.json."
	}
	defer file.Close()
	return c.readReceipt(limited(file, 65536), r)
}
func (c Connector) readReceipt(raw []byte, r Run) (map[string]string, string) {
	var b receipt
	if len(raw) > 65536 || json.Unmarshal(raw, &b) != nil || b.RunID != r.ID || b.SHA != r.SHA {
		return nil, "Verifica run_id e sha in release.json."
	}
	pins := c.receiptPins(b)
	if len(pins) == 0 {
		return nil, "Le immagini o i digest in release.json non corrispondono ai servizi importati."
	}
	return pins, ""
}

func (c Connector) receiptPins(b receipt) map[string]string {
	if len(b.Images) == 0 {
		if len(c.Services) > 1 || b.Image != c.Image || !digestPattern.MatchString(b.Digest) {
			return nil
		}
		return map[string]string{c.Service: b.Digest}
	}
	if b.Image != "" || b.Digest != "" || len(b.Images) != len(c.Services) {
		return nil
	}
	pins := map[string]string{}
	for _, item := range b.Images {
		s, ok := c.Services[item.Service]
		if !ok || s.Image != item.Image || pins[item.Service] != "" || !digestPattern.MatchString(item.Digest) {
			return nil
		}
		pins[item.Service] = item.Digest
	}
	return pins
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
	registry := "https://" + host + "/v2/" + path
	auth := ""
	if c.RegistryToken != "" {
		auth = "Bearer " + c.RegistryToken
	}
	raw := fetch(ctx, registry+"/manifests/"+digest, auth, false)
	// Gitea also challenges anonymous readers of public packages. Request only
	// pull access on the same origin, trying anonymous access first.
	if raw == nil && auth == "" && c.Imported && ((!c.GitLab && c.Origin == "https://"+host) || (c.GitLab && c.gitLabRegistry(ctx))) {
		endpoint := c.Origin + "/v2/token?service=container_registry&scope=" + url.QueryEscape("repository:"+path+":pull")
		if c.GitLab {
			endpoint = c.Origin + "/jwt/auth?service=container_registry&scope=" + url.QueryEscape("repository:"+path+":pull")
		}
		pull := func(login string) ([]byte, string) {
			var grant struct {
				Token  string
				Access string `json:"access_token"`
			}
			if json.Unmarshal(fetch(ctx, endpoint, login, false), &grant) != nil {
				return nil, ""
			}
			if grant.Token == "" {
				grant.Token = grant.Access
			}
			if grant.Token == "" {
				return nil, ""
			}
			bearer := "Bearer " + grant.Token
			return fetch(ctx, registry+"/manifests/"+digest, bearer, false), bearer
		}
		raw, auth = pull("")
		if raw == nil && c.RegistryPrivate && c.Token != "" {
			// Only the configured Git origin can receive the provider token.
			// The manifest and blobs receive a registry bearer scoped to this package.
			var user struct{ Login, Username string }
			endpoint, authHeader := c.Origin+"/api/v1/user", "token "+c.Token
			if c.GitLab {
				endpoint, authHeader = c.Origin+"/api/v4/user", "Bearer "+c.Token
			}
			if json.Unmarshal(fetch(ctx, endpoint, authHeader, false), &user) == nil {
				if c.GitLab {
					user.Login = user.Username
				}
				if user.Login == "" {
					return false
				}
				raw, auth = pull("Basic " + base64.StdEncoding.EncodeToString([]byte(user.Login+":"+c.Token)))
			}
		}
	}
	var manifest ociDocument
	if len(raw) == 0 || hash(raw) != digest || json.Unmarshal(raw, &manifest) != nil || manifest.SchemaVersion != 2 {
		return false
	}
	if manifest.Manifests != nil || manifest.MediaType == ociIndex {
		child := manifest.singleImage()
		if child == "" {
			return false
		}
		raw = fetch(ctx, registry+"/manifests/"+child, auth, false)
		manifest = ociDocument{}
		if hash(raw) != child || json.Unmarshal(raw, &manifest) != nil || manifest.SchemaVersion != 2 || manifest.MediaType != ociManifest || manifest.Manifests != nil {
			return false
		}
	}
	if !digestPattern.MatchString(manifest.Config.Digest) || len(manifest.Layers) == 0 {
		return false
	}
	for _, l := range manifest.Layers {
		if !digestPattern.MatchString(l.Digest) {
			return false
		}
	}
	config := fetchData(ctx, registry+"/blobs/"+manifest.Config.Digest, auth, false, c.GitLab)
	var img struct {
		Config struct{ Labels map[string]string }
	}
	return hash(config) == manifest.Config.Digest && json.Unmarshal(config, &img) == nil && img.Config.Labels["org.opencontainers.image.revision"] == sha
}

type Result struct {
	Candidate             *Policy
	Digests               map[string]string
	Status, Digest, Issue string
	Irreversible          bool
}

func (c Connector) Verify(ctx context.Context, e Event) Result {
	return c.VerifyBuild(ctx, e, false)
}
func (c Connector) VerifyBuild(ctx context.Context, e Event, follow bool) Result {
	r := e.Run
	if !c.Accept(e) || !c.Commit(ctx, r.SHA) || !c.confirmedRun(ctx, r) {
		return Result{Status: "blocked", Issue: "Il provider Git non conferma l’esecuzione e il commit indicati."}
	}
	if r.Conclusion == "cancelled" || r.Conclusion == "canceled" {
		return Result{Status: "failed", Issue: "Il provider Git ha annullato la build. La release precedente resta invariata."}
	}
	if r.Conclusion != "success" {
		return Result{Status: "failed", Issue: "Il workflow si è concluso senza successo. La release precedente resta invariata."}
	}
	var config []byte
	var candidate *Policy
	var m manifest
	if follow && c.Imported {
		policy, raw, issue := c.update(ctx, r.SHA)
		if issue != "" {
			return Result{Status: "blocked", Issue: issue}
		}
		config = raw
		c.Policy = policy
		candidate = &policy
	} else {
		config = c.File(ctx, r.SHA, c.Directory()+"pilot.yml")
		if issue := c.inspect(ctx, r.SHA, config); issue != "" {
			return Result{Status: "blocked", Issue: issue}
		}
	}
	pins, artifactIssue := c.artifact(ctx, r)
	digest := pins[c.Service]
	if digest == "" {
		return Result{Status: "blocked", Issue: artifactIssue}
	}
	for name, pin := range pins {
		verifier := c
		if c.Imported {
			verifier.Image = c.Services[name].Image
		}
		if !verifier.verifyImage(ctx, r.SHA, pin) {
			return Result{Status: "blocked", Issue: "Il digest o la revisione dell’immagine non sono verificabili nel registro."}
		}
	}
	if !decode(config, &m) {
		return Result{Status: "blocked", Issue: "Manifest non valido."}
	}
	return Result{Candidate: candidate, Status: "verified", Digest: digest, Digests: pins, Irreversible: m.Deploy.Irreversible}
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
	if c.GitLab {
		var p GitLabProject
		var commit struct{ ID string }
		return commitPattern.MatchString(sha) && json.Unmarshal(c.gitLab(ctx, ""), &p) == nil && p.Matches(c.Repository) && json.Unmarshal(c.gitLab(ctx, "/repository/commits/"+sha), &commit) == nil && commit.ID == sha
	}
	var repo Repository
	var commit struct{ SHA string }
	return commitPattern.MatchString(sha) && json.Unmarshal(c.git(ctx, ""), &repo) == nil && repo == c.Repository && json.Unmarshal(c.git(ctx, "/git/commits/"+sha), &commit) == nil && commit.SHA == sha
}

// Gitea may return zero for the nested workflow_run attempt on artifacts,
// while the run endpoint reports 1. Never infer the attempt for a rerun.
func artifactAttemptMatches(artifact, run int64) bool {
	return artifact == run || artifact == 0 && run == 1
}

const ociIndex = "application/vnd.oci.image.index.v1+json"
const ociManifest = "application/vnd.oci.image.manifest.v1+json"

type ociDocument struct {
	SchemaVersion int
	MediaType     string
	Config        struct{ Digest string }
	Layers        []struct{ Digest string }
	Manifests     []struct {
		MediaType, Digest string
		Platform          struct{ OS, Architecture string }
		Annotations       map[string]string
	}
}

// BuildKit wraps even single-platform images in an index when provenance
// is enabled. Keep the index pinned and verify its only executable child.
func (m ociDocument) singleImage() string {
	if m.MediaType != ociIndex || len(m.Manifests) == 0 || m.Config.Digest != "" || len(m.Layers) > 0 {
		return ""
	}
	child := ""
	for _, d := range m.Manifests {
		if !digestPattern.MatchString(d.Digest) || d.MediaType != ociManifest {
			return ""
		}
		if d.Platform.OS == "unknown" && d.Platform.Architecture == "unknown" && d.Annotations["vnd.docker.reference.type"] == "attestation-manifest" {
			continue
		}
		if child != "" || d.Platform.OS != "linux" || d.Platform.Architecture == "" || d.Platform.Architecture == "unknown" {
			return ""
		}
		child = d.Digest
	}
	for _, d := range m.Manifests {
		if d.Platform.OS == "unknown" && d.Annotations["vnd.docker.reference.digest"] != child {
			return ""
		}
	}
	return child
}

func (c Connector) update(ctx context.Context, sha string) (Policy, []byte, string) {
	b := Branch{Name: c.Branch}
	b.Commit.ID = sha
	cfg, raw, err := c.readImport(ctx, b, c.Environment)
	if err != nil {
		return Policy{}, nil, "Configurazione .pilot non valida nel commit della build."
	}
	if !cfg.Policy.Follows(c.Policy) {
		return Policy{}, nil, "Sono cambiati la destinazione, il workflow o i riferimenti alle credenziali. Verifica e autorizza la nuova configurazione."
	}

	return cfg.Policy, raw, ""
}
func (c Connector) InspectUpdate(ctx context.Context, sha string) string {
	_, _, issue := c.update(ctx, sha)
	return issue
}
