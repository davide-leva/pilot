package server

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"pilot/internal/catalog"
)

type dnsTarget struct {
	Provider string `json:"provider"`
	Revision string `json:"revision"`
	Zone     string `json:"-"`
}

type dnsReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// Lock providers in a stable order. Never silently omit a selected zone.
func dnsTargets(ctx context.Context, db dnsReader, domain string, acme bool) ([]dnsTarget, error) {
	invalid := errors.New("Verifica lo scope Domain e la zona di tutti i provider DNS abilitati.")
	if acme {
		invalid = errZone
		if domain == "" || certificateDomain(domain) != domain {
			return nil, invalid
		}
		domain = strings.TrimPrefix(domain, "*.")
	}
	rows, err := db.QueryContext(ctx, `SELECT kind,endpoint,zone,zone_id,revision FROM providers WHERE kind IN ('cloudflare','technitium') AND CASE WHEN $1 THEN acme_scope ELSE domain_scope END ORDER BY kind FOR UPDATE`, acme)
	if err != nil {
		return nil, invalid
	}
	defer rows.Close()
	var targets []dnsTarget
	for rows.Next() {
		var t dnsTarget
		var endpoint, name string
		if rows.Scan(&t.Provider, &endpoint, &name, &t.Zone, &t.Revision) != nil || endpoint != providerURL(t.Provider) || !catalog.ValidDNSZone(endpoint, t.Zone) || t.Provider == "technitium" && t.Zone != name || name == "" || domain != name && !strings.HasSuffix(domain, "."+name) {
			return nil, invalid
		}
		targets = append(targets, t)
	}
	if rows.Err() != nil || len(targets) == 0 {
		return nil, invalid
	}
	return targets, nil
}

// Existing records belong to one inventory. A stale revision must never
// redirect an edit, adoption or deletion to another provider.
func recordProvider(ctx context.Context, db dnsReader, revision string) string {
	rows, err := db.QueryContext(ctx, "SELECT kind FROM providers WHERE kind<>'npm' AND domain_scope AND revision=$1", revision)
	if err != nil {
		return ""
	}
	defer rows.Close()
	var kind string
	if !rows.Next() || rows.Scan(&kind) != nil || rows.Next() || rows.Err() != nil {
		return ""
	}
	return kind
}
