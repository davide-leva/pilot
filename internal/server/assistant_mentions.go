package server

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

// Mentions carry an inventory reference, never a provider payload. Resolve them
// again at send time so a renamed or removed resource cannot silently retarget.
type chatMention struct {
	Token    string `json:"token"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Detail   string `json:"detail"`
	Resource string `json:"resource"`
	ID       string `json:"id"`
}

const mentionCatalog = `WITH entries(kind,name,detail,resource,id) AS (
 SELECT 'host',h.hostname,coalesce(s.address,'')||' · ID '||h.id,h.id::text,h.id::text` + latest + `
 UNION ALL SELECT 'service',domain,name||' · ID '||id,id::text,id::text FROM services
 UNION ALL SELECT 'project',name,concat_ws(' · ',config->>'Branch',config->>'environment',config->>'Host'),name,name FROM project_configs
 UNION ALL SELECT 'container',ltrim(c#>>'{names,0}','/'),concat_ws(' · ',h.hostname,c#>>'{labels,com.docker.compose.project}',c->>'state'),h.id::text,c->>'id'
 FROM docker_environments d JOIN hosts h ON h.id=d.host_id CROSS JOIN jsonb_array_elements(d.containers)c
 WHERE d.local_id='local' AND c->>'id' IS NOT NULL
 UNION ALL SELECT DISTINCT 'stack',c#>>'{labels,com.docker.compose.project}',h.hostname,h.id::text,c#>>'{labels,com.docker.compose.project}'
 FROM docker_environments d JOIN hosts h ON h.id=d.host_id CROSS JOIN jsonb_array_elements(d.containers)c WHERE d.local_id='local'
 UNION ALL SELECT k.kind,coalesce(item->>'domain',item->>'name',item->>'listen')||coalesce(item->>'path',''),
 concat_ws(' · ',p.kind,item->>'record_type',item->>'protocol',item->>'listen',CASE WHEN item->>'record_type' IN ('A','AAAA','CNAME') THEN item->>'value' END),
 coalesce(item->>'domain',item->>'name',item->>'key'),item->>'key'
 FROM providers p CROSS JOIN (VALUES ('records','dns'),('routes','proxy'),('locations','path'),('redirects','redirect'),('streams','stream'),('certs','cert')) k(collection,kind)
 CROSS JOIN jsonb_array_elements(nullif(p.snapshot->k.collection,'null')) item
 WHERE item->>'key' IS NOT NULL
 ), catalog AS (
 SELECT '@'||kind||':'||left(regexp_replace(name,'[^a-zA-Z0-9._-]+','-','g'),80)||'#'||
 CASE WHEN kind IN ('host','service') THEN id ELSE left(md5(kind||'/'||resource||'/'||id),12) END token,
 kind,name,detail,resource,id FROM entries WHERE name<>'' AND id<>'' AND resource<>''
 ) `

func (o observer) mentions(w http.ResponseWriter, r *http.Request, p principal) {
	var in struct{ Query, Kind string }
	if !bodyJSON(w, r, &in) || len(in.Query) > 256 || len(in.Kind) > 24 {
		fail(w, 400, "Ricerca non valida")
		return
	}
	if !canMention(p) {
		fail(w, 403, "Catalogo non disponibile")
		return
	}
	var raw []byte
	err := o.db.QueryRowContext(r.Context(), mentionCatalog+`
 SELECT coalesce(json_agg(t),'[]') FROM (
 SELECT token,kind,name,detail FROM catalog
 WHERE ($2='' OR kind=$2) AND strpos(lower(concat_ws(' ',kind,name,detail,token)),lower($1))>0
 ORDER BY (lower(name)=lower($1)) DESC,(strpos(lower(name),lower($1))=1) DESC,
 row_number() OVER (PARTITION BY kind ORDER BY lower(name),token),
 CASE kind WHEN 'service' THEN 0 WHEN 'host' THEN 1 WHEN 'project' THEN 2 ELSE 3 END,kind,token LIMIT 30
 )t`, strings.TrimSpace(in.Query), in.Kind).Scan(&raw)
	if err != nil {
		unavailable(w)
		return
	}
	w.Write(raw)
}
func canMention(p principal) bool {
	if p.client != "chat" {
		return false
	}
	for _, scope := range []string{"catalog:read", "hosts:read", "services:read", "projects:read", "docker:read", "dns:read", "proxy:read", "certs:read"} {
		if !p.allow.permits(scope, "*") {
			return false
		}
	}
	return true
}

var mentionPattern = regexp.MustCompile(`@(host|service|project|container|stack|dns|proxy|path|redirect|stream|cert):[a-zA-Z0-9._-]+#[a-zA-Z0-9_]+`)

func (o observer) resolveMentions(ctx context.Context, p *principal, text string) (string, string) {
	parts := strings.Fields(text)
	if len(parts) == 0 {
		return text, ""
	}
	command := parts[0]
	if command == "/console" && len(parts) > 1 {
		// The operator's shell command must stay byte-for-byte intact.
		if !strings.HasPrefix(parts[1], "@") {
			return text, ""
		}
	}
	scan := text
	if command == "/console" && len(parts) > 1 {
		scan = parts[1]
	}
	tokens := mentionPattern.FindAllString(scan, 21)
	if len(tokens) == 0 {
		return text, ""
	}
	if len(tokens) > 20 {
		return "", "Usa al massimo 20 menzioni nello stesso messaggio."
	}
	if !canMention(*p) {
		return "", "Catalogo non disponibile."
	}
	filter, _ := json.Marshal(tokens)
	var raw []byte
	if o.db.QueryRowContext(ctx, mentionCatalog+`SELECT coalesce(json_agg(c),'[]') FROM catalog c WHERE $1::jsonb ? token`, filter).Scan(&raw) != nil {
		return "", "Catalogo non disponibile."
	}
	var matches []chatMention
	if json.Unmarshal(raw, &matches) != nil {
		return "", "Catalogo non disponibile."
	}
	byToken := map[string]chatMention{}
	for _, m := range matches {
		if _, ok := byToken[m.Token]; ok {
			return "", "Menzione ambigua. Seleziona nuovamente la risorsa."
		}
		byToken[m.Token] = m
	}
	for _, token := range tokens {
		m, ok := byToken[token]
		if !ok {
			return "", "Risorsa non più disponibile. Selezionala nuovamente con @."
		}
		p.mentions = append(p.mentions, m)
	}
	expected := map[string]string{"/diagnose": "service", "/diagnosi": "service", "/recover": "service", "/ripristina": "service", "/stack": "host", "/console": "host"}[command]
	if expected != "" && len(parts) > 1 {
		m, ok := byToken[parts[1]]
		if !ok || m.Kind != expected {
			return "", "Tipo di risorsa non valido per questo comando."
		}
		return strings.Replace(text, parts[1], m.Resource, 1), ""
	}
	return text, ""
}
