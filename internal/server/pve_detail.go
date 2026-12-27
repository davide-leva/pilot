package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"pilot/internal/monitor"
	"pilot/internal/pve"
	"pilot/internal/secrets"
)

type affectedService struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Domain  string `json:"domain"`
	Managed bool   `json:"managed"`
}
type impact struct {
	ID         int64             `json:"id"`
	Host       string            `json:"host"`
	Confirmed  bool              `json:"confirmed"`
	Online     bool              `json:"online"`
	Containers []string          `json:"containers"`
	Stacks     []string          `json:"stacks"`
	Services   []affectedService `json:"services"`
}

func (a api) guestImpact(ctx context.Context, id string, vm pve.Resource) (impact, error) {
	var out impact
	key := fmt.Sprintf("pve-%s-guest-%d", id, vm.VMID)
	// Never treat duplicate hostnames as evidence of ownership.
	var raw []byte
	err := a.db.QueryRowContext(ctx, `WITH candidates AS (
 SELECT h.id,h.hostname,coalesce(a.last_seen>now()-interval '30 seconds',false) AS online,
 coalesce(p.network_topology->'pve_bindings'->>h.id::text=$1,false) AS confirmed
 FROM hosts h JOIN agents a ON a.host_id=h.id CROSS JOIN pilot_setup p
 WHERE p.network_topology->'pve_bindings'->>h.id::text=$1 OR
 (p.network_topology->'pve_bindings'->>h.id::text IS NULL AND
 NOT EXISTS(SELECT FROM jsonb_each_text(coalesce(p.network_topology->'pve_bindings','{}')) b WHERE b.value=$1) AND
 lower(h.hostname)=lower($2) AND $2<>'' AND
 (SELECT count(*) FROM pve_sources, jsonb_array_elements(resources) r WHERE r->>'type' IN ('qemu','lxc') AND lower(r->>'name')=lower($2))=1)
 ), chosen AS (SELECT * FROM candidates WHERE confirmed OR (SELECT count(*) FROM candidates)=1 LIMIT 1),
 ctr AS (SELECT c FROM docker_environments d JOIN chosen h ON h.id=d.host_id CROSS JOIN jsonb_array_elements(d.containers) c)
 SELECT coalesce((SELECT json_build_object('id',h.id,'host',hostname,'online',online,'confirmed',confirmed,
 'containers',(SELECT json_agg(coalesce(c->'names'->>0,c->>'id') ORDER BY c->>'id') FROM ctr),
 'stacks',(SELECT json_agg(DISTINCT c->'labels'->>'com.docker.compose.project') FROM ctr WHERE c->'labels'->>'com.docker.compose.project'<>''),
 'services',(SELECT json_agg(json_build_object('id',t.id,'name',t.name,'domain',t.domain,'managed',m.managed) ORDER BY t.id)
 FROM service_targets t JOIN service_maintenance m USING(id) WHERE t.host_id=h.id)) FROM chosen h),'{}'::json)`, key, vm.Name).Scan(&raw)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(raw, &out)
	return out, err
}

func (a api) guestDetail(v *secrets.Vault) http.HandlerFunc {
	return a.admin(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 14*time.Second)
		defer cancel()
		id := chi.URLParam(r, "id")
		vmid, _ := strconv.Atoi(chi.URLParam(r, "vmid"))
		var raw, sealed []byte
		var c pve.Config
		if a.db.QueryRowContext(ctx, `SELECT p.endpoint,p.ca_pem,p.token_id,s.ciphertext,p.resources FROM pve_sources p JOIN secrets s ON s.id=p.secret_id WHERE p.id=$1 AND p.revision=$2`, id, r.Header.Get("If-Match")).Scan(&c.Endpoint, &c.CA, &c.TokenID, &sealed, &raw) != nil {
			fail(w, 409, "Aggiorna l’origine PVE")
			return
		}
		var rows []pve.Resource
		if json.Unmarshal(raw, &rows) != nil {
			unavailable(w)
			return
		}
		for _, vm := range rows {
			if vm.VMID != vmid || vmid <= 0 || vm.Template != 0 || (vm.Type != "lxc" && vm.Type != "qemu") {
				continue
			}
			token, err := v.OpenPVE(pveBinding(id, c), sealed)
			if err != nil {
				unavailable(w)
				return
			}
			c.Token = string(token)
			clear(token)
			affected, err := a.guestImpact(ctx, id, vm)
			if err != nil {
				unavailable(w)
				return
			}
			json.NewEncoder(w).Encode(struct {
				pve.Detail
				Impact impact `json:"impact"`
			}{pve.Describe(ctx, c, vm, r.URL.Query().Get("window")), affected})
			return
		}
		fail(w, 404, "Ospite non disponibile")
	})
}

