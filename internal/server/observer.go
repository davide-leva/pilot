package server

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"pilot/internal/catalog"
	"pilot/internal/logs"
	"pilot/internal/operations"
	"pilot/internal/secrets"
)

// Grants are constructed by the authenticated transport. A missing scope
// always denies access. Resource keys are stable IDs, never display labels.
type grants map[string][]string
type principal struct {
	lang                        chatLanguage
	titleReview                 *titleReview
	mentions                    []chatMention
	view                        string
	session                     [32]byte
	terminal                    *consoleGrant
	user                        int64
	client, conversation, model string
	allow                       grants
	grant                       string
}
type observer struct {
	consoles *consoleRegistry
	api
	engine  *operations.Engine
	archive *logs.Broker
	vault   *secrets.Vault
}
type readTool struct{ name, scope, description, link, query string }
type observation struct {
	Recovery *recoveryHint    `json:"recovery,omitempty"`
	Tool     string           `json:"tool"`
	Link     string           `json:"link"`
	Read     time.Time        `json:"read_at"`
	Items    []map[string]any `json:"items"`
	Partial  bool             `json:"partial,omitempty"`
}

var deniedRead = errors.New("Strumento o risorsa non autorizzati.")
var badRead = errors.New("Parametri della lettura non validi.")
var missingRead = errors.New("Dati non disponibili.")
var readTools = []readTool{
	{"service_history", "services:read", "Ultima ora per ID servizio. samples conta i campioni, http_samples le verifiche distinte del dominio pubblico o della destinazione diretta indicata da http_scope. origin_checks e origin_errors riguardano il backend.", "#/services", serviceHistorySQL},
	{"release_history", "projects:read", "Rilasci confermati per nome progetto. Mostra stato, commit, esecuzione, ripristino e migrazioni irreversibili.", "#/deployment/projects", `SELECT project resource,confirmed_at observed_at,finished_at,state,plan->>'sha' sha,plan->>'run_id' run_id,plan->>'irreversible' irreversible,restored_id IS NOT NULL restored,owner_id IS NULL automatic FROM deployments WHERE confirmed_at IS NOT NULL`},
	{"host_status", "hosts:read", "Disponibilità, CPU e memoria degli host per ID host.", "#/dashboard", `SELECT h.id::text resource,h.hostname name,'console.shell.v1'=ANY(a.capabilities) shell,s.collected_at observed_at,` + online + ` online,NOT (` + fresh + ` AND ` + online + `) stale,s.metrics#>>'{cpu,usage_percent}' cpu_percent,s.metrics#>>'{memory,used}' memory_used,s.metrics#>>'{memory,total}' memory_total` + latest},
	{"network_status", "network:read", "Indirizzi, interfacce e porte in ascolto per ID host.", "#/network", `SELECT h.id::text resource,h.hostname name,s.collected_at observed_at,NOT (` + fresh + ` AND ` + online + `) stale,s.address,
 (SELECT jsonb_agg(jsonb_build_object('name',i->'name','up',i->'link_up','addresses',i->'addrs')) FROM jsonb_array_elements(nullif(s.metrics#>'{network,interfaces}','null')) i) interfaces,
 s.metrics#>'{network,listeners_available}' listeners_available,(SELECT jsonb_agg(jsonb_build_object('port',l->'port','protocol',l->'protocol')) FROM jsonb_array_elements(nullif(s.metrics#>'{network,listeners}','null')) l) listeners` + latest},
	{"docker_status", "docker:read", "Stato, immagine e aggiornamenti dei container per ID host.", "#/docker", `SELECT h.id::text resource,h.hostname name,d.collected_at observed_at,NOT coalesce(d.available AND d.collected_at>now()-interval '30 seconds' AND ` + online + `,false) stale,
 c->>'id' container_id,c->'names'->>0 container,c->>'state' state,c->>'image' image,c->'labels'->>'com.docker.compose.project' stack,c->>'network_mode' network_mode,c->'image_update'->'available' update_available,c->'image_update'->'checked_at' update_checked_at,c->'image_update'->'stale' update_stale
 FROM hosts h JOIN agents a ON a.host_id=h.id JOIN docker_environments d ON d.host_id=h.id LEFT JOIN LATERAL jsonb_array_elements(nullif(d.containers,'null')) c ON true`},
	{"service_diagnose", "services:read", "Diagnosi per ID servizio. reason spiega lo stato. checks.public misura il dominio, checks.origin il backend, checks.tls il certificato pubblico. Ogni verifica ha esito, dettaglio e data.", "#/services", `SELECT s.id::text resource,s.name,s.domain,s.tls,s.maintenance_until,m.sampled_at observed_at,m.sampled_at IS NULL stale,
 h.status->>'code' status,h.status->>'message' reason,h.status->'checks' checks,h.status->'response_ms' response_ms,
 (h.status#>>'{checks,public,http}' IS NOT NULL OR coalesce(m.http_target=md5(s.upstream),false)) http_probe
 FROM services s JOIN service_health h USING(id) LEFT JOIN LATERAL (SELECT * FROM monitor_samples WHERE service_id=s.id AND health_revision=s.health_revision AND sampled_at>now()-interval '16 seconds' ORDER BY sampled_at DESC LIMIT 1)m ON true`},
	{"dns_status", "dns:read", "Verifica record DNS e differenze rispetto ai valori gestiti per dominio.", "#/resources/records", `SELECT item->>'name' resource,item->>'record_type' record_type,p.checked_at observed_at,NOT coalesce((` + currentProvider + `),false) stale,(b.desired->>'value'=item->>'value') aligned FROM providers p CROSS JOIN jsonb_array_elements(p.snapshot->'records') item LEFT JOIN resource_bindings b ON b.provider=p.kind AND b.kind='records' AND b.resource=item->>'key' WHERE p.kind='cloudflare'`},
	{"proxy_status", "proxy:read", "Verifica proxy, TLS e corrispondenza della destinazione per dominio.", "#/resources/routes", `SELECT item->>'domain' resource,item->'enabled' enabled,item->'tls' tls,p.checked_at observed_at,NOT coalesce((` + currentProvider + `),false) stale,(item->>'upstream'=coalesce(s.upstream,b.desired->>'upstream')) aligned FROM providers p CROSS JOIN jsonb_array_elements(p.snapshot->'routes') item LEFT JOIN resource_bindings b ON b.provider=p.kind AND b.kind='routes' AND b.resource=item->>'key' LEFT JOIN services s ON s.id=b.service_id WHERE p.kind='npm'`},
	{"certificate_status", "certs:read", "Scadenze dei certificati per dominio.", "#/resources/certs", `SELECT c->>'domain' resource,c->>'expires_at' expires_at,p.checked_at observed_at,NOT coalesce((` + currentProvider + `),false) stale FROM providers p CROSS JOIN jsonb_array_elements(p.snapshot->'certs') c WHERE p.kind='npm'`},
	{"project_status", "projects:read", "Build, ultima release sana e variabili mancanti per nome progetto.", "#/deployment/projects", ""},
	{"operation_status", "operations:read", "Piani e job dell’utente per ID operazione.", "#/operations", `SELECT id resource,action,state,progress,job_id,created_at,verified_at,now() observed_at,false stale,
 (SELECT json_agg(c) FROM operation_checks c WHERE c.id=operations.id AND ($4::jsonb ? '*' OR $4::jsonb ? c.service_id)) checks FROM operations WHERE owner_id=$3
 UNION ALL SELECT id,scope,state,NULL,job_id,created_at,NULL,now(),false,NULL FROM assistant_review_status WHERE owner_id=$3`},
	{"logs_search", "logs:read", "Eventi dell’host nelle ultime 24 ore, senza testo grezzo. Richiede ID host.", "#/logs", ""},
}

