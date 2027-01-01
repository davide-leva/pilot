package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"pilot/internal/catalog"
	"pilot/internal/secrets"
)

func reviewAllowed(ctx context.Context, tx *sql.Tx, id string) bool {
	var client, grant, scope, key string
	err := tx.QueryRowContext(ctx, "SELECT client,grant_id,scope,resource FROM assistant_reviews WHERE id=$1", id).Scan(&client, &grant, &scope, &key)
	return errors.Is(err, sql.ErrNoRows) || err == nil && proposalAllowed(client, grant, scope, key)
}

func (o observer) domainPlan(ctx context.Context, p principal, t readTool, key string, r observation) (observation, error) {
	if key == "" || o.engine == nil {
		return r, badRead
	}
	x := executor{api: o.api, vault: o.vault}
	var id string
	var expires time.Time
	var preview object
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		return r, missingRead
	}
	defer tx.Rollback()
	if t.name == "deploy_plan" {
		if !p.allow.permits("projects:read", key) {
			return r, deniedRead
		}
		c, err := o.project(ctx, key)
		if err != nil {
			return r, missingRead
		}
		if c.Domain != "" && (!p.allow.permits("dns:plan", c.Domain) || !p.allow.permits("proxy:plan", c.Domain) || !p.allow.permits("certs:read", c.Domain)) {
			return r, deniedRead
		}
		view, err := x.projectView(ctx, c)
		if err != nil {
			return r, missingRead
		}
		i := injectionPlan{Revision: view["settings"].(projectSettings).Revision, Pins: view["pins"].(map[string]secrets.Pin)}
		policy, _ := json.Marshal(c.Policy)
		err = o.db.QueryRowContext(ctx, `SELECT run_id,attempt,sha,digest FROM project_builds WHERE project=$1 AND origin=$2 AND repo_id=$3 AND policy=$4::jsonb AND status='verified' ORDER BY run_id DESC,attempt DESC LIMIT 1`, key, c.Origin, c.Repository.ID, policy).Scan(&i.Run, &i.Attempt, &i.SHA, &i.Digest)
		if err != nil {
			return r, stalePlan
		}
		plan, err := x.review(ctx, c, i)
		if err != nil {
			return r, stalePlan
		}
		data, _ := json.Marshal(plan)
		err = tx.QueryRowContext(ctx, `INSERT INTO deployments(id,project,scope,host_id,stack,owner_id,plan) VALUES(gen_random_uuid(),$1,$2,$3,$4,$5,$6) RETURNING id,created_at+interval '5 minutes'`, key, plan.Scope, plan.HostID, c.Stack, p.user, data).Scan(&id, &expires)
		if err != nil {
			return r, missingRead
		}
		preview = object{"run": i.Run, "attempt": i.Attempt, "sha": i.SHA, "before": plan.Before, "target": plan.Target, "host": c.Host, "stack": c.Stack, "irreversible": plan.Irreversible, "rollback": c.Rollback && !plan.Irreversible, "resources": plan.Resources}
	} else {
		provider, kind, field, scope := "npm", "routes", "domain", "proxy:read"
		if t.name == "dns_plan" {
			kind, field, scope = "records", "name", "dns:read"
			if tx.QueryRowContext(ctx, "SELECT kind FROM providers WHERE kind<>'npm' AND domain_scope AND (SELECT count(*) FROM providers WHERE kind<>'npm' AND domain_scope)=1").Scan(&provider) != nil {
				return r, resourceConflict
			}
		}
		if !p.allow.permits(scope, key) || o.vault == nil || !catalog.Writable(providerURL(provider)) {
			return r, deniedRead
		}
		var raw []byte
		err = tx.QueryRowContext(ctx, `SELECT json_agg(json_build_object('Desired',b.desired,'Service',s.name,'Upstream',s.upstream,'TLS',s.tls,'Websocket',s.websocket)) FROM resource_bindings b LEFT JOIN services s ON s.id=b.service_id JOIN providers p ON p.kind=b.provider WHERE b.service_id IS NULL AND b.provider=$1 AND b.kind=$2 AND b.desired->>($3::text)=$4 AND `+currentProvider, provider, kind, field, key).Scan(&raw)
		var rules []catalog.Binding
		if err != nil || json.Unmarshal(raw, &rules) != nil || len(rules) != 1 {
			return r, resourceConflict
		}
		rule := rules[0]
		rule.Kind = kind
		adapter, zone, rev, err := x.adapter(ctx, provider)
		if err != nil {
			return r, resourceConflict
		}
		change, err := adapter.Plan(ctx, zone, rule)
		if err != nil {
			return r, resourceConflict
		}
		if change.Comparison.Status == "aligned" {
			r.Items = []map[string]any{{"state": "aligned", "resource": key}}
			return r, nil
		}
		id = rand.Text()
		err = tx.QueryRowContext(ctx, `INSERT INTO provider_plans(id,actor_id,kind,resource,revision,fingerprint) VALUES($1,$2,$3,$4,$5,$6) RETURNING expires_at`, id, p.user, kind, rule.Desired.Key, rev, change.Fingerprint[:]).Scan(&expires)
		if err != nil {
			return r, missingRead
		}
		preview = object{"changes": change.Comparison.Changes, "certificate": change.Certificate}
	}
	data, _ := json.Marshal(preview)
	_, err = tx.ExecContext(ctx, `INSERT INTO assistant_reviews(id,owner_id,client,conversation_id,grant_id,scope,resource,preview) VALUES($1,$2,$3,nullif($4,'')::uuid,$5,$6,$7,$8)`, id, p.user, p.client, p.conversation, p.grant, t.scope, key, data)
	if err != nil || tx.Commit() != nil {
		return r, missingRead
	}
	r.Link += "/review/" + id
	r.Items = []map[string]any{{"resource": id, "state": "planned", "expires_at": expires, "preview": preview}}
	return r, nil
}

func (a api) reviewRoutes(r chi.Router) {
	r.Get("/operations/reviews", a.authorized(func(w http.ResponseWriter, r *http.Request) {
		var raw []byte
		if a.db.QueryRowContext(r.Context(), `SELECT coalesce(json_agg(t),'[]') FROM (SELECT * FROM assistant_review_status WHERE owner_id=$1 ORDER BY created_at DESC LIMIT 50)t`, r.Context().Value(userKey{})).Scan(&raw) != nil {
			unavailable(w)
			return
		}
		w.Write(raw)
	}))
	r.Post("/operations/reviews/{id}/cancel", a.authorized(func(w http.ResponseWriter, r *http.Request) {
		_, err := a.db.ExecContext(r.Context(), `WITH rejected AS (UPDATE deployments d SET state='cancelled' FROM assistant_reviews r WHERE r.id=$1 AND r.owner_id=$2 AND r.scope='deploy:plan' AND d.id::text=r.id AND d.state='planned' RETURNING d.id)
, cancelled_resource AS (UPDATE resource_plans p SET status='stale' FROM assistant_reviews r WHERE r.id=$1 AND r.owner_id=$2 AND p.id=r.id AND p.status='pending')
 UPDATE provider_plans p SET status='stale' FROM assistant_reviews r WHERE r.id=$1 AND r.owner_id=$2 AND r.scope!='deploy:plan' AND p.id=r.id AND p.status='pending'`, chi.URLParam(r, "id"), r.Context().Value(userKey{}))
		if err != nil {
			unavailable(w)
			return
		}
		json.NewEncoder(w).Encode(object{"ok": true})
	}))
}
