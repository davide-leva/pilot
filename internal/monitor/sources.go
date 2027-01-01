package monitor

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"pilot/internal/catalog"
	"pilot/internal/settings"
	"strings"
	"time"
)

// Filter at the database boundary. Never send inspections, secrets or
// advanced provider configuration to the evaluator.
const sourcesSQL = `WITH nodes AS (
 SELECT h.id,h.hostname,a.last_seen,s.collected_at,s.metrics,
 coalesce(a.last_seen>now()-interval '30 seconds',false) online,
 s.received_at>now()-interval '16 seconds' AND s.collected_at BETWEEN now()-interval '16 seconds' AND now()+interval '2 seconds' fresh
 FROM hosts h JOIN agents a ON a.host_id=h.id LEFT JOIN LATERAL
 (SELECT * FROM host_samples WHERE host_id=h.id ORDER BY collected_at DESC LIMIT 1)s ON true
)
SELECT json_build_object(
 'host',coalesce((SELECT json_agg(json_build_object(
 'id',id::text,'name',hostname,'online',CASE WHEN online THEN 'up' ELSE 'down' END,
 'offline',CASE WHEN online THEN 0 ELSE extract(epoch FROM now()-last_seen)/60 END,
 'sample',CASE WHEN online AND fresh THEN extract(epoch FROM collected_at)*1000 END,
 'cpu',CASE WHEN online AND fresh THEN metrics#>'{cpu,usage_percent}' END,
 'memory',CASE WHEN online AND fresh THEN metrics#>'{memory,used_percent}' END,
 'disk',CASE WHEN online AND fresh THEN metrics#>'{disk,filesystems,0,used_percent}' END
 ) ORDER BY id) FROM nodes),'[]'),
 'container',coalesce((SELECT json_agg(json_build_object(
 'id',d.id||'/'||(c->>'id'),'name',n.hostname||' / '||coalesce(ltrim(c#>>'{names,0}','/'),c->>'id'),
 'sample',extract(epoch FROM d.collected_at)*1000,'state',c->>'state',
 'cpu',c#>'{stats,cpu_usage}','ram',(c#>>'{stats,ram_usage}')::numeric/1048576,
 'image',CASE WHEN c#>>'{image_update,stale}'='false' AND (c#>>'{image_update,checked_at}')::timestamptz>now()-interval '15 minutes' THEN CASE WHEN c#>>'{image_update,available}'='true' THEN 'yes' ELSE 'no' END END
 ) ORDER BY d.id,c->>'id') FROM docker_environments d JOIN nodes n ON n.id=d.host_id CROSS JOIN jsonb_array_elements(d.containers)c
 WHERE d.available AND n.online AND n.fresh AND d.collected_at=n.collected_at),'[]'),
 'cert',coalesce((SELECT json_agg(json_build_object('id',c->>'key','name',c->>'domain','expires',c->>'expires_at')) FROM providers p CROSS JOIN jsonb_array_elements(p.snapshot->'certs')c
 WHERE kind='npm' AND healthy AND checked_at>now()-interval '15 minutes' AND endpoint=$1),'[]'))`

type Service struct {
	ID int64
	target
	Name                   string
	Maintenance, HTTPProbe bool
	OriginAllowed          bool
	Route                  Check
	Host, Container        Check
	Checks                 map[string]Check
	Status                 string
	Latency                *int64
	HTTPCode               *int
	Sample                 sql.NullTime
}

