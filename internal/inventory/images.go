package inventory

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	pb "pilot/api/proto"
)

type ImageUpdate struct {
	Available bool      `json:"available"`
	Stale     bool      `json:"stale"`
	Current   string    `json:"current_version,omitempty"`
	Latest    string    `json:"latest_version,omitempty"`
	Checked   time.Time `json:"checked_at"`
	Problem   string    `json:"problem,omitempty"`
}

func (u ImageUpdate) Fresh() bool {
	age := time.Since(u.Checked)
	return !u.Stale && age >= -time.Minute && age < 15*time.Minute
}

var digestPattern = regexp.MustCompile("^sha256:[0-9a-f]{64}$")
var tagPattern = regexp.MustCompile("^[a-z0-9][a-z0-9._-]*(:[0-9]+)?(/[a-z0-9][a-z0-9._-]*)*(:[a-zA-Z0-9_][a-zA-Z0-9_.-]*)?$")

func imageTag(ref string) (string, string, bool) {
	if !tagPattern.MatchString(ref) || strings.HasPrefix(ref, "sha256:") || fullID.MatchString(ref) {
		return "", "", false
	}
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		return ref[:i], ref[i+1:], true
	}
	return ref, "latest", true
}
func repository(name string) string {
	name = strings.TrimPrefix(strings.TrimPrefix(name, "index.docker.io/"), "docker.io/")
	if !strings.Contains(name, "/") {
		return "library/" + name
	}
	return name
}

type imageInfo struct {
	Id          string
	RepoDigests []string
}

func (i imageInfo) digest(repo, prefer string) string {
	var found string
	for _, ref := range i.RepoDigests {
		name, d, _ := strings.Cut(ref, "@")
		if repository(name) == repository(repo) && digestPattern.MatchString(d) {
			if d == prefer {
				return d
			}
			found = d
		}
	}
	return found
}
func checkImage(ctx context.Context, client *http.Client, detail *Inspection) ImageUpdate {
	u := ImageUpdate{Checked: time.Now().UTC(), Problem: "Immagine locale o digest fisso"}
	if detail == nil {
		return u
	}
	repo, tag, ok := imageTag(detail.Config.Image)
	if !ok || !digestPattern.MatchString(detail.Image) {
		return u
	}
	var local imageInfo
	if read(ctx, client, "/images/"+detail.Image+"/json", &local) != nil || local.Id != detail.Image {
		return u
	}
	u.Current = local.digest(repo, "")
	if u.Current == "" {
		return u
	}
	u.Problem = "Registro non verificabile"
	var remote struct{ Descriptor struct{ Digest string } }
	if read(ctx, client, "/distribution/"+repo+":"+tag+"/json", &remote) != nil || !digestPattern.MatchString(remote.Descriptor.Digest) {
		return u
	}
	u.Latest = remote.Descriptor.Digest
	u.Current = local.digest(repo, u.Latest)
	u.Available = u.Current != u.Latest
	u.Problem = ""
	return u
}

// Run only on request, off the heartbeat loop. Never forward registry errors or credentials.
func ScanImages(ctx context.Context, socket string, snapshot *pb.Snapshot) map[string]ImageUpdate {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	client := dockerClient(socket)
	client.Timeout = 12 * time.Second
	defer client.CloseIdleConnections()
	var rows []Container
	for _, env := range snapshot.DockerEnvironments {
		if env.LocalId == "local" && env.Available {
			json.Unmarshal(env.ContainersJson, &rows)
		}
	}
	groups := map[[2]string][]Container{}
	for _, c := range rows {
		if c.Detail != nil {
			key := [2]string{c.Detail.Image, c.Detail.Config.Image}
			groups[key] = append(groups[key], c)
		}
	}
	out := map[string]ImageUpdate{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, group := range groups {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			u := checkImage(ctx, client, group[0].Detail)
			mu.Lock()
			for _, c := range group {
				out[c.ID] = u
			}
			mu.Unlock()
		})
	}
	wg.Wait()
	return out
}
