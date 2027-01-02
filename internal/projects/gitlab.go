package projects

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
)

func (c Connector) gitLab(ctx context.Context, path string) []byte {
	return fetch(ctx, fmt.Sprintf("%s/api/v4/projects/%d%s", c.Origin, c.Repository.ID, path), "Bearer "+c.Token, false)
}

type GitLabProject struct {
	ID       int64
	Path     string `json:"path_with_namespace"`
	Registry string `json:"container_registry_image_prefix"`
	Archived bool
}

func (p GitLabProject) Matches(repo Repository) bool {
	return p.ID == repo.ID && p.Path == repo.Name && p.ID > 0
}

func (c Connector) gitLabRegistry(ctx context.Context) bool {
	var p GitLabProject
	if json.Unmarshal(c.gitLab(ctx, ""), &p) != nil || !p.Matches(c.Repository) || p.Registry == "" {
		return false
	}
	prefix := strings.ToLower(p.Registry)
	return c.Image == prefix || strings.HasPrefix(c.Image, prefix+"/")
}

func (c Connector) gitLabFile(ctx context.Context, sha, path string) []byte {
	if !commitPattern.MatchString(sha) {
		return nil
	}
	raw := c.gitLab(ctx, "/repository/files/"+url.PathEscape(path)+"/raw?ref="+sha)
	if len(raw) > 65536 {
		return nil
	}
	return raw
}

// Pipeline identity comes from the authenticated API, never from webhook job data.
// Use the job ID as the attempt so retries cannot reuse an older receipt.
func (c Connector) GitLabEvent(ctx context.Context, id int64) (Event, bool) {
	var pipeline struct {
		ID                       int64
		Project                  int64 `json:"project_id"`
		Ref, SHA, Source, Status string
		Tag                      bool
	}
	path := fmt.Sprintf("/pipelines/%d", id)
	if !c.GitLab || id <= 0 || json.Unmarshal(c.gitLab(ctx, path), &pipeline) != nil || pipeline.ID != id || pipeline.Project != c.Repository.ID || pipeline.Ref != c.Branch || pipeline.Tag || pipeline.Source != "push" || !commitPattern.MatchString(pipeline.SHA) {
		return Event{}, false
	}
	switch pipeline.Status {
	case "success", "failed", "canceled":
	default:
		return Event{}, false
	}
	r := Run{ID: id, SHA: pipeline.SHA, Branch: c.Branch, Path: c.Workflow, Event: "push", Status: "completed", Conclusion: pipeline.Status, Repository: c.Repository}
	if pipeline.Status == "success" {
		for page := 1; page <= 20; page++ {
			var jobs []struct {
				ID                int64
				Name, Status, Ref string
				Commit            struct{ ID string }
				Pipeline          struct{ ID int64 }
			}
			if json.Unmarshal(c.gitLab(ctx, fmt.Sprintf("%s/jobs?per_page=100&page=%d", path, page)), &jobs) != nil {
				return Event{}, false
			}
			for _, job := range jobs {
				if job.Name != c.Workflow {
					continue
				}
				if job.ID <= 0 || job.Status != "success" || job.Ref != c.Branch || job.Commit.ID != r.SHA || job.Pipeline.ID != id {
					return Event{}, false
				}
				r.Attempt = job.ID
				break
			}
			if r.Attempt != 0 || len(jobs) < 100 {
				break
			}
		}
		if r.Attempt == 0 {
			return Event{}, false
		}
	}
	e := Event{Action: "completed", Repository: c.Repository, Run: r}
	e.Workflow.Path = ".gitlab-ci.yml"
	return e, true
}

func (c Connector) confirmedRun(ctx context.Context, r Run) bool {
	if c.GitLab {
		e, ok := c.GitLabEvent(ctx, r.ID)
		return ok && e.Run == r
	}
	var actual Run
	return json.Unmarshal(c.git(ctx, fmt.Sprintf("/actions/runs/%d", r.ID)), &actual) == nil && actual == r
}

// GitLab.com can send an artifact or registry blob via object storage. Make
// a fresh request without credentials. Check the actual dial address after DNS.
func fetchCDN(ctx context.Context, loc *url.URL) []byte {
	if loc.Scheme != "https" || loc.User != nil || loc.Hostname() == "" || (loc.Port() != "" && loc.Port() != "443") {
		return nil
	}
	dialer := net.Dialer{Control: func(_, addr string, _ syscall.RawConn) error {
		target, err := netip.ParseAddrPort(addr)
		ip := target.Addr().Unmap()
		if err != nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) || ip.String() == "168.63.129.16" {
			return invalidConfig
		}
		return nil
	}}
	tr := &http.Transport{DialContext: dialer.DialContext, DisableKeepAlives: true, MaxResponseHeaderBytes: 32768}
	req, err := http.NewRequestWithContext(ctx, "GET", loc.String(), nil)
	if err != nil {
		return nil
	}
	res, err := tr.RoundTrip(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil
	}
	return limited(res.Body, 1<<20)
}
