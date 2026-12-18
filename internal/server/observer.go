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
	Tool    string           `json:"tool"`
	Link    string           `json:"link"`
	Read    time.Time        `json:"read_at"`
	Items   []map[string]any `json:"items"`
	Partial bool             `json:"partial,omitempty"`
}

var deniedRead = errors.New("Strumento o risorsa non autorizzati.")
var badRead = errors.New("Parametri della lettura non validi.")
var missingRead = errors.New("Dati non disponibili.")
var readTools = []readTool{
	{"service_history", "services:read", "Ultima ora per ID servizio. Distingue campioni HTTP sulla destinazione corrente e altri segnali, con latenza p95, errori e ultimi allarmi.", "#/services", `SELECT s.id::text resource,s.name,last_sample observed_at,coalesce(last_sample<now()-interval '30 seconds',true) stale,samples,http_samples,failed_http,p95_ms,last_failed_http,
 (SELECT json_agg(ev) FROM (SELECT occurred_at,kind,severity,channel,delivery FROM monitor_events WHERE resource='service/'||s.id::text AND occurred_at>now()-interval '1 hour' ORDER BY occurred_at DESC LIMIT 5) ev) events
 FROM services s CROSS JOIN LATERAL (SELECT max(sampled_at) last_sample,count(*) samples,count(*) FILTER(WHERE http_target=md5(s.upstream)) http_samples,count(*) FILTER(WHERE http_target=md5(s.upstream) AND status IN ('down','error')) failed_http,
 percentile_disc(0.95) WITHIN GROUP (ORDER BY response_ms) FILTER(WHERE http_target=md5(s.upstream)) p95_ms,
 max(sampled_at) FILTER(WHERE http_target=md5(s.upstream) AND status IN ('down','error')) last_failed_http
 FROM monitor_samples WHERE service_id=s.id AND sampled_at>now()-interval '1 hour') stats`},
	{"release_history", "projects:read", "Rilasci confermati per nome progetto. Mostra stato, commit, esecuzione, ripristino e migrazioni irreversibili.", "#/deployment/projects", `SELECT project resource,confirmed_at observed_at,finished_at,state,plan->>'sha' sha,plan->>'run_id' run_id,plan->>'irreversible' irreversible,restored_id IS NOT NULL restored,owner_id IS NULL automatic FROM deployments WHERE confirmed_at IS NOT NULL`},
	{"host_status", "hosts:read", "Disponibilità, CPU e memoria degli host per ID host.", "#/dashboard", `SELECT h.id::text resource,h.hostname name,s.collected_at observed_at,` + online + ` online,NOT (` + fresh + ` AND ` + online + `) stale,s.metrics#>>'{cpu,usage_percent}' cpu_percent,s.metrics#>>'{memory,used}' memory_used,s.metrics#>>'{memory,total}' memory_total` + latest},
	{"network_status", "network:read", "Indirizzi, interfacce e porte in ascolto per ID host.", "#/network", `SELECT h.id::text resource,h.hostname name,s.collected_at observed_at,NOT (` + fresh + ` AND ` + online + `) stale,s.address,
 (SELECT jsonb_agg(jsonb_build_object('name',i->'name','up',i->'link_up','addresses',i->'addrs')) FROM jsonb_array_elements(nullif(s.metrics#>'{network,interfaces}','null')) i) interfaces,
 s.metrics#>'{network,listeners_available}' listeners_available,(SELECT jsonb_agg(jsonb_build_object('port',l->'port','protocol',l->'protocol')) FROM jsonb_array_elements(nullif(s.metrics#>'{network,listeners}','null')) l) listeners` + latest},
	{"docker_status", "docker:read", "Stato, immagine e aggiornamenti dei container per ID host.", "#/docker", `SELECT h.id::text resource,h.hostname name,d.collected_at observed_at,NOT coalesce(d.available AND d.collected_at>now()-interval '30 seconds' AND ` + online + `,false) stale,
 c->>'id' container_id,c->'names'->>0 container,c->>'state' state,c->>'image' image,c->'labels'->>'com.docker.compose.project' stack,c->>'network_mode' network_mode,c->'image_update'->'available' update_available,c->'image_update'->'checked_at' update_checked_at,c->'image_update'->'stale' update_stale
 FROM hosts h JOIN agents a ON a.host_id=h.id JOIN docker_environments d ON d.host_id=h.id LEFT JOIN LATERAL jsonb_array_elements(nullif(d.containers,'null')) c ON true`},
	{"service_diagnose", "services:read", "Stato e manutenzione per ID servizio. Solo http_probe=true conferma una misura HTTP diretta.", "#/services", `SELECT s.id::text resource,s.name,s.domain,s.tls,s.maintenance_until,m.sampled_at observed_at,coalesce(m.sampled_at<now()-interval '30 seconds',true) stale,coalesce(m.status,'unknown') status,m.response_ms,coalesce(m.http_target=md5(s.upstream),false) http_probe FROM services s LEFT JOIN LATERAL (SELECT * FROM monitor_samples WHERE service_id=s.id ORDER BY sampled_at DESC LIMIT 1)m ON true`},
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
	if p.client == "chat" && p.allow.permits("services:read", "") && p.allow.permits("docker:plan", "") && p.allow.permits("docker:read", "") {
		out = append(out, readTool{"service_recovery_plan", "services:read", "Su richiesta di ripristino di un servizio con container fermo prepara un piano di avvio. resource è l’ID numerico del servizio. Controlla manutenzione e inventario.", "#/operations", ""})
	}
	if p.terminal.matches(p) {
		if p.terminal.journal {
			out = append(out, readTool{"journal_test", "console:session", "Scrive e rilegge Messaggio di test da Pilot nel journal con tag pilot-test. Solo host " + strconv.FormatInt(p.terminal.host, 10) + ". Codice 0 conferma la rilettura.", "#/dashboard", ""})
		}
		out = append(out, readTool{"host_console", "console:session", "Terminale pilot-ai sulla sola risorsa " + strconv.FormatInt(p.terminal.host, 10) + ". diagnose misura stato e disponibilità. Se autorizzato, recover verifica il guasto prima di intervenire una sola volta e ripete le misure. Codice 0 indica successo.", "#/dashboard", ""})
	}
	return out
}
func (t readTool) schema() map[string]any {
	if t.name == "stack_plan" {
		return stackSchema()
	}
	props := object{"resource": object{"type": "string", "description": "ID o nome indicato nella descrizione. Stringa vuota per elencare le risorse autorizzate."}}
	required := []string{"resource"}
	if t.name == "host_console" {
		props["command"] = object{"type": "string", "enum": []string{"status", "repair", "verify"}}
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
	var params map[string]any
	if json.Unmarshal(args, &params) != nil || (name != "logs_search" && name != "stack_plan" && name != "host_console" && len(params) != 1) {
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
			if errors.Is(err, deniedRead) {
				outcome = "denied"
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
	switch name {
	case "service_recovery_plan":
		return o.servicePlan(ctx, p, key, result)
	case "journal_test":
		if !p.terminal.journal || key != strconv.FormatInt(p.terminal.host, 10) {
			return result, deniedRead
		}
		p.terminal.serial.Lock()
		defer p.terminal.serial.Unlock()
		code, e := p.terminal.run(ctx, p, "journal-test")
		if e != nil {
			return result, e
		}
		result.Items = append(result.Items, object{"resource": key, "exit_code": code})
	case "host_console":
		cmd, _ := params["command"].(string)
		if len(params) != 2 || key != strconv.FormatInt(p.terminal.host, 10) || !slices.Contains(p.terminal.commands(), cmd) {
			return result, badRead
		}
		p.terminal.serial.Lock()
		defer p.terminal.serial.Unlock()
		if cmd == "recover" || cmd == "diagnose" {
			item, e := p.terminal.sequence(ctx, p, cmd)
			if e != nil {
				return result, e
			}
			result.Items = append(result.Items, item)
			break
		}
		code, e := p.terminal.run(ctx, p, cmd)
		if e != nil {
			return result, e
		}
		p.terminal.mu.Lock()
		result.Items = append(result.Items, object{"resource": key, "command": cmd, "exit_code": code, "output": p.terminal.output})
		p.terminal.mu.Unlock()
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
	g := grants{}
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
				if f["stale"] == true {
					item["stale"] = true
				}
			}
			if len(matched) > 0 {
				item[tool.name] = matched
			}
		}
	}
	return nil
}
