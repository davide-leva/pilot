package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	instance "pilot/internal/settings"

	"pilot/internal/operations"
	"strconv"
)

var planTools = []readTool{
	{"proxy_plan", "proxy:plan", "Prepara il riallineamento della rotta gestita per dominio.", "#/operations", ""},
	{"dns_plan", "dns:plan", "Prepara il riallineamento del record DNS gestito per dominio.", "#/operations", ""},
	{"deploy_plan", "deploy:plan", "Prepara il deploy dell’ultima build verificata per nome progetto.", "#/operations", ""},
	{"stack_plan", "docker:plan", "Prepara avvio, arresto o riavvio su un host. resource è l’ID host. Compila solo uno tra container (ID completo) e stack (nome Compose), l’altro è stringa vuota.", "#/operations", ""},
}

func allTools() []readTool { return append(append([]readTool{}, readTools...), planTools...) }
func knownScope(scope string) bool {
	for _, t := range allTools() {
		if scope == t.scope {
			return true
		}
	}
	return false
}
func copilotEnabled() bool {
	// An explicit server policy takes precedence over the old setup default.
	mode := os.Getenv("PILOT_AI_MODE")
	if mode == "" {
		mode = instance.Get("PILOT_AI_MODE")
	}
	return mode == "" || mode == "copilot"
}
func grantID(d delegation) string {
	b, _ := json.Marshal(d)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func proposalAllowed(client, grant, scope, key string) bool {
	switch client {
	case "":
		return true
	case "chat":
		return instance.Get("PILOT_AI_ENABLED") == "1" && copilotEnabled()
	}
	if cfg := mcpSettings(); cfg != nil {
		for _, d := range cfg.clients {
			if "mcp/"+d.Client == client && grantID(d) == grant && d.Resources.permits(scope, key) {
				return true
			}
		}
	}
	return false
}

func stackSchema() object {
	return object{"type": "object", "additionalProperties": false, "required": []string{"resource", "action", "container", "stack"}, "properties": object{
		"resource": object{"type": "string"}, "action": object{"type": "string", "enum": []string{"docker.start", "docker.stop", "docker.restart"}},
		"container": object{"type": "string"}, "stack": object{"type": "string"}}}
}
func (o observer) stackPlan(ctx context.Context, p principal, key, service string, args object, r observation) (observation, error) {
	host, err := strconv.ParseInt(key, 10, 64)
	action, _ := args["action"].(string)
	container, cok := args["container"].(string)
	stack, sok := args["stack"].(string)
	if err != nil || host <= 0 || len(args) != 4 || !cok || !sok || (stack == "") == (container == "") || !resourceKey.MatchString(stack) || !resourceKey.MatchString(container) || (action != "docker.start" && action != "docker.restart" && action != "docker.stop" && !(p.client == "chat" && action == "docker.update" && container != "" && stack == "")) {
		return r, badRead
	}
	if o.engine == nil || !p.allow.permits("docker:read", key) {
		return r, deniedRead
	}
	plan, err := o.engine.Propose(ctx, p.user, host, action, operations.Target{Container: container, Stack: stack, Service: service}, operations.Origin{Client: p.client, Conversation: p.conversation, Grant: p.grant})
	if err != nil {
		return r, fmt.Errorf("Piano Docker bloccato. Verifica stato dell’host, destinazione e dipendenze di rete.")
	}
	var raw []byte
	args = nil
	if o.db.QueryRowContext(ctx, `SELECT json_build_object('resource',id,'state',state,'action',action,'expires_at',expires_at,'steps',baseline#>'{docker,steps}','current',baseline#>>'{docker,update,current}','digest',baseline#>>'{docker,update,digest}','impact','Possibile interruzione. Verifica Docker e servizi associati. Ripristino manuale.') FROM operations WHERE id=$1`, plan.ID).Scan(&raw) != nil || json.Unmarshal(raw, &args) != nil {
		return r, missingRead
	}
	r.Link += "/" + key + "/" + plan.ID
	r.Items = []map[string]any{args}
	return r, nil
}
