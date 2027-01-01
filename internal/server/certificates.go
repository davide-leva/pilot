package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"pilot/internal/catalog"
	"pilot/internal/secrets"
)

const certificateTimeout = 4 * time.Minute

var errZone = errors.New("For DNS-01, connect a DNS provider and choose a domain in its zone.")
var errCertificate = errors.New("DNS-01 certificate not verified. Check the NPM inventory before retrying.")

func certificateDomain(raw string) string {
	raw = strings.TrimSpace(raw)
	base := zoneName(strings.TrimPrefix(raw, "*."))
	if base == "" {
		return ""
	}
	if strings.HasPrefix(raw, "*.") {
		base = "*." + base
	}
	if len(base) > 64 {
		return ""
	}
	return base
}

func dnsSource(ctx context.Context, tx *sql.Tx, domain string) (zone, revision string, err error) {
	var name string
	base := strings.TrimPrefix(domain, "*.")
	provider := dnsProvider()
	endpoint := providerURL(provider)
	if domain == "" || certificateDomain(domain) != domain {
		return "", "", errZone
	}
	err = tx.QueryRowContext(ctx, "SELECT zone_id,zone,revision FROM providers WHERE kind=$1 AND endpoint=$2 FOR SHARE", provider, endpoint).Scan(&zone, &name, &revision)
	if err != nil || !catalog.ValidDNSZone(endpoint, zone) || provider == "technitium" && zone != name ||
		name == "" || base != name && !strings.HasSuffix(base, "."+name) {
		return "", "", errZone
	}
	return zone, revision, nil
}

