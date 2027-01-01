package server

import (
	"context"
	"encoding/json"
	"net/netip"
	"pilot/internal/catalog"
)

func (o observer) createDNSPlan(ctx context.Context, p principal, key string, args json.RawMessage, params object, r observation) (observation, error) {
	if p.client != "chat" || p.conversation == "" || !p.allow.permits("dns:read", key) || !p.allow.permits("dns:plan", key) || !copilotEnabled() {
		return r, deniedRead
	}
	blocked := func(reason string) (observation, error) {
		r.Items = []object{{"state": "blocked", "resource": key, "reason": reason}}
		return r, nil
	}
	if key == "" || zoneName(key) != key {
		return blocked("Specifica il nome DNS completo nella zona configurata.")
	}
	var record catalog.Resource
	if len(params) != 5 || params["proxied"] == nil || params["ttl"] == nil || params["record_type"] == nil || params["value"] == nil || json.Unmarshal(args, &record) != nil {
		return r, badRead
	}
	record.Name = key
	if ip, err := netip.ParseAddr(record.Value); err == nil {
		if record.Proxied && ip.Unmap().IsPrivate() {
			return blocked("Per un indirizzo privato usa solo DNS, senza proxy Cloudflare.")
		}
		record.Value = ip.String()
	}
	if o.vault == nil || !catalog.StaticWritable(providerURL(dnsProvider())) {
		return blocked("Scrittura DNS non abilitata sul provider.")
	}
	return o.resourceProposal(ctx, p, key, catalog.Mutation{Action: "create", Kind: "records", Item: record}, r)
}
