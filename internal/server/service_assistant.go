package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// A scheduled probe may be copied into several five-second samples.
// Count it once by its start time, and never mix the domain and backend.
const serviceHistorySQL = `SELECT s.id::text resource,s.name,last_sample observed_at,
 coalesce(last_sample<now()-interval '30 seconds',true) stale,stats.*,
 (SELECT json_agg(ev) FROM (SELECT occurred_at,kind,severity,channel,delivery FROM monitor_events WHERE resource='service/'||s.id::text AND occurred_at>now()-interval '1 hour' ORDER BY occurred_at DESC LIMIT 5) ev) events
 FROM services s CROSS JOIN LATERAL (
 WITH recent AS (
 SELECT sampled_at,status,response_ms,http_target,health#>'{checks,public}' pub,health#>'{checks,origin}' backend
 FROM monitor_samples WHERE service_id=s.id AND sampled_at>now()-interval '1 hour'
 AND (health_revision=s.health_revision OR (health_revision IS NULL AND http_target=md5(s.upstream)))
 ), probes AS (
 SELECT DISTINCT ON (kind,measured) kind,measured,probe->>'code' code,(probe->>'ms')::bigint ms
 FROM recent CROSS JOIN LATERAL (VALUES ('public',pub),('origin',backend)) checks(kind,probe)
 CROSS JOIN LATERAL (SELECT (probe->>'at')::timestamptz measured) t
 WHERE measured>now()-interval '1 hour' AND probe->>'code' IN ('up','degraded','down','error')
 ORDER BY kind,measured,sampled_at
 ), direct AS (
 SELECT measured,code,ms FROM probes WHERE kind='public'
 UNION ALL SELECT sampled_at,status,response_ms FROM recent
 WHERE http_target=md5(s.upstream) AND NOT EXISTS(SELECT FROM recent WHERE pub IS NOT NULL)
 )
 SELECT (SELECT max(sampled_at) FROM recent) last_sample,(SELECT count(*) FROM recent) samples,
 CASE WHEN EXISTS(SELECT FROM recent WHERE pub IS NOT NULL) THEN 'public' ELSE 'upstream' END http_scope,
 count(*) http_samples,count(*) FILTER(WHERE code IN ('down','error')) failed_http,
 percentile_disc(0.95) WITHIN GROUP (ORDER BY ms) p95_ms,
 max(measured) FILTER(WHERE code IN ('down','error')) last_failed_http,
 (SELECT count(*) FROM probes WHERE kind='origin') origin_checks,
 (SELECT count(*) FROM probes WHERE kind='origin' AND code IN ('down','error')) origin_errors
 FROM direct) stats`

func (l chatLanguage) serviceSummary(item object) string {
	detail := l.stateLabel(item["status"])
	if reason, _ := item["reason"].(string); reason != "" {
		detail += " · " + l.diagnostic(reason)
	}
	checks, _ := item["checks"].(object)
	if public, ok := checks["public"].(object); ok {
		if result, _ := public["detail"].(string); result != "" {
			detail += l.text(". Public domain · ") + l.diagnostic(result)
			if public["ms"] != nil {
				detail += fmt.Sprintf(" in %v ms", public["ms"])
			}
		}
	}
	return detail
}

// Resolve only the catalog's exact local target. A model cannot supply an
// alternative host, image or stack. Operations rechecks the Docker baseline.
func (o observer) serviceTarget(ctx context.Context, p principal, key string) (string, string, string, bool) {
	if p.client != "chat" || !p.allow.permits("services:read", key) || key == "" {
		return "", "", "", false
	}
	var host, id, state string
	var maintenance bool
	err := o.db.QueryRowContext(ctx, `SELECT t.host_id::text,t.resolved_id,t.container_state,s.active
 FROM service_targets t JOIN service_maintenance s USING(id) JOIN docker_environments d ON d.id=t.docker_env_id
 WHERE t.id::text=$1 AND d.local_id='local'`, key).Scan(&host, &id, &state, &maintenance)
	if err != nil || !p.allow.permits("docker:read", host) {
		return "", "", "", false
	}
	return host, id, state, !maintenance && (state == "exited" || state == "created") && p.allow.permits("docker:plan", host)
}

func (o observer) servicePlan(ctx context.Context, p principal, key string, r observation) (observation, error) {
	host, id, _, ok := o.serviceTarget(ctx, p, key)
	if !ok {
		r.Items = []object{{"resource": key, "state": "blocked", "reason": p.lang.text("This requires an authorized, stopped local container with a recent inventory and no active maintenance.")}}
		return r, nil
	}
	return o.stackPlan(ctx, p, host, key, object{"resource": host, "action": "docker.start", "container": id, "stack": ""}, r)
}