// The caller holds the configured panel lock. Never enroll an existing NPM
// certificate for renewal without a matching Pilot issuance and leaf fingerprint.
func issueCertificate(ctx context.Context, db *sql.DB, tx *sql.Tx, v *secrets.Vault, user int64, npm catalog.Adapter, domain string, renewID int) (catalog.Snapshot, catalog.Resource, error) {
	var empty catalog.Resource
	zone, revision, err := dnsSource(ctx, tx, domain)
	if err != nil {
		return nil, empty, err
	}
	var old string
	var id int
	err = tx.QueryRowContext(ctx, "SELECT certificate_id,fingerprint FROM dns01_certificates WHERE endpoint=$1 AND domain=$2", npm.Endpoint, domain).Scan(&id, &old)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, empty, errCertificate
	}
	if renewID != 0 && id != renewID || id != 0 && !npm.MatchesLeaf(ctx, id, domain, old) {
		return nil, empty, errors.New("The NPM certificate does not match the one issued by Pilot. No replacement.")
	}
	provider := dnsProvider()
	endpoint := providerURL(provider)
	token, err := v.ProviderToken(ctx, user, provider, endpoint, revision, tx)
	if err != nil {
		return nil, empty, errZone
	}
	dns := catalog.Adapter{Endpoint: endpoint, Token: string(token)}
	clear(token)
	account, err := v.ACMEAccount(ctx)
	if err != nil {
		return nil, empty, errors.New("ACME account not available in the vault.")
	}
	bundle, err := dns.IssueDNS01(ctx, account, zone, domain)
	if err != nil {
		return nil, empty, err
	}
	defer clear(bundle.Key)
	cert, err := npm.InstallDNS01(ctx, domain, bundle, id, old)
	if err != nil {
		return nil, empty, err
	}
	// NPM has committed the upload. A later service rollback must never
	// discard the renewal identity. The caller serializes via the panel lock.
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	expiry := bundle.Leaf.NotAfter
	// Renew at two thirds of the lifetime, at most 30 days before expiry.
	next := expiry.Add(-min(30*24*time.Hour, time.Until(expiry)/3))
	_, err = db.ExecContext(save, `INSERT INTO dns01_certificates(endpoint,domain,certificate_id,fingerprint,expires_at,next_attempt)
    VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(endpoint,domain) DO UPDATE SET fingerprint=excluded.fingerprint,expires_at=excluded.expires_at,next_attempt=excluded.next_attempt`, npm.Endpoint, domain, cert, bundle.Fingerprint(), expiry, next)
	if err != nil {
		return nil, empty, errCertificate
	}
	fresh, err := npm.NPM(ctx)
	if err != nil {
		return nil, empty, errCertificate
	}
	key := strconv.Itoa(cert) + "/" + domain
	for _, item := range fresh["certs"] {
		if item.Key != key {
			continue
		}
		expiry, e := time.Parse(time.RFC3339, item.Expires)
		if e != nil || !expiry.Equal(bundle.Leaf.NotAfter) {
			return nil, empty, errCertificate
		}
		raw, _ := json.Marshal(item)
		_, e = tx.ExecContext(ctx, `INSERT INTO resource_bindings(provider,kind,resource,desired) VALUES('npm','certs',$1,$2)
   ON CONFLICT(provider,kind,resource) DO UPDATE SET desired=excluded.desired WHERE resource_bindings.service_id IS NULL`, key, raw)
		if e != nil {
			return nil, empty, errCertificate
		}
		msg := "DNS-01 certificate issued · " + domain
		if id != 0 {
			msg = "DNS-01 certificate renewed · " + domain
			for _, route := range fresh["routes"] {
				if route.CertificateID != id || route.Enabled == nil || !*route.Enabled {
					continue
				}
				var managed bool
				if tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM resource_bindings WHERE provider='npm' AND kind='routes' AND resource=$1) OR EXISTS(SELECT FROM certificate_migrations WHERE endpoint=$2 AND certificate_id=$3 AND routes ? $1)`, route.Key, npm.Endpoint, id).Scan(&managed) != nil || !managed {
					continue
				}
				if npm.ReloadCertificate(ctx, route.Key, cert) != nil {
					msg += " · Check Nginx reload"
				}
				break
			}
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", user, msg); e != nil {
			return nil, empty, errCertificate
		}
		return fresh, item, nil
	}
	return nil, empty, errCertificate
}

func renewDue(parent context.Context, db *sql.DB, v *secrets.Vault) {
	endpoint := providerURL("npm")
	if !catalog.PublicationEnabled(endpoint) && !catalog.StaticWritable(endpoint) {
		return
	}
	ctx, cancel := context.WithTimeout(parent, certificateTimeout)
	defer cancel()
	var domain string
	var id int
	// Reserve one due order and back off even on CA errors or a process restart.
	if db.QueryRowContext(ctx, `UPDATE dns01_certificates SET next_attempt=now()+interval '6 hours'
 WHERE endpoint=$1 AND domain=(SELECT domain FROM dns01_certificates WHERE endpoint=$1 AND next_attempt<=now() ORDER BY next_attempt LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING domain,certificate_id`, endpoint).Scan(&domain, &id) != nil {
		return
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	var user int64
	var revision string
	if tx.QueryRowContext(ctx, `SELECT u.id,p.revision FROM providers p JOIN users u ON u.username='admin' WHERE p.kind='npm' AND p.endpoint=$1 FOR UPDATE OF p`, endpoint).Scan(&user, &revision) != nil {
		return
	}
	token, err := v.ProviderToken(ctx, user, "npm", endpoint, revision, tx)
	if err != nil {
		return
	}
	npm := catalog.Adapter{Endpoint: endpoint, Token: string(token)}
	clear(token)
	snapshot, _, err := issueCertificate(ctx, db, tx, v, user, npm, domain, id)
	if err != nil {
		tx.Rollback()
		_, _ = db.ExecContext(parent, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", user, "DNS-01 renewal unconfirmed · "+domain+" · "+err.Error())
		return
	}
	raw, _ := json.Marshal(snapshot)
	if _, err = tx.ExecContext(ctx, "UPDATE providers SET snapshot=$1,healthy=true,checked_at=clock_timestamp(),revision=$2 WHERE kind='npm'", raw, rand.Text()); err == nil {
		_ = tx.Commit()
	}
}
