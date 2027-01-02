package projects

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Compose treats "cache:" and "cache: {}" as the same declaration.
func decodeCompose(raw []byte, doc *compose) bool {
	if !decode(raw, doc) {
		return false
	}
	for name, options := range doc.Volumes {
		if options == nil {
			doc.Volumes[name] = map[string]any{}
		}
	}
	return true
}

// Compare the JSON representation stored with the import. YAML numbers in
// long-form options can come back as float64 after the database round trip.
func (p Policy) matchesCompose(doc compose) bool {
	containers := map[string]bool{}
	for _, service := range doc.Services {
		if name := service.ContainerName; name != "" {
			if !identifier.MatchString(name) || containers[name] {
				return false
			}
			containers[name] = true
		}
		for _, mount := range service.Volumes {
			switch v := mount.(type) {
			case string:
				if strings.TrimSpace(v) == "" || strings.ContainsRune(v, 0) {
					return false
				}
			case map[string]any:
				kind, _ := v["type"].(string)
				target, _ := v["target"].(string)
				if kind == "" || target == "" {
					return false
				}
			default:
				return false
			}
		}
	}
	got, err := json.Marshal(doc)
	if err != nil {
		return false
	}
	want, err := json.Marshal(compose{Services: p.Services, Volumes: p.Volumes})
	return err == nil && bytes.Equal(got, want)
}

func (p Policy) DeployCapability() string {
	if !p.Imported {
		return "compose.deploy.v1"
	}
	for _, s := range p.Services {
		if s.ContainerName != "" {
			return "compose.deploy.v4"
		}
	}
	if len(p.Volumes) > 0 {
		return "compose.deploy.v3"
	}
	for _, s := range p.Services {
		if len(s.Volumes) > 0 {
			return "compose.deploy.v3"
		}
	}
	return "compose.deploy.v2"
}