func (g grants) permits(scope, key string) bool {
	ids := g[scope]
	return slices.Contains(ids, "*") || key != "" && slices.Contains(ids, key) || key == "" && len(ids) > 0
}
func (p principal) tools() []readTool {
	var out []readTool
	for _, t := range allTools() {
		if p.allow.permits(t.scope, "") {
			out = append(out, t)
		}
	}
	if p.client == "chat" && p.allow.permits("catalog:read", "*") {
		for _, list := range [][]readTool{chatInventory, chatChecks} {
			for _, t := range list {
				if p.allow.permits(t.scope, "*") {
					out = append(out, t)
				}
			}
		}
	}
	if p.client == "chat" && copilotEnabled() {
		for _, s := range chatActions {
			if s.allowed(p, "*") {
				out = append(out, readTool{s.name, s.scope(), s.description, "#/operations", ""})
			}
		}
		if p.allow.permits("docker:plan", "*") && p.allow.permits("hosts:read", "*") {
			out = append(out, readTool{"host_check_plan", "docker:plan", "Richiede all'agent una nuova verifica di inventario per ID host.", "#/operations", ""})
		}
	}
	if p.client == "chat" && p.allow.permits("dns:plan", "") && p.allow.permits("dns:read", "") {
		out = append(out, readTool{"dns_create_plan", "dns:plan", "Crea un nuovo record DNS Cloudflare nella zona configurata. resource è il nome completo. Usa A per IPv4, AAAA per IPv6, CNAME per un alias. Solo su richiesta esplicita. Non modifica record esistenti.", "#/operations", ""})
	}
	if p.client == "chat" && p.allow.permits("services:read", "") && p.allow.permits("docker:plan", "") && p.allow.permits("docker:read", "") {
		out = append(out, readTool{"service_recovery_plan", "services:read", "Su richiesta di ripristino di un servizio con container fermo prepara un piano di avvio. resource è l’ID numerico del servizio. Controlla manutenzione e inventario.", "#/operations", ""})
	}
	if p.terminal.matches(p) && p.allow.permits("console:session", "") {
		if canPublishService(p) {
			out = append(out, readTool{"service_create", "services:read", "Crea e pubblica un Servizio Pilot con proxy, certificato TLS e DNS gestiti. resource è il dominio. Per Docker usa ID ambiente e ID completo container, altrimenti 0 e stringa vuota.", "#/services", ""})
		}
		out = append(out, readTool{"host_console", "console:session", "Esegue un comando shell su un host abilitato. resource è l’ID numerico dell’host. La shell può essere persistente. Usa percorsi assoluti.", "#/dashboard", ""})
	}
	return out
}
func (t readTool) schema() map[string]any {
	if s, ok := catalogTool(t.name); ok {
		return s.schema()
	}
	if t.name == "stack_plan" {
		return stackSchema()
	}
	props := object{"resource": object{"type": "string", "description": "ID o nome indicato nella descrizione. Stringa vuota per elencare le risorse autorizzate."}}
	required := extraSchema(t, props, []string{"resource"})
	if t.name == "dns_create_plan" {
		props["resource"] = object{"type": "string", "description": "Nome DNS completo in minuscolo"}
		props["record_type"] = object{"type": "string", "enum": []string{"A", "AAAA", "CNAME"}}
		props["value"] = object{"type": "string", "description": "IP o destinazione CNAME richiesta"}
		props["ttl"] = object{"type": "integer", "description": "1 (automatico) salvo esplicita indicazione da 60 a 86400 secondi"}
		props["proxied"] = object{"type": "boolean", "description": "false salvo richiesta esplicita di proxy Cloudflare. Sempre false per IP privati."}
		required = append(required, "record_type", "value", "ttl", "proxied")
	}
	if t.name == "service_create" {
		for _, field := range []string{"name", "upstream", "tls", "websocket", "docker_env_id", "docker_container_id"} {
			kind := "string"
			switch field {
			case "tls", "websocket":
				kind = "boolean"
			case "docker_env_id":
				kind = "integer"
			}
			props[field] = object{"type": kind}
			required = append(required, field)
		}
	}
	if t.name == "host_console" {
		props["command"] = object{"type": "string", "description": "Comando shell senza input interattivo"}
		required = append(required, "command")
	}
	if t.name == "logs_search" {
		props["resource"] = object{"type": "string", "description": "ID numerico dell’host."}
		props["minutes"] = object{"type": "integer", "minimum": 1, "maximum": 1440}
		props["limit"] = object{"type": "integer", "minimum": 1, "maximum": 30}
		required = append(required, "minutes", "limit")
	}
	return object{"type": "object", "properties": props, "required": required, "additionalProperties": false}
}

