package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"

	"pilot/internal/catalog"
	"pilot/internal/secrets"
)

// The caller holds the service row lock. Only an existing route binding
// authorizes an update. A catalog entry alone never grants provider access.
func syncServiceProxy(ctx context.Context, db *sql.DB, tx *sql.Tx, v *secrets.Vault, user, id int64) (bool, error) {
	var rule catalog.Binding
	rule.Kind = "routes"
	var raw []byte
	var key, domain string
	err := tx.QueryRowContext(ctx, `SELECT b.resource,b.desired,s.name,s.domain,s.upstream,s.tls,s.websocket
        FROM services s JOIN resource_bindings b ON b.service_id=s.id
        WHERE s.id=$1 AND b.provider='npm' AND b.kind='routes' AND b.desired->>'domain'=s.domain`, id).
		Scan(&key, &raw, &rule.Service, &domain, &rule.Upstream, &rule.TLS, &rule.Websocket)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil || json.Unmarshal(raw, &rule.Desired) != nil || rule.Desired.Key != key || rule.Desired.Domain != domain {
		return false, errors.New("Associazione del proxy non valida.")
	}
	endpoint := providerURL("npm")
	var rev string
	if !catalog.PublicationEnabled(endpoint) || tx.QueryRowContext(ctx, `SELECT revision FROM providers WHERE kind='npm' AND endpoint=$1 FOR UPDATE`, endpoint).Scan(&rev) != nil {
		return false, errors.New("Controlla il pannello NPM autorizzato per la pubblicazione.")
	}
	token, err := v.ProviderToken(ctx, user, "npm", endpoint, rev, tx)
	if err != nil {
		return false, errors.New("Credenziale NPM non disponibile.")
	}
	adapter := panelAdapter(ctx, tx, endpoint, string(token))
	clear(token)
	request, cancel := context.WithTimeout(ctx, certificateTimeout)
	defer cancel()
	snapshot, item, err := adapter.UpdateServiceRoute(request, rule)
	if errors.Is(err, catalog.ErrCertificateMissing) && rule.TLS && !catalog.Lab {
		if _, _, err = issueCertificate(request, db, tx, v, user, adapter, domain, 0); err != nil {
			return false, err
		}
		snapshot, item, err = adapter.UpdateServiceRoute(request, rule)
	}
	if err != nil {
		return false, err
	}
	data, _ := json.Marshal(snapshot)
	desired, _ := json.Marshal(item)
	if _, err = tx.ExecContext(ctx, `UPDATE providers SET healthy=true,checked_at=clock_timestamp(),
        revision=CASE WHEN healthy AND snapshot=$1::jsonb THEN revision ELSE $2 END,snapshot=$1 WHERE kind='npm'`, data, rand.Text()); err == nil {
		var res sql.Result
		res, err = tx.ExecContext(ctx, `UPDATE resource_bindings SET desired=$1 WHERE provider='npm' AND kind='routes' AND resource=$2 AND service_id=$3`, desired, key, id)
		if err == nil {
			if n, _ := res.RowsAffected(); n == 1 {
				return true, nil
			}
		}
	}
	return false, errors.New("Impossibile registrare l’esito. Verifica il proxy NPM.")
}

// SyncServiceProxy lets the local operator reapply a saved destination from
// before automatic updates were available, without changing the catalog entry.
func SyncServiceProxy(parent context.Context, db *sql.DB, v *secrets.Vault, user, id int64) error {
	ctx, cancel := context.WithTimeout(parent, certificateTimeout)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var domain string
	if tx.QueryRowContext(ctx, "SELECT domain FROM services WHERE id=$1 FOR UPDATE", id).Scan(&domain) != nil {
		return errors.New("servizio non disponibile")
	}
	matched, err := syncServiceProxy(ctx, db, tx, v, user, id)
	if err != nil {
		return err
	}
	if !matched {
		return errors.New("nessun proxy gestito per questo servizio")
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", user, "NPM proxy synced with service · "+domain); err != nil {
		return err
	}
	return tx.Commit()
}
