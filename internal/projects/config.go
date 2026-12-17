package projects

import (
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"regexp"
	"strings"
)

// Configuration is operator-controlled. No endpoint, credentials or grants
// are ever selected by a webhook, workflow artifact or repository file.
type Configuration struct {
	Policy
	Origin          string
	Repo            string
	RepoID          int64 `json:"repo_id"`
	PrivateRegistry bool  `json:"private_registry"`
}

var (
	healthPath    = regexp.MustCompile(`^/[a-zA-Z0-9_./-]{0,255}$`)
	identifier    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)
	slug          = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,100}$`)
	imageName     = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(:[0-9]{1,5})?(/[a-z0-9][a-z0-9._-]*)+$`)
	variableName  = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,127}$`)
	secretName    = regexp.MustCompile(`^secret://[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,62}/[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,126}$`)
	invalidConfig = errors.New("configurazione PILOT_PROJECTS non valida")
)

func Configurations(raw string) ([]Configuration, error) {
	if raw == "" {
		return []Configuration{}, nil
	}
	var configs []Configuration
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&configs) != nil || configs == nil || dec.Decode(new(any)) != io.EOF || len(configs) > 100 {
		return nil, invalidConfig
	}
	names := map[string]bool{}
	for _, c := range configs {
		owner, repo, ok := strings.Cut(c.Repo, "/")
		u, err := url.Parse(c.Origin)
		validOrigin := err == nil && u.Scheme == "https" && u.Hostname() != "" && c.Origin == "https://"+u.Host
		validRepo := ok && slug.MatchString(owner) && slug.MatchString(repo) && c.RepoID > 0 && slug.MatchString(c.Workflow) && slug.MatchString(c.Branch)
		validTarget := (c.Environment == "" || identifier.MatchString(c.Environment)) && identifier.MatchString(c.Name) && !names[c.Name] && slug.MatchString(c.Host) && identifier.MatchString(c.Stack) && identifier.MatchString(c.Service) && imageName.MatchString(c.Image)
		if !validOrigin || !validRepo || !validTarget || !c.validResources() {
			return nil, invalidConfig
		}
		names[c.Name] = true
		for variable, ref := range c.Secrets {
			if !variableName.MatchString(variable) || !secretName.MatchString(ref) || ref == "secret://assistant/openai" || strings.HasPrefix(ref, "secret://monitor/") || strings.HasPrefix(ref, "secret://git-") {
				return nil, invalidConfig
			}
		}
	}
	return configs, nil
}

func (c Configuration) validResources() bool {
	if c.HealthPath != "" && (!c.Monitor && !c.Healthcheck || !healthPath.MatchString(c.HealthPath) || strings.Contains(c.HealthPath, "//") || strings.Contains(c.HealthPath, "/.")) {
		return false
	}
	if c.Port < 0 || c.Port > 65535 || c.Publish < 0 || c.Publish > 65535 || c.Publish > 0 && c.Port == 0 {
		return false
	}
	if c.Domain == "" {
		return c.Provider == "" && !c.Monitor && !c.Healthcheck && !c.Rollback
	}
	return slug.MatchString(c.Domain) && c.Port > 0 && c.Provider == "npm" && (!c.Rollback || c.Healthcheck)
}
