package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"pilot/internal/agents"
	"strconv"

	"github.com/go-chi/chi/v5"
)

const latest = ` FROM hosts h JOIN agents a ON a.host_id=h.id
 LEFT JOIN LATERAL (SELECT * FROM host_samples WHERE host_id=h.id ORDER BY collected_at DESC LIMIT 1) s ON true `
const online = `coalesce(a.last_seen>now()-interval '30 seconds',false)`
const fresh = `coalesce(s.received_at>now()-interval '30 seconds' AND s.collected_at>now()-interval '60 seconds',false)`
const sample = `SELECT h.id node_id, h.hostname,a.id agent_id,10 interval_seconds,s.collected_at,s.metrics `

func (a api) inventory(r chi.Router) {
	r.Get("/network/topology", a.authorized(a.topology))
	r.Put("/network/topology", a.admin(a.topology))
	list := func(path, query string) {
		r.Get(path, a.authorized(func(w http.ResponseWriter, r *http.Request) {
			var args []any
			if raw := chi.URLParam(r, "id"); raw != "" {
				id, err := strconv.ParseInt(raw, 10, 64)
				if err != nil || id < 1 {
					fail(w, 400, "ID non valido")
					return
				}
				args = append(args, id)
			}
			var data json.RawMessage
			err := a.db.QueryRowContext(r.Context(), "SELECT coalesce(json_agg(t),'[]') FROM ("+query+") t", args...).Scan(&data)
			if err != nil {
				unavailable(w)
				return
			}
			w.Write(data)
		}))
	}
	list("/network/nodes", `SELECT h.id,h.hostname AS name,'host' AS kind,a.id AS agent_id,a.version,a.capabilities,`+agents.UpdateFields+`,s.address,s.collected_at,`+online+` AS online,`+fresh+` AS fresh`+latest+` ORDER BY h.id`)
	list("/agents/metrics", sample+latest+` WHERE s.collected_at IS NOT NULL ORDER BY h.id`)
	list("/network/nodes/{id}/metrics/history", sample+`FROM hosts h JOIN agents a ON a.host_id=h.id JOIN host_samples s ON s.host_id=h.id
 WHERE h.id=$1 AND s.collected_at >= now()-interval '2 hours' ORDER BY s.collected_at`)
	list("/docker-envs", `SELECT d.id,h.id AS "hostNodeId",h.hostname AS name,s.address AS "ipAddr",d.collected_at,'docker.update.v1'=ANY(a.capabilities) AS can_scan,'docker.volumes.v1'=ANY(a.capabilities) AND d.local_id='local' AS can_volumes,
 (d.scan_requested>d.scan_completed AND d.scan_requested_at>now()-interval '2 minutes') IS TRUE AS scanning,`+online+` AS online,
 json_build_object('reachable',d.available AND `+online+` AND `+fresh+` AND d.collected_at>now()-interval '60 seconds',
 'num_containers',jsonb_array_length(d.containers),'cpu_usage',s.metrics#>'{cpu,usage_percent}',
 'ram_usage',s.metrics#>'{memory,used}','ram_total',s.metrics#>'{memory,total}',
 'disk_usage',s.metrics#>'{disk,filesystems,0,used}','disk_total',s.metrics#>'{disk,filesystems,0,total}') stats`+latest+` JOIN docker_environments d ON d.host_id=h.id ORDER BY d.id`)
	r.Post("/docker-envs/scan", a.authorized(func(w http.ResponseWriter, r *http.Request) {
		res, err := a.db.ExecContext(r.Context(), `UPDATE docker_environments d SET scan_requested=scan_requested+1,scan_requested_at=now()
  FROM agents a WHERE a.host_id=d.host_id AND d.local_id='local' AND d.available AND a.last_seen>now()-interval '30 seconds'
  AND 'docker.update.v1'=ANY(a.capabilities) AND (scan_requested=scan_completed OR scan_requested_at<now()-interval '2 minutes')
  AND EXISTS(SELECT 1 FROM users WHERE id=$1 AND username='admin')`, r.Context().Value(userKey{}))
		if err != nil {
			unavailable(w)
			return
		}
		n, _ := res.RowsAffected()
		json.NewEncoder(w).Encode(map[string]int64{"hosts": n})
	}))
	r.Get("/docker-envs/{id}/containers", a.authorized(a.containers))
	r.Get("/docker-envs/{id}/containers/{container}", a.authorized(a.containers))
}
func (a api) containers(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id < 1 {
		fail(w, 400, "ID non valido")
		return
	}
	var data json.RawMessage
	if container := chi.URLParam(r, "container"); container != "" {
		err = a.db.QueryRowContext(r.Context(), `SELECT c->'inspection' FROM docker_environments d,
 jsonb_array_elements(d.containers) c WHERE d.id=$1 AND c->>'id'=$2`, id, container).Scan(&data)
	} else {
		err = a.db.QueryRowContext(r.Context(), `SELECT (SELECT coalesce(jsonb_agg((c-'inspection') ||
 CASE WHEN c#>>'{image_update,latest_version}' IS NULL AND d.last_image_checks ? (c->>'id')
 THEN jsonb_build_object('last_image_update',d.last_image_checks->(c->>'id')) ELSE '{}'::jsonb END),'[]') FROM jsonb_array_elements(d.containers) c)
 FROM docker_environments d WHERE id=$1 AND containers IS NOT NULL`, id).Scan(&data)
	}
	if errors.Is(err, sql.ErrNoRows) || err == nil && len(data) == 0 {
		fail(w, 404, "Inventario o dettaglio non disponibile")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	w.Write(data)
}
