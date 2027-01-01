package server

import (
	"context"
	"encoding/json"
	"net"
	"net/url"
	"strconv"

	"pilot/internal/catalog"
	"pilot/internal/operations"
)

// Only these catalog operations can be proposed by a chat. The model cannot
// select API paths, credentials, mutation kinds or confirmation identifiers.
type catalogAction struct {
	name, kind, action, description string
	fields                          []string
}

var chatActions = []catalogAction{
	{"proxy_create_plan", "routes", "create", "Crea proxy NPM per dominio verso URL HTTP(S) con porta.", []string{"upstream", "tls", "websocket"}},
	{"path_create_plan", "locations", "create", "Crea percorso su proxy statico Pilot per dominio verso URL HTTP(S) con porta.", []string{"path", "upstream"}},
	{"redirect_create_plan", "redirects", "create", "Crea redirect per dominio verso URL senza percorso. preserve mantiene il percorso.", []string{"upstream", "code", "preserve", "tls"}},
	{"stream_create_plan", "streams", "create", "Crea stream NPM. resource è l'IP in ascolto, port la porta, upstream è host:porta.", []string{"port", "protocol", "upstream"}},
	{"certificate_issue_plan", "certs", "create", "Emetti certificato DNS-01 per il dominio indicato.", nil},
	{"certificate_renew_plan", "certs", "renew", "Rinnova certificato gestito per dominio e provider_key da certificate_inventory.", []string{"provider_key"}},
	{"dns_delete_plan", "records", "delete", "Elimina record statico A, AAAA o CNAME per nome e provider_key da dns_records.", []string{"provider_key"}},
	{"proxy_delete_plan", "routes", "delete", "Elimina proxy statico per dominio e provider_key da proxy_routes.", []string{"provider_key"}},
	{"path_delete_plan", "locations", "delete", "Elimina percorso statico per dominio e provider_key da proxy_paths.", []string{"provider_key"}},
	{"redirect_delete_plan", "redirects", "delete", "Elimina redirect statico per dominio e provider_key da proxy_redirects.", []string{"provider_key"}},
	{"stream_delete_plan", "streams", "delete", "Elimina stream statico NPM. resource è il provider_key da proxy_streams.", nil},
}

func catalogTool(name string) (catalogAction, bool) {
	for _, spec := range chatActions {
		if name == spec.name {
			return spec, true
		}
	}
	return catalogAction{}, false
}
func (s catalogAction) scope() string {
	if s.kind == "records" {
		return "dns:plan"
	}
	return "proxy:plan"
}
func (s catalogAction) allowed(p principal, key string) bool {
	if p.client != "chat" || !p.allow.permits(s.scope(), key) {
		return false
	}
	if s.kind == "records" {
		return p.allow.permits("dns:read", key)
	}
	if s.kind == "certs" && (!p.allow.permits("certs:read", key) || !p.allow.permits("dns:plan", key)) {
		return false
	}
	return p.allow.permits("proxy:read", key)
}
func (s catalogAction) schema() object {
	props := object{"resource": object{"type": "string", "description": "Destinazione esatta richiesta"}}
	for _, field := range s.fields {
		schema := object{"type": "string"}
		switch field {
		case "tls", "preserve", "websocket":
			schema["type"] = "boolean"
		case "port":
			schema = object{"type": "integer", "minimum": 1, "maximum": 65535}
		case "protocol":
			schema["enum"] = []string{"tcp", "udp"}
		case "code":
			schema = object{"type": "integer", "enum": []int{301, 302, 303, 307, 308}}
		}
		props[field] = schema
	}
	return object{"type": "object", "properties": props, "required": append([]string{"resource"}, s.fields...), "additionalProperties": false}
}
func (s catalogAction) target(item catalog.Resource) string {
	switch s.kind {
	case "records":
		return item.Name
	case "streams":
		if s.action == "delete" {
			return item.Key
		}
		ip, _, _ := net.SplitHostPort(item.Listen)
		return ip
	}
	return item.Domain
}

