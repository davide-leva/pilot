package server

import (
	"context"
	"strings"
)

// Only a proposal returned by the current tool call can inherit the live chat grant.
func (o observer) finishProposal(ctx context.Context, p principal, r *chatReply) {
	s := &r.Sources[len(r.Sources)-1]
	if s.Plan == "" || p.terminal == nil {
		return
	}
	s.Automatic = true
	r.Answer = p.lang.text("Execution stopped. Check Full Access and the resource status.")
	if !p.allow.permits("console:session", "") || !p.terminal.valid(p) || !proposalAllowed("chat", "", "", "") || o.engine == nil {
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(p.terminal.ctx, cancel)
	defer stop()
	if spec, ok := catalogTool(s.Tool); ok {
		o.applyCatalogProposal(ctx, p, spec, s, r)
		return
	}
	switch s.Tool {
	case "stack_plan", "service_recovery_plan", "host_check_plan":
		var version, host string
		if o.db.QueryRowContext(ctx, `SELECT version,host_id::text FROM operations WHERE id=$1 AND owner_id=$2 AND conversation_id=$3 AND proposed_by='chat' AND state='planned'`, s.Plan, p.user, p.conversation).Scan(&version, &host) != nil || !p.allow.permits("docker:plan", host) {
			return
		}
		if _, err := o.engine.Decide(ctx, p.user, s.Plan, version, false); err != nil {
			r.Answer = p.lang.text("Docker operation blocked. Check the host, container and active tasks.")
			return
		}
	case "dns_create_plan":
		var name, kind, value string
		if o.vault == nil || o.db.QueryRowContext(ctx, `SELECT resource,preview#>>'{item,record_type}',preview#>>'{item,value}' FROM assistant_reviews WHERE id=$1 AND owner_id=$2 AND conversation_id=$3 AND client='chat' AND scope='dns:plan' AND preview->>'action'='create'`, s.Plan, p.user, p.conversation).Scan(&name, &kind, &value) != nil || !p.allow.permits("dns:plan", name) || !p.allow.permits("dns:read", name) {
			return
		}
		if _, status, msg := o.runResource(ctx, o.vault, p.user, resourceRequest{ID: s.Plan}, nil); status != 200 {
			r.Answer = p.lang.diagnostic(msg)
			return
		}
		r.Answer = "Record **" + kind + p.lang.text("** created and verified on Cloudflare. `") + name + "` → `" + value + "`."
		s.publicationReceipt = r.Answer
		return
	case "deploy_plan", "proxy_plan", "dns_plan":
		var scope, key string
		if o.db.QueryRowContext(ctx, `SELECT scope,resource FROM assistant_reviews WHERE id=$1 AND owner_id=$2 AND conversation_id=$3 AND client='chat'`, s.Plan, p.user, p.conversation).Scan(&scope, &key) != nil || scope != strings.TrimSuffix(s.Tool, "_plan")+":plan" || !p.allow.permits(scope, key) {
			return
		}
		if s.Tool == "deploy_plan" {
			c, err := o.project(ctx, key)
			if err != nil {
				return
			}
			x := executor{api: o.api, vault: o.vault}
			if status, msg := x.queueRelease(ctx, o.engine, c, p.user, s.Plan); status != 200 {
				r.Answer = p.lang.diagnostic(msg)
				return
			}
		} else {
			_, status, msg := o.runProviderPlan(ctx, o.vault, p.user, "", providerSelection{ID: s.Plan}, true)
			if status != 200 {
				r.Answer = p.lang.diagnostic(msg)
				return
			}
			r.Answer = p.lang.text("Provider change verified for **") + key + "**."
			return
		}
	default:
		return
	}
	r.Answer = p.lang.text("Operation queued. Follow the outcome here in the chat.")
}
