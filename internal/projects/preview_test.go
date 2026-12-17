package projects

import (
	"strings"
	"testing"
)

func TestPreviewPolicy(t *testing.T) {
	p := Policy{Name: "studio", Host: "lab", Stack: "studio", Branch: "main", Workflow: "build", Service: "studio", Image: "registry/studio", Variable: "API_KEY", Ref: "secret://studio/api-key"}
	const config = `version: 1
name: studio
deploy:
  host: lab
  stack: studio
  compose: compose.yml
  triggers: [{event: build.success, workflow: build, branch: main}]
secrets: {API_KEY: secret://studio/api-key}
`
	const stack = `services:
  studio:
    image: registry/studio
    environment:
      API_KEY: ${API_KEY}
`
	if issue := p.Check([]byte(config), []byte(stack)); issue != "" {
		t.Fatal(issue)
	}
	for _, tc := range []struct{ from, to string }{
		{"host: lab", "host: prod"}, {"stack: studio", "stack: prod"}, {"compose.yml", "../compose.yml"},
		{"main", "other"}, {"build.success", "push"}, {"workflow: build", "workflow: publish"},
		{"secret://studio/api-key", "secret://other/key"}, {"${API_KEY}", "SENSITIVE"},
		{"registry/studio", "registry/other"}, {"    image:", "    volumes: [/:/data]\n    image:"},
		{"    image:", "    privileged: true\n    image:"}, {"    image:", "    build: .\n    image:"},
		{"    image:", "    image: registry/other\n    image:"}, {"host: lab", "host: &anchor lab"},
		{"name: studio", "name: studio\n---\nname: studio"},
	} {
		issue := p.Check([]byte(strings.ReplaceAll(config, tc.from, tc.to)), []byte(strings.ReplaceAll(stack, tc.from, tc.to)))
		if issue == "" || strings.Contains(issue, "SENSITIVE") {
			t.Errorf("unsafe result for %q: %q", tc.to, issue)
		}
	}
}