func (o observer) serviceQuestion(ctx context.Context, p principal, parts []string) (chatReply, error) {
	r := chatReply{Model: "guided", Sources: []source{}}
	if len(parts) != 2 || p.client != "chat" {
		r.Answer = p.lang.text("Specify the service ID, for example `/diagnose 1`.")
		return r, nil
	}
	key := parts[1]
	n, e := strconv.ParseInt(key, 10, 64)
	if e != nil || n < 1 || strconv.FormatInt(n, 10) != key {
		r.Answer = p.lang.text("Use the numeric service ID.")
		return r, nil
	}
	args, _ := json.Marshal(object{"resource": key})
	if parts[0] == "/recover" {
		if !p.allow.permits("docker:plan", "") {
			r.Answer = p.lang.text("Switch to Copilot to prepare an operation.")
			return r, nil
		}
		obs, e := o.read(ctx, p, "service_recovery_plan", args)
		if e != nil {
			return r, e
		}
		if obs.Items[0]["state"] == "blocked" {
			r.Answer = fmt.Sprint(obs.Items[0]["reason"])
			return r, nil
		}
		r.cite(obs)
		r.Answer = p.lang.text("Review the target and confirm here in the chat.")
		o.finishProposal(ctx, p, &r)
		return r, nil
	}
	current, e := o.read(ctx, p, "service_diagnose", args)
	if e != nil {
		return r, e
	}
	r.cite(current)
	if len(current.Items) == 0 {
		r.Answer = p.lang.text("The service is unavailable.")
		return r, nil
	}
	data := current.Items[0]
	history, e := o.read(ctx, p, "service_history", args)
	if e != nil {
		return r, e
	}
	r.cite(history)
	lines := []string{p.lang.text("**Service #") + key + "**"}
	if data["checks"] != nil || data["reason"] != nil {
		lines = append(lines, p.lang.serviceSummary(data))
	} else if data["http_probe"] == true && data["stale"] == false {
		lines = append(lines, p.lang.text("Latest HTTP check · ")+p.lang.stateLabel(data["status"]))
	} else {
		lines = append(lines, p.lang.text("No recent HTTP measurements have been confirmed for this target."))
	}
	if len(history.Items) > 0 {
		h := history.Items[0]
		target := p.lang.text("direct target")
		if h["http_scope"] == "public" {
			target = p.lang.text("public domain")
		}
		line := fmt.Sprintf(p.lang.text("Last hour · %s · %v HTTP checks, %v errors"), target, h["http_samples"], h["failed_http"])
		if h["p95_ms"] != nil {
			line += fmt.Sprintf(p.lang.text(", p95 latency %v ms"), h["p95_ms"])
		}
		if n, _ := h["origin_checks"].(float64); n > 0 {
			line += fmt.Sprintf(p.lang.text(". Backend · %v checks, %v errors"), n, h["origin_errors"])
		}
		lines = append(lines, line+".")
	}
	for _, k := range []string{"dns_status", "proxy_status", "certificate_status"} {
		facts, _ := data[k].([]map[string]any)
		for _, f := range facts {
			if f["stale"] == true {
				continue
			}
			switch {
			case f["enabled"] == false:
				lines = append(lines, p.lang.text("The proxy rule is disabled. Check its configuration under Resources."))
			case f["aligned"] == false:
				label := "DNS"
				if k == "proxy_status" {
					label = "proxy"
				}
				lines = append(lines, p.lang.text("The configuration for ")+label+p.lang.text(" differs from the expected settings. Check Reconciliation."))
			case k == "certificate_status":
				expiry, e := time.Parse(time.RFC3339, fmt.Sprint(f["expires_at"]))
				if e == nil && time.Until(expiry) < 7*24*time.Hour {
					lines = append(lines, p.lang.text("Check renewal of the certificate expiring on ")+expiry.Format("02/01/2006")+".")
				}
			}
		}
	}
	host, _, state, canStart := o.serviceTarget(ctx, p, key)
	if state != "" {
		lines = append(lines, p.lang.text("Container on host #")+host+" · "+state+".")
	}
	if canStart {
		r.Sources[0].Recovery = key
		lines = append(lines, p.lang.text("The container is stopped. I can prepare a startup plan for this target."))
	}
	if state == "running" && (data["status"] == "down" || data["status"] == "error") {
		lines = append(lines, p.lang.text("The container is running. Check the application logs and exposed port before restarting it."))
	}
	r.Answer = strings.Join(lines, "\n\n")
	return r, nil
}
