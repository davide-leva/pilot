package server

import (
	"context"
	"encoding/json"
	"strconv"

	"pilot/internal/catalog"
)

func canPublishService(p principal) bool {
	if !p.terminal.matches(p) || p.conversation == "" || !copilotEnabled() || catalog.Lab {
		return false
	}
	for _, scope := range []string{"console:session", "services:read", "dns:read", "dns:plan", "proxy:read", "proxy:plan", "certs:read", "network:read", "docker:read"} {
		if !p.allow.permits(scope, "*") {
			return false
		}
	}
	return true
}

func (o observer) createChatService(ctx context.Context, p principal, key string, params object, args json.RawMessage, r observation) (observation, error) {
	if !canPublishService(p) || !proposalAllowed("chat", "", "", "") || o.vault == nil || !p.terminal.valid(p) {
		return r, deniedRead
	}
	invalid := func() (observation, error) {
		return blockedResource(r, key, "Controlla dominio, nome, URL del backend e riferimento Docker.")
	}
	if len(params) != 7 || zoneName(key) != key || key == "" {
		return invalid()
	}
	for _, field := range []string{"name", "upstream", "tls", "websocket", "docker_env_id", "docker_container_id"} {
		if params[field] == nil {
			return invalid()
		}
	}
	var input serviceInput
	if json.Unmarshal(args, &input) != nil || input.Env < 0 || catalog.ProxyOrigin(input.Upstream) == "" || sensitiveInput.MatchString(input.Name) {
		return invalid()
	}
	input.Domain = key
	ctx, cancel := context.WithTimeout(ctx, certificateTimeout)
	defer cancel()
	stop := context.AfterFunc(p.terminal.ctx, cancel)
	defer stop()
	if warning := o.proxyBindingWarning(ctx, p, input.Upstream); warning != "" {
		return blockedResource(r, key, warning)
	}
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		return r, missingRead
	}
	defer tx.Rollback()
	id, status, msg := saveService(ctx, tx, 0, &input)
	if status != 200 {
		return blockedResource(r, key, msg)
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", p.user, "Service created from chat · "+input.Name); err != nil {
		return r, missingRead
	}
	result, err := publishInTx(ctx, o.db, tx, o.vault, p.user, id, "", true)
	if err != nil {
		return blockedResource(r, key, err.Error())
	}
	r.Items = []object{{"resource": strconv.FormatInt(id, 10), "domain": key, "published": result.Published, "publication_error": result.Failure}}
	return r, nil
}