var resourceKey = regexp.MustCompile(`^[a-zA-Z0-9._*-]{0,160}$`)

func (o observer) read(ctx context.Context, p principal, name string, args json.RawMessage) (result observation, err error) {
	var t readTool
	for _, tool := range p.tools() {
		if tool.name == name {
			t = tool
			break
		}
	}
	action, mutating := catalogTool(name)
	inventory := chatTool(chatInventory, t.name)
	check := chatTool(chatChecks, t.name)
	var params map[string]any
	if json.Unmarshal(args, &params) != nil || (name != "service_create" && !mutating && !inventory && !check && name != "dns_create_plan" && name != "logs_search" && name != "stack_plan" && name != "host_console" && len(params) != 1) {
		return result, badRead
	}
	key, ok := params["resource"].(string)
	if !ok || !resourceKey.MatchString(key) || key == "*" {
		return result, badRead
	}
	auditName := t.name
	if auditName == "" {
		auditName = "unknown"
	}
	defer func() {
		outcome := "ok"
		if err != nil {
			outcome = "unavailable"
			switch {
			case errors.Is(err, deniedRead):
				outcome = "denied"
			case err == commandSensitive:
				outcome = "sensitive_command"
			case err == commandInvalid || err == badRead:
				outcome = "invalid_parameters"
			}
		}
		if err != nil || len(result.Items) == 0 {
			key = ""
		}
		if _, e := o.db.ExecContext(ctx, "INSERT INTO observer_audit(user_id,client,tool,resource,outcome,conversation_id,model) VALUES($1,$2,$3,$4,$5,nullif($6,'')::uuid,$7)", p.user, p.client, auditName, key, outcome, p.conversation, p.model); e != nil {
			result = observation{}
			err = missingRead
		}
	}()
	if t.name == "" || !p.allow.permits(t.scope, key) {
		return result, deniedRead
	}
	result = observation{Tool: name, Link: t.link, Read: time.Now().UTC(), Items: []map[string]any{}}
	if mutating {
		return o.catalogProposal(ctx, p, action, key, params, result)
	}
	offset := 0
	if inventory || check {
		schema := t.schema()["properties"].(object)
		for k := range params {
			if schema[k] == nil {
				return result, badRead
			}
		}
		if n, ok := params["offset"]; ok {
			num, ok := n.(float64)
			if !ok || num < 0 || num > 10000 || num != float64(int(num)) {
				return result, badRead
			}
			offset = int(num)
		}
	}
	switch name {
	case "service_check", "port_lookup", "gitea_repositories", "gitea_branches", "pilot_validate":
		err = o.readCheck(ctx, p, key, params, &result)
		result.Items = result.Items[min(offset, len(result.Items)):]
	case "service_create":
		return o.createChatService(ctx, p, key, params, args, result)
	case "host_check_plan":
		return o.checkHostPlan(ctx, p, key, result)
	case "dns_create_plan":
		return o.createDNSPlan(ctx, p, key, args, params, result)
	case "service_recovery_plan":
		return o.servicePlan(ctx, p, key, result)
	case "host_console":
		cmd, _ := params["command"].(string)
		if len(params) != 2 || !p.terminal.matches(p) {
			return result, deniedRead
		}
		item, e := p.terminal.run(ctx, p, key, cmd)
		if e != nil {
			return result, e
		}
		result.Items = append(result.Items, item)
		// The console has its own byte limit. Keep the receipt even for a large result.
		result.Partial = item["truncated"] == true
		return result, nil
	case "proxy_plan", "dns_plan", "deploy_plan":
		return o.domainPlan(ctx, p, t, key, result)
	case "stack_plan":
		return o.stackPlan(ctx, p, key, "", params, result)
	case "project_status":
		err = o.projectFacts(ctx, p, key, &result)
	case "logs_search":
		var bounds struct{ Minutes, Limit int }
		if len(params) != 3 || params["minutes"] == nil || params["limit"] == nil || json.Unmarshal(args, &bounds) != nil || bounds.Minutes < 1 || bounds.Minutes > 1440 || bounds.Limit < 1 || bounds.Limit > 30 {
			return result, badRead
		}
		err = o.logFacts(ctx, key, &result, bounds.Minutes, bounds.Limit)
	default:
		var raw []byte
		ids, _ := json.Marshal(p.allow[t.scope])
		arguments := []any{key, ids}
		if name == "operation_status" {
			services, _ := json.Marshal(p.allow["services:read"])
			arguments = append(arguments, p.user, services)
		}
		q := `SELECT coalesce(json_agg(r),'[]') FROM (SELECT * FROM (` + t.query + `) f WHERE ($1='' OR resource=$1) AND ($2::jsonb ? '*' OR $2::jsonb ? resource) ORDER BY observed_at DESC NULLS LAST,resource LIMIT 31)r`
		if inventory {
			q = `SELECT coalesce(json_agg(r),'[]') FROM (SELECT * FROM (` + t.query + `) f WHERE ($1='' OR resource=$1) AND ($2::jsonb ? '*' OR $2::jsonb ? resource) ORDER BY observed_at DESC NULLS LAST,resource,to_jsonb(f) LIMIT 31 OFFSET $3)r`
			arguments = append(arguments, offset)
		}
		if e := o.db.QueryRowContext(ctx, q, arguments...).Scan(&raw); e != nil || json.Unmarshal(raw, &result.Items) != nil {
			err = missingRead
		}
	}
	if err != nil {
		return observation{}, err
	}
	if len(result.Items) > 30 {
		result.Partial = true
		result.Items = result.Items[:30]
	}
	if name == "service_diagnose" {
		if e := o.diagnose(ctx, p, result.Items); e != nil {
			return observation{}, e
		}
	}
	size := 0
	for i, item := range result.Items {
		b, _ := json.Marshal(item)
		size += len(b)
		if size > 16000 {
			result.Partial = true
			result.Items = result.Items[:i]
			break
		}
	}
	return result, nil
}
func (o observer) projectFacts(ctx context.Context, p principal, key string, r *observation) error {
	configs, err := o.configurations(ctx)
	if err != nil {
		return missingRead
	}
	var names []string
	if catalog.Lab {
		names = append(names, "studio")
	}
	for _, cfg := range configs {
		names = append(names, cfg.Name)
	}
	for _, name := range names {
		if key != "" && key != name || !p.allow.permits("projects:read", name) {
			continue
		}
		c, e := o.project(ctx, name)
		if e != nil {
			return missingRead
		}
		choices, e := sources(ctx, o.db, c)
		if e != nil {
			return missingRead
		}
		pins, e := projectPins(ctx, o.db, c, choices)
		if e != nil {
			return missingRead
		}
		missing := []string{}
		for variable, pin := range pins {
			if pin.Version == 0 {
				missing = append(missing, variable)
			}
		}
		slices.Sort(missing)
		var raw []byte
		e = o.db.QueryRowContext(ctx, `SELECT json_build_object('resource',$1::text,'observed_at',now(),'stale',false,
 'build',(SELECT json_build_object('run',run_id,'status',status,'sha',sha,'digest',digest,'at',received_at) FROM project_builds WHERE project=$1 AND origin=$2 AND repo_id=$3 ORDER BY run_id DESC,attempt DESC LIMIT 1),
 'deployment',(SELECT state FROM deployments WHERE scope=$4 AND confirmed_at IS NOT NULL ORDER BY confirmed_at DESC LIMIT 1),
 'healthy',(SELECT json_build_object('run',plan->'run_id','digest',plan->'digest','at',finished_at) FROM deployments WHERE scope=$4 AND state='healthy' ORDER BY finished_at DESC LIMIT 1))`, name, c.Origin, c.Repository.ID, scopeOf(c)).Scan(&raw)
		var row map[string]any
		if e != nil || json.Unmarshal(raw, &row) != nil {
			return missingRead
		}
		row["missing_variables"] = missing
		r.Items = append(r.Items, row)
		if len(r.Items) > 30 {
			break
		}
	}
	return nil
}
func (o observer) logFacts(ctx context.Context, key string, r *observation, minutes, limit int) error {
	id, err := strconv.ParseInt(key, 10, 64)
	if err != nil || id < 1 {
		return badRead
	}
	if o.archive == nil || !o.archive.Archived() {
		return missingRead
	}
	rows, err := o.archive.History(ctx, []logs.Source{{Host: id, ID: "host"}})
	if err != nil {
		return missingRead
	}
	slices.SortFunc(rows, func(a, b logs.Record) int { return b.Timestamp.Compare(a.Timestamp) })
	for _, line := range rows {
		if line.Timestamp.Before(r.Read.Add(-time.Duration(minutes)*time.Minute)) || line.Timestamp.After(r.Read) {
			continue
		}
		if len(r.Items) == limit {
			r.Partial = true
			break
		}
		category := "evento"
		for _, word := range []string{"timeout", "refused", "denied", "failed", "restart", "unreachable", "panic"} {
			if strings.Contains(strings.ToLower(line.Message), word) {
				category = word
				break
			}
		}
		r.Items = append(r.Items, map[string]any{"resource": key, "observed_at": line.Timestamp, "level": line.Level, "category": category, "stale": time.Since(line.Timestamp) > time.Hour})
	}
	return nil
}

