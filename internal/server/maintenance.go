package server

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"pilot/internal/catalog"
	"pilot/internal/projects"
)

// Persist intent before contacting NPM. An interrupted PUT must be checked
// again, even if the maintenance window expired while Pilot was offline.
func (x executor) syncMaintenance(parent context.Context, id int64) {
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	var pending int64
	if x.vault == nil || x.db.QueryRowContext(ctx, `UPDATE services SET maintenance_page='pending'
 WHERE id=$1 AND EXISTS (SELECT FROM service_maintenance m WHERE m.id=$1 AND m.managed AND
 (m.maintenance_page IN ('pending','error') OR m.active<>(m.maintenance_page='on'))) RETURNING id`, id).Scan(&pending) != nil {
		return
	}
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	var user int64
	var active bool
	var seconds int
	var pathData []byte
	var paths []catalog.ServicePath
	var domain, key, endpoint, revision string
	err = tx.QueryRowContext(ctx, `SELECT u.id,m.active,s.maintenance_countdown,s.domain,s.proxy_paths,b.resource,p.endpoint,p.revision FROM services s
 JOIN service_maintenance m ON m.id=s.id JOIN resource_bindings b ON b.service_id=s.id AND b.kind='routes' AND b.created_by_service
 JOIN providers p ON p.kind=b.provider JOIN users u ON u.username='admin'
 WHERE s.id=$1 AND s.maintenance_page='pending' FOR UPDATE OF s,p`, id).Scan(&user, &active, &seconds, &domain, &pathData, &key, &endpoint, &revision)
	if err != nil {
		return
	}
	state := "error"
	if endpoint == providerURL("npm") && json.Unmarshal(pathData, &paths) == nil {
		token, e := x.vault.ProviderToken(ctx, user, "npm", endpoint, revision, tx)
		if e == nil {
			adapter := catalog.Adapter{Endpoint: endpoint, Token: string(token)}
			clear(token)
			if adapter.SetMaintenance(ctx, key, domain, active, seconds, paths...) == nil {
				state = "off"
				if active {
					state = "on"
				}
			}
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE services SET maintenance_page=$1 WHERE id=$2", state, id); err == nil {
		_ = tx.Commit()
	}
}

func (x executor) syncWindows(ctx context.Context, query string, args ...any) {
	rows, err := x.db.QueryContext(ctx, query, args...)
	if err != nil {
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		x.syncMaintenance(ctx, id)
	}
}

func (x executor) startMaintenance(parent context.Context, job string) {
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	x.syncWindows(ctx, "SELECT service_id FROM maintenance_jobs WHERE job=$1", job)
}

func (x executor) maintenanceWorker(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for tick := 0; ; tick++ {
		x.syncWindows(ctx, `SELECT id FROM service_maintenance WHERE managed AND
        (maintenance_page='pending' OR (maintenance_page='error' AND $1)
        OR (maintenance_page IN ('on','off') AND active<>(maintenance_page='on')))`, tick%10 == 0)
		_, _ = x.db.ExecContext(ctx, "DELETE FROM maintenance_jobs WHERE deadline<now()")
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Cover the Compose change itself, including a rollback. Restore the proxy
// before release probes so the maintenance response cannot fail the check.
func (x executor) deployMaintenance(ctx context.Context, id string, c projects.Connector, host int64) (func(), error) {
	job := strings.TrimSuffix(id, "-restore")
	reason := "deploy"
	if job != id {
		reason = "rollback"
	}
	services, _ := json.Marshal(c.Services)
	_, err := x.db.ExecContext(ctx, `INSERT INTO maintenance_jobs(service_id,job,reason,deadline)
 SELECT t.id,$1,$2,now()+interval '3 minutes' FROM service_targets t
 WHERE t.domain=$3 OR (t.host_id=$4 AND t.project=$5 AND (t.compose_service=$6 OR $7::jsonb ? t.compose_service) AND t.project<>'' AND t.compose_service<>'')
 ON CONFLICT(service_id,job) DO UPDATE SET deadline=excluded.deadline,reason=excluded.reason`, job, reason, c.Domain, host, c.Stack, c.Service, services)
	if err != nil {
		return nil, err
	}
	x.startMaintenance(ctx, job)
	return func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		x.syncWindows(cleanup, "DELETE FROM maintenance_jobs WHERE job=$1 RETURNING service_id", job)
	}, nil
}
