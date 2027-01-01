package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"net/http"
	"time"

	"pilot/internal/catalog"
	"pilot/internal/secrets"
)

// A slow panel must not hold up the DNS refresh, or vice versa. Each
// provider has at most one background read in flight per server.
func RunProviderSync(ctx context.Context, db *sql.DB, v *secrets.Vault) {
	go pollRouter(ctx, db, v)
	go pollPVE(ctx, db, v)
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			renewDue(ctx, db, v)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	for _, kind := range []string{"cloudflare", "technitium", "npm"} {
		go func() {
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for {
				if kind == "npm" {
					renewNPMSession(ctx, db, v)
				}
				refreshProvider(ctx, db, v, kind)
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}
}

type inventoryRead struct {
	zone, zoneID, revision string
	checked                sql.NullTime
	data                   []byte
	healthy                bool
}

// Read outside a transaction. The caller must compare the revision before
// installing the result, including after a credential or endpoint change.
func readInventory(ctx context.Context, db *sql.DB, v *secrets.Vault, kind string, actor int64, automatic bool) (inventoryRead, error) {
	var state inventoryRead
	endpoint := providerURL(kind)
	err := db.QueryRowContext(ctx, `SELECT zone,zone_id,revision,checked_at FROM providers
        WHERE kind=$1 AND endpoint=$2 AND (NOT $3 OR NOT healthy OR checked_at IS NULL
        OR checked_at <= now()-interval '3 minutes'
        OR (kind='npm' AND checked_at <= now()-interval '25 seconds' AND EXISTS (SELECT 1 FROM resource_bindings WHERE provider='npm' AND kind='routes' AND service_id IS NOT NULL)))`, kind, endpoint, automatic).Scan(&state.zone, &state.zoneID, &state.revision, &state.checked)
	if err != nil {
		return state, err
	}
	if automatic {
		if err = db.QueryRowContext(ctx, "SELECT id FROM users WHERE username='admin'").Scan(&actor); err != nil {
			return state, err
		}
	}
	started := time.Now()
	token, err := v.ProviderToken(ctx, actor, kind, endpoint, state.revision, nil)
	if err != nil {
		return state, nil
	}
	adapter := catalog.Adapter{Endpoint: endpoint, Token: string(token)}
	clear(token)
	var snapshot catalog.Snapshot
	if kind == "technitium" {
		snapshot, err = adapter.Technitium(ctx, state.zoneID)
	} else if kind == "cloudflare" {
		snapshot, err = adapter.Cloudflare(ctx, state.zoneID)
		if err == nil && state.zone == "" {
			state.zone = zoneName(adapter.ZoneName(ctx, state.zoneID))
		}
	} else {
		probe := &providerProbe{}
		adapter.Client = &http.Client{Transport: probe, Timeout: 10 * time.Second}
		snapshot, err = adapter.NPM(ctx)
		// An early rejection (e.g. after NPM restarts) should wake the next
		// background tick without bypassing a failed renewal's retry window.
		if err != nil && (probe.status == http.StatusUnauthorized || probe.status == http.StatusForbidden || (probe.status == http.StatusBadRequest && npmExpired(adapter.Token))) {
			_, _ = db.ExecContext(ctx, `UPDATE providers SET npm_renew_at=now() WHERE kind='npm'
 AND revision=$1 AND npm_renew_at>now()+interval '5 minutes'
 AND EXISTS(SELECT FROM secrets WHERE id=providers.secret_id AND updated_at<= $2)`, state.revision, started)
		}
	}
	if err == nil {
		state.data, err = json.Marshal(snapshot)
		state.healthy = err == nil
	}
	return state, nil
}

func refreshProvider(parent context.Context, db *sql.DB, v *secrets.Vault, kind string) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	state, err := readInventory(ctx, db, v, kind, 0, true)
	if err != nil || !state.healthy {
		// Keep the last successful timestamp. The freshness gate expires
		// normally if the outage lasts, and the next tick retries the read.
		return
	}
	// Do not invalidate an open confirmation when nothing has changed.
	_, _ = db.ExecContext(ctx, `UPDATE providers SET healthy=true,checked_at=clock_timestamp(),
        revision=CASE WHEN healthy AND snapshot=$1::jsonb AND zone=$2 THEN revision ELSE $3 END,
        snapshot=$1, zone=$2 WHERE kind=$4 AND revision=$5 AND checked_at IS NOT DISTINCT FROM $6`,
		state.data, state.zone, rand.Text(), kind, state.revision, state.checked)
}
