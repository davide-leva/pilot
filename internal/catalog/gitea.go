package catalog

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"time"
)

// Check both data paths independently. The NPM token never goes to an upstream.
func (a Adapter) GiteaChecks(ctx context.Context) (web, git bool) {
	if !Lab || a.Endpoint != "http://npm:81" {
		return
	}
	git = streamResponds(ctx, Resource{Protocol: "tcp"}, "npm:2222")
	const domain = "gitea.pilot.test"
	var c Change
	if a.certificate(ctx, &c, domain, 0, map[string]any{}) != nil {
		return
	}
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{ServerName: domain, RootCAs: c.roots, MinVersion: tls.VersionTLS12}}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://npm/api/v1/repos/pilotlab/studio", nil)
	req.Host = domain
	res, err := client.Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	var repo struct {
		Name string `json:"full_name"`
	}
	web = res.StatusCode == 200 && json.NewDecoder(res.Body).Decode(&repo) == nil && repo.Name == "pilotlab/studio"
	return
}