func collect(ctx context.Context, db *sql.DB, now time.Time) (Resources, []Service, error) {
	var raw []byte
	var result Resources
	if err := db.QueryRowContext(ctx, sourcesSQL, strings.TrimRight(settings.Get("PILOT_NPM_URL"), "/")).Scan(&raw); err != nil {
		return nil, nil, err
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, nil, err
	}
	for _, x := range result["cert"] {
		if exp, ok := x["expires"].(string); ok {
			if t, e := time.Parse(time.RFC3339, exp); e == nil {
				x["expiry"] = t.Sub(now).Hours() / 24
			}
		}
	}
	rows, e := db.QueryContext(ctx, `SELECT t.id,t.name,t.upstream,t.tls,s.active,
 CASE WHEN rc.service_id IS NOT NULL THEN CASE WHEN rc.checked_at<now()-interval '90 seconds' THEN 'unknown' WHEN rc.healthy THEN 'up' ELSE 'down' END WHEN d.collected_at IS NULL OR d.collected_at<now()-interval '16 seconds' THEN 'unknown' WHEN t.container_state='running' THEN 'up' WHEN t.container_state IS NOT NULL THEN 'down' ELSE 'unknown' END,coalesce(rc.checked_at,d.collected_at),
 t.domain,svc.websocket,svc.health_config,svc.health_revision::text,
 coalesce(dns.zone,''),coalesce(dns.endpoint,''),
 t.docker_env_id IS NOT NULL,coalesce(a.last_seen>now()-interval '30 seconds',false),
 coalesce(d.available AND d.collected_at>now()-interval '16 seconds',false),
 coalesce(t.container_state,''),coalesce((SELECT c#>>'{inspection,State,Health,Status}' FROM jsonb_array_elements(d.containers)c WHERE c->>'id'=t.resolved_id LIMIT 1),''),
 b.resource IS NOT NULL,coalesce(p.healthy AND p.checked_at>now()-interval '90 seconds',false),
 coalesce((SELECT item FROM jsonb_array_elements(p.snapshot->'routes') item WHERE item->>'key'=b.resource LIMIT 1),'{}'::jsonb)
 FROM service_targets t JOIN services svc USING(id) JOIN service_maintenance s USING(id)
 LEFT JOIN release_checks rc ON rc.service_id=t.id AND rc.domain=t.domain AND rc.upstream=t.upstream
 LEFT JOIN docker_environments d ON d.id=t.docker_env_id LEFT JOIN agents a ON a.host_id=d.host_id
 LEFT JOIN LATERAL (SELECT endpoint,zone FROM providers WHERE kind IN ('cloudflare','technitium') AND domain_scope
 ORDER BY (kind='technitium') DESC LIMIT 1) dns ON true
 LEFT JOIN providers p ON p.kind='npm' AND p.endpoint=$1
 LEFT JOIN LATERAL (SELECT resource FROM resource_bindings WHERE provider=p.kind AND kind='routes' AND service_id=t.id AND desired->>'domain'=t.domain LIMIT 1)b ON true
 ORDER BY t.id`, strings.TrimRight(settings.Get("PILOT_NPM_URL"), "/"))
	if e != nil {
		return nil, nil, e
	}
	defer rows.Close()
	var services []Service
	for rows.Next() {
		var s Service
		var config, route []byte
		var linked, online, fresh, bound, current bool
		var state, health string
		if e = rows.Scan(&s.ID, &s.Name, &s.Upstream, &s.TLS, &s.Maintenance, &s.Status, &s.Sample, &s.Domain, &s.Websocket, &config, &s.Revision, &s.dns.zone, &s.dns.endpoint, &linked, &online, &fresh, &state, &health, &bound, &current, &route); e != nil {
			return nil, nil, e
		}
		var r catalog.Resource
		if e = json.Unmarshal(config, &s.Config); e != nil {
			return nil, nil, e
		}
		if e = json.Unmarshal(route, &r); e != nil {
			return nil, nil, e
		}
		s.dns.server = strings.TrimSpace(settings.Get("PILOT_HEALTH_DNS_SERVER"))
		s.configure(settings.Get("PILOT_PROXY_IP"), bound, current, r)
		if linked {
			s.docker(online, fresh, state, health)
		}
		services = append(services, s)
	}
	if e = rows.Err(); e != nil {
		return nil, nil, e
	}
	return result, services, nil
}

// Only explicitly allowlisted HEAD checks can supply direct recovery evidence.
func probe(ctx context.Context, s *Service) {
	if s.Maintenance {
		s.Status = "maintenance"
		return
	}
	for _, url := range strings.Split(os.Getenv("PILOT_MONITOR_URLS"), ",") {
		if s.Upstream == "" || strings.TrimSpace(url) != s.Upstream {
			continue
		}
		req, e := http.NewRequestWithContext(ctx, "HEAD", s.Upstream, nil)
		if e != nil || req.URL.User != nil || req.URL.RawQuery != "" || req.URL.Fragment != "" {
			return
		}
		client := http.Client{Timeout: 2500 * time.Millisecond, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		s.HTTPProbe = true
		s.Sample = sql.NullTime{}
		start := time.Now()
		res, e := client.Do(req)
		if e != nil {
			s.Status = "down"
			return
		}
		res.Body.Close()
		ms := time.Since(start).Milliseconds()
		s.Latency = &ms
		s.HTTPCode = &res.StatusCode
		s.Status = "up"
		if res.StatusCode >= 400 {
			s.Status = "error"
		}
		return
	}
}
