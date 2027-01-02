package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"pilot/internal/catalog"
	"pilot/internal/projects"
)

type resourceStep struct {
	Provider    string             `json:"provider"`
	Revision    string             `json:"revision"`
	Change      catalog.Comparison `json:"change"`
	Fingerprint string             `json:"fingerprint"`
}
type releaseResources struct {
	service  int64
	upstream string
	steps    []resourceStep
	adapters []catalog.Adapter
	changes  []catalog.Change
	applied  []int
}

var resourceConflict = errors.New("Verifica le associazioni gestite di DNS, certificato e proxy e la destinazione autorizzata.")

func (x executor) adapter(ctx context.Context, kind string) (catalog.Adapter, string, string, error) {
	var zone, revision string
	var user int64
	endpoint := providerURL(kind)
	err := x.db.QueryRowContext(ctx, `SELECT zone_id,revision,u.id FROM providers p JOIN users u ON u.username='admin' WHERE p.kind=$1 AND p.endpoint=$2`, kind, endpoint).Scan(&zone, &revision, &user)
	if err != nil {
		return catalog.Adapter{}, "", "", err
	}
	token, err := x.vault.ProviderToken(ctx, user, kind, endpoint, revision, nil)
	defer clear(token)
	return panelAdapter(ctx, x.db, endpoint, string(token)), zone, revision, err
}

// Only reconcile resources explicitly assigned to this service in the
// catalog. The manifest cannot supply a provider URL or an upstream address.
func (x executor) resources(ctx context.Context, c projects.Connector) (releaseResources, error) {
	var r releaseResources
	if c.Domain == "" {
		return r, nil
	}
	if !releaseProvidersWritable() {
		return r, resourceConflict
	}
	host := c.Host
	r.upstream = fmt.Sprintf("http://%s:%d", host, c.Publish)
	if c.Publish == 0 || x.db.QueryRowContext(ctx, "SELECT id FROM services WHERE domain=$1 AND upstream=$2 AND tls AND NOT websocket", c.Domain, r.upstream).Scan(&r.service) != nil {
		return r, resourceConflict
	}
	targets, err := dnsTargets(ctx, x.db, c.Domain, false)
	if err != nil {
		return r, resourceConflict
	}
	type step struct{ provider, kind string }
	var steps []step
	for _, t := range targets {
		steps = append(steps, step{t.Provider, "records"})
	}
	steps = append(steps, step{"npm", "certs"}, step{"npm", "routes"})
	for _, s := range steps {
		provider, kind := s.provider, s.kind
		a, zone, rev, err := x.adapter(ctx, provider)
		if err != nil || !catalog.Writable(a.Endpoint) {
			return r, resourceConflict
		}
		var raw []byte
		var rule catalog.Binding
		err = x.db.QueryRowContext(ctx, `SELECT jsonb_agg(desired) FROM resource_bindings WHERE provider=$1 AND kind=$2 AND service_id=$3`, provider, kind, r.service).Scan(&raw)
		var desired []catalog.Resource
		linked := kind == "certs" && err == nil && len(raw) == 0
		if linked {
			var route catalog.Resource
			if x.db.QueryRowContext(ctx, "SELECT desired FROM resource_bindings WHERE provider='npm' AND kind='routes' AND service_id=$1 AND desired->>'domain'=$2", r.service, c.Domain).Scan(&raw) != nil || json.Unmarshal(raw, &route) != nil {
				return r, resourceConflict
			}
			cert, e := a.AssignedCertificate(ctx, route)
			if e != nil {
				return r, resourceConflict
			}
			desired = []catalog.Resource{cert}
		} else if err != nil || json.Unmarshal(raw, &desired) != nil || len(desired) != 1 {
			return r, resourceConflict
		}
		rule = catalog.Binding{Kind: kind, Desired: desired[0], Service: c.Name, Upstream: r.upstream, TLS: true}
		if kind == "records" && rule.Desired.Name != c.Domain || !linked && kind != "records" && rule.Desired.Domain != c.Domain {
			return r, resourceConflict
		}
		change, err := a.Plan(ctx, zone, rule)
		if err != nil {
			return r, resourceConflict
		}
		if kind == "certs" && !a.ValidCertificate(ctx, c.Domain, rule.Desired.Key) {
			return r, resourceConflict
		}
		r.steps = append(r.steps, resourceStep{provider, rev, change.Comparison, fmt.Sprintf("%x", change.Fingerprint)})
		r.adapters = append(r.adapters, a)
		r.changes = append(r.changes, change)
	}
	return r, nil
}
func (x executor) reconcileRelease(ctx context.Context, c projects.Connector, p releasePlan) (releaseResources, bool) {
	c.Policy = c.WithPublishedPorts(p.PublishedPorts)
	r, err := x.resources(ctx, c)
	if err != nil || !reflect.DeepEqual(r.steps, p.Resources) {
		return r, false
	}
	for i, change := range r.changes {
		if change.Comparison.Status == "aligned" {
			continue
		}
		if r.adapters[i].Apply(ctx, change) != nil {
			return r, false
		}
		r.applied = append(r.applied, i)
	}
	if len(r.applied) > 0 {
		after, err := x.resources(ctx, c)
		if err != nil {
			return r, false
		}
		for _, step := range after.steps {
			if step.Change.Status != "aligned" {
				return r, false
			}
		}
	}
	if !c.Healthcheck && !c.Monitor {
		return r, true
	}
	if !r.healthy(ctx, c.Domain, c.ProbePath()) {
		return r, false
	}
	if c.Monitor {
		_, err = x.db.ExecContext(ctx, `INSERT INTO release_checks(service_id,domain,upstream,healthy,health_path) VALUES($1,$2,$3,true,$4) ON CONFLICT(service_id) DO UPDATE SET checked_at=now(),probed_at=NULL,healthy=true,domain=excluded.domain,upstream=excluded.upstream,health_path=excluded.health_path`, r.service, c.Domain, r.upstream, c.ProbePath())
	}
	return r, err == nil
}
func (r releaseResources) healthy(ctx context.Context, domain, path string) bool {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if len(r.adapters) == 0 {
		return false
	}
	for i := 0; i < 5; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(2 * time.Second):
			}
		}
		if r.adapters[len(r.adapters)-1].ReleaseHealth(ctx, domain, path) {
			return true
		}
	}
	return false
}
func (x executor) checkServices(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		var id int64
		var domain, path string
		var started time.Time
		err := x.db.QueryRowContext(ctx, `UPDATE release_checks SET checked_at=now() WHERE service_id=(SELECT s.id FROM release_checks r JOIN services s ON s.id=r.service_id AND s.domain=r.domain AND s.upstream=r.upstream WHERE checked_at<=now()-interval '60 seconds' AND NOT EXISTS (SELECT FROM service_maintenance sm WHERE sm.id=s.id AND sm.active) ORDER BY checked_at LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING service_id,domain,checked_at,health_path`).Scan(&id, &domain, &started, &path)
		if err != nil {
			continue
		}
		a, _, _, err := x.adapter(ctx, "npm")
		ok := err == nil && a.ReleaseHealth(ctx, domain, path)
		x.db.ExecContext(ctx, "UPDATE release_checks SET healthy=$1,probed_at=$4 WHERE service_id=$2 AND domain=$3 AND checked_at=$4", ok, id, domain, started)
	}
}

func releaseProvidersWritable() bool {
	return catalog.Writable(providerURL("npm"))
}