func (a api) maintainGuest(ctx context.Context, v *secrets.Vault, c pve.Config, id, rev string, vm pve.Resource, event int64, in powerConfirmation) (string, string) {
	affected, err := a.guestImpact(ctx, id, vm)
	if err != nil || !affected.Confirmed || !affected.Online || affected.ID != in.HostID || len(affected.Services) != len(in.ServiceIDs) {
		return "blocked", "Confirm the agent is online and check services in the topology"
	}
	for i, s := range affected.Services {
		if in.ServiceIDs[i] != s.ID {
			return "blocked", "Services changed. Reopen details"
		}
	}
	job := fmt.Sprintf("pve-%d", event)
	x := executor{api: a, vault: v}
	result, err := a.db.ExecContext(ctx, `INSERT INTO maintenance_jobs(service_id,job,reason,deadline)
 SELECT t.id,$1,'Riavvio PVE',now()+interval '12 minutes' FROM service_targets t JOIN service_maintenance m USING(id)
 WHERE t.host_id=$2 AND t.id=ANY($3) AND NOT m.active`, job, affected.ID, in.ServiceIDs)
	if err != nil {
		return "blocked", "Could not start maintenance"
	}
	release := sync.OnceFunc(func() {
		clean, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		x.syncWindows(clean, "DELETE FROM maintenance_jobs WHERE job=$1 RETURNING service_id", job)
	})
	defer release()
	if n, _ := result.RowsAffected(); n != int64(len(affected.Services)) {
		return "blocked", "A service is already under maintenance or has changed"
	}
	x.startMaintenance(ctx, job)
	var ready bool
	if a.db.QueryRowContext(ctx, `SELECT NOT EXISTS(SELECT FROM maintenance_jobs j JOIN service_maintenance m ON m.id=j.service_id WHERE j.job=$1 AND (NOT active OR managed AND maintenance_page<>'on'))`, job).Scan(&ready) != nil || !ready {
		return "blocked", "Maintenance page unavailable. Restart cancelled"
	}
	snap := fmt.Sprintf("pilot-%d-%d", vm.VMID, event)
	state, msg := pve.Run(ctx, c, vm, "snapshot", pve.Options{SnapshotName: snap})
	if state != "completed" {
		return state, "Snapshot unconfirmed. No restart. " + msg
	}
	prefix := "Snapshot " + snap + " · "
	rows, err := pve.Read(ctx, c)
	_, ok := in.match(rows)
	if err != nil || !ok || a.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM pve_sources WHERE id=$1 AND revision=$2 AND power_enabled)", id, rev).Scan(&ready) != nil || !ready {
		return "blocked", prefix + "Configuration changed. Restart cancelled"
	}
	state, msg = pve.Run(ctx, c, vm, "reboot", pve.Options{})
	if state != "completed" {
		return state, prefix + msg
	}
	after := time.Now()
	for {
		select {
		case <-ctx.Done():
			return "manual", prefix + "Check the agent and services after restart"
		case <-time.After(3 * time.Second):
		}
		err = a.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM agents WHERE host_id=$1 AND last_seen>$2)
 AND NOT EXISTS(SELECT FROM service_targets t JOIN docker_environments d ON d.id=t.docker_env_id
 WHERE t.host_id=$1 AND (t.container_state IS DISTINCT FROM 'running' OR d.collected_at IS NULL OR d.collected_at<=$2))`, affected.ID, after).Scan(&ready)
		if err == nil && ready {
			break
		}
	}
	release()
	checked := 0
	for _, s := range affected.Services {
		if s.Managed && (a.db.QueryRowContext(ctx, "SELECT maintenance_page='off' FROM services WHERE id=$1", s.ID).Scan(&ready) != nil || !ready) {
			return "manual", prefix + "Check publication of " + s.Domain
		}
		check, e := monitor.CheckNow(ctx, a.db, s.ID, "public")
		if e != nil || check.Code != "up" {
			return "manual", prefix + "HTTP check failed for " + s.Domain
		}
		checked++
	}
	return "completed", prefix + fmt.Sprintf("Agent online · Docker services verified · HTTP verified for %d of %d services", checked, len(affected.Services))
}