// A successful local HTTP check cannot validate an IP on another interface.
// Only use fresh Docker evidence for hosts visible to this chat.
func (o observer) proxyBindingWarning(ctx context.Context, p principal, upstream string) string {
	u, err := url.Parse(catalog.ProxyOrigin(upstream))
	if err != nil || u.Hostname() == "" {
		return ""
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil {
		return ""
	}
	if ip.IsUnspecified() {
		return "Specifica l’indirizzo del backend raggiungibile dal proxy."
	}
	var host string
	if o.db.QueryRowContext(ctx, "SELECT h.id::text"+latest+" WHERE "+fresh+" AND "+online+" AND s.address=$1 LIMIT 1", ip.String()).Scan(&host) != nil ||
		!p.allow.permits("network:read", host) || !p.allow.permits("docker:read", host) {
		return ""
	}
	port, _ := strconv.Atoi(u.Port())
	check := observation{Tool: "port_lookup"}
	if o.readCheck(ctx, p, host, object{"port": float64(port), "protocol": "tcp"}, &check) == nil && len(check.Items) == 1 {
		warning, _ := check.Items[0]["proxy_warning"].(string)
		return warning
	}
	return ""
}

func (o observer) catalogProposal(ctx context.Context, p principal, s catalogAction, key string, args object, r observation) (observation, error) {
	if !s.allowed(p, key) || p.conversation == "" || !copilotEnabled() || o.vault == nil {
		return r, deniedRead
	}
	if key == "" || len(args) != 1+len(s.fields) {
		return r, badRead
	}
	fields := object{}
	for _, f := range s.fields {
		if args[f] == nil {
			return r, badRead
		}
		fields[f] = args[f]
	}
	data, _ := json.Marshal(fields)
	var item catalog.Resource
	if json.Unmarshal(data, &item) != nil || sensitiveInput.Match(data) {
		return r, badRead
	}
	if s.action != "create" {
		item.Key, _ = args["provider_key"].(string)
		if s.kind == "streams" {
			item.Key = key
		}
		if item.Key == "" {
			return r, badRead
		}
	} else if s.kind == "streams" {
		port, _ := args["port"].(float64)
		if port != float64(int(port)) || port < 1 || port > 65535 {
			return r, badRead
		}
		item.Listen = net.JoinHostPort(key, strconv.Itoa(int(port)))
	} else {
		item.Domain = key
	}
	if s.name == "proxy_create_plan" {
		if warning := o.proxyBindingWarning(ctx, p, item.Upstream); warning != "" {
			return blockedResource(r, key, warning)
		}
	}
	return o.resourceProposal(ctx, p, key, catalog.Mutation{Action: s.action, Kind: s.kind, Item: item}, r)
}

func (o observer) resourceProposal(ctx context.Context, p principal, key string, m catalog.Mutation, r observation) (observation, error) {
	provider := "npm"
	if m.Kind == "records" {
		if o.db.QueryRowContext(ctx, `SELECT kind FROM providers p WHERE kind<>'npm' AND domain_scope
 AND ($1='' OR EXISTS(SELECT FROM resource_bindings b WHERE b.provider=p.kind AND b.kind='records' AND b.resource=$1 AND b.desired->>'name'=$2))
 ORDER BY kind DESC LIMIT 1`, m.Item.Key, key).Scan(&provider) != nil {
			return blockedResource(r, key, "Verifica lo scope Domain dei provider DNS.")
		}
	}
	var in resourceRequest
	if o.db.QueryRowContext(ctx, "SELECT revision FROM providers p WHERE kind=$1 AND "+currentProvider, provider).Scan(&in.Revision) != nil {
		return blockedResource(r, key, "Inventario "+provider+" assente o scaduto. Sincronizza il provider.")
	}
	in.chatTarget = key
	in.Mutation = m
	result, status, msg := o.runResource(ctx, o.vault, p.user, in, &p)
	if status != 200 {
		return blockedResource(r, key, msg)
	}
	r.Link += "/review/" + result["id"].(string)
	r.Items = []object{{"resource": result["id"], "state": "planned", "expires_at": result["expires_at"], "preview": result["item"]}}
	return r, nil
}
func blockedResource(r observation, key, reason string) (observation, error) {
	r.Items = []object{{"state": "blocked", "resource": key, "reason": reason}}
	return r, nil
}
func (o observer) checkHostPlan(ctx context.Context, p principal, key string, r observation) (observation, error) {
	id, err := strconv.ParseInt(key, 10, 64)
	if err != nil || id < 1 || p.client != "chat" || !p.allow.permits("hosts:read", key) || o.engine == nil || p.conversation == "" {
		return r, deniedRead
	}
	plan, err := o.engine.Propose(ctx, p.user, id, operations.CheckHost, operations.Target{}, operations.Origin{Client: p.client, Conversation: p.conversation, Grant: p.grant})
	if err != nil {
		return blockedResource(r, key, "Controllo non disponibile. Verifica lo stato dell'agent.")
	}
	r.Items = []object{{"resource": plan.ID, "state": plan.State, "host": key}}
	return r, nil
}

func (o observer) applyCatalogProposal(ctx context.Context, p principal, s catalogAction, source *source, r *chatReply) {
	var key string
	if o.vault == nil || o.db.QueryRowContext(ctx, `SELECT resource FROM assistant_reviews WHERE id=$1 AND owner_id=$2 AND conversation_id=$3 AND client='chat' AND scope=$4 AND preview->>'action'=$5 AND preview->>'kind'=$6`, source.Plan, p.user, p.conversation, s.scope(), s.action, s.kind).Scan(&key) != nil || !s.allowed(p, key) {
		return
	}
	if _, status, msg := o.runResource(ctx, o.vault, p.user, resourceRequest{ID: source.Plan}, nil); status != 200 {
		r.Answer = p.lang.diagnostic(msg)
		return
	}
	operation := map[string]string{"create": p.lang.text("Creation verified"), "delete": p.lang.text("Deletion verified"), "renew": p.lang.text("Renewal verified")}[s.action]
	r.Answer = operation + p.lang.text(" on the provider for **") + key + "**."
	if s.name == "certificate_issue_plan" || s.name == "proxy_create_plan" {
		source.publicationReceipt = r.Answer
	}
}
