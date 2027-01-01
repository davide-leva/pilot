package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"pilot/internal/catalog"
	"pilot/internal/secrets"
)

// Reuse a verified upload after interruption. Never overwrite the original
// certificate or obtain another order just to retry a proxy update.
func (a api) migrateCertificate(ctx context.Context, tx *sql.Tx, v *secrets.Vault, user int64, npm catalog.Adapter, p catalog.Prepared) (catalog.Snapshot, catalog.Resource, error) {
	var item catalog.Resource
	var state catalog.Snapshot
	var fingerprint string
	var id int
	err := tx.QueryRowContext(ctx, "SELECT certificate_id,fingerprint FROM dns01_certificates WHERE endpoint=$1 AND domain=$2", npm.Endpoint, p.Item.Domain).Scan(&id, &fingerprint)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		state, item, err = issueCertificate(ctx, a.db, tx, v, user, npm, p.Item.Domain, 0)
		if err != nil {
			return nil, item, err
		}
		prefix, _, _ := strings.Cut(item.Key, "/")
		id, _ = strconv.Atoi(prefix)
	case err != nil || !npm.MatchesLeaf(ctx, id, p.Item.Domain, fingerprint):
		return nil, item, errCertificate
	default:
		state, err = npm.NPM(ctx)
		if err != nil {
			return nil, item, errCertificate
		}
		for _, c := range state["certs"] {
			if c.Key == strconv.Itoa(id)+"/"+p.Item.Domain {
				item = c
			}
		}
	}
	expiry, e := time.Parse(time.RFC3339, item.Expires)
	if e != nil || !expiry.After(time.Now()) || item.Key == p.Item.Key || id < 1 {
		return nil, item, errCertificate
	}
	routes, _ := json.Marshal(p.Migration.Routes)
	// Store the explicit reload scope before the first PUT. A retry can only
	// add hosts reviewed in that subsequent confirmation.
	_, err = tx.ExecContext(ctx, `INSERT INTO certificate_migrations(endpoint,certificate_id,source_key,routes) VALUES($1,$2,$3,$4)
 ON CONFLICT(endpoint,certificate_id,source_key) DO UPDATE SET routes=coalesce((SELECT jsonb_agg(DISTINCT value) FROM jsonb_array_elements(certificate_migrations.routes || excluded.routes)),'[]'::jsonb)`, npm.Endpoint, id, p.Item.Key, routes)
	if err != nil {
		return nil, item, errCertificate
	}
	changeErr := npm.MigrateCertificate(ctx, p, state, id)
	fresh, err := npm.NPM(ctx)
	if err != nil {
		return nil, item, errCertificate
	}
	for _, key := range p.Migration.Routes {
		verified := false
		for _, route := range fresh["routes"] {
			if route.Key == key && route.CertificateID == id {
				verified = true
				_, err = tx.ExecContext(ctx, `UPDATE resource_bindings SET desired=jsonb_set(desired,'{certificate_id}',to_jsonb($1::int)) WHERE provider='npm' AND kind='routes' AND resource=$2 AND desired->>'certificate_id'=$3`, id, key, strings.SplitN(p.Item.Key, "/", 2)[0])
				if err != nil {
					return nil, item, errCertificate
				}
			}
		}
		if !verified && changeErr == nil {
			changeErr = errors.New("Rilettura dei proxy non confermata. Verifica NPM e riprendi la migrazione.")
		}
	}
	return fresh, item, changeErr
}

// Keep the old PEM available for rollback and excluded hosts. Only prefer the
// verified replacement when selecting a certificate for a new TLS assignment.
func panelAdapter(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, endpoint, token string) catalog.Adapter {
	a := catalog.Adapter{Endpoint: endpoint, Token: token}
	if endpoint == catalog.Cloudflare || endpoint == catalog.TechnitiumURL() {
		return a
	}
	rows, err := q.QueryContext(ctx, `SELECT m.source_key,d.domain,d.certificate_id,d.fingerprint
 FROM certificate_migrations m JOIN dns01_certificates d USING(endpoint,certificate_id)
 WHERE m.endpoint=$1 AND d.expires_at>now()`, endpoint)
	if err != nil {
		return a
	}
	defer rows.Close()
	a.Replacements = map[string]catalog.Replacement{}
	for rows.Next() {
		var key string
		var dst catalog.Replacement
		if rows.Scan(&key, &dst.Domain, &dst.ID, &dst.Fingerprint) != nil {
			a.Replacements = nil
			return a
		}
		a.Replacements[key] = dst
	}
	if rows.Err() != nil {
		a.Replacements = nil
	}
	return a
}