func adminGrants() grants {
	g := grants{"catalog:read": {"*"}}
	for _, t := range readTools {
		g[t.scope] = []string{"*"}
	}
	return g
}

// A service grant alone never delegates access to DNS, proxy or TLS.
// Read only the intersections, then attach facts to their exact domains.
func (o observer) diagnose(ctx context.Context, p principal, items []map[string]any) error {
	for _, tool := range readTools {
		switch tool.name {
		case "dns_status", "proxy_status", "certificate_status":
		default:
			continue
		}
		var domains []string
		for _, item := range items {
			domain, _ := item["domain"].(string)
			if domain == "" || !p.allow.permits(tool.scope, domain) {
				item[tool.name] = "scope_required"
				continue
			}
			domains = append(domains, domain)
			item[tool.name] = "unknown"
		}
		if len(domains) == 0 {
			continue
		}
		filter, _ := json.Marshal(domains)
		var raw []byte
		var facts []map[string]any
		query := `SELECT coalesce(json_agg(f),'[]') FROM (SELECT * FROM (` + tool.query + `) records WHERE $1::jsonb ? resource LIMIT 100)f`
		if o.db.QueryRowContext(ctx, query, filter).Scan(&raw) != nil || json.Unmarshal(raw, &facts) != nil {
			return missingRead
		}
		for _, item := range items {
			var matched []map[string]any
			for _, f := range facts {
				if item["domain"] != f["resource"] {
					continue
				}
				matched = append(matched, f)
				// Provider inventory has its own freshness, independent of live checks.
			}
			if len(matched) > 0 {
				item[tool.name] = matched
			}
		}
	}
	return nil
}
