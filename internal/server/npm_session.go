package server

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"pilot/internal/catalog"
	"pilot/internal/secrets"
)

type npmLogin struct{ Email, Password string }

// Claim a retry window before network I/O, including across server restarts.
// Only rotate Pilot's dedicated credential, never a user-supplied shared secret.
func renewNPMSession(parent context.Context, db *sql.DB, v *secrets.Vault) {
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	endpoint := providerURL("npm")
	var revision string
	var actor, version int64
	var sealed []byte
	err := db.QueryRowContext(ctx, `UPDATE providers p SET npm_renew_at=now()+interval '5 minutes'
 FROM secrets s,users u WHERE p.kind='npm' AND p.endpoint=$1 AND s.id=p.secret_id
 AND s.ref='secret://pilot/npm' AND u.username='admin'
 AND (p.npm_renew_at IS NULL OR p.npm_renew_at<=now())
 RETURNING p.revision,p.npm_login,u.id,s.version`, endpoint).Scan(&revision, &sealed, &actor, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return
	}
	if err != nil {
		log.Print("NPM: impossibile pianificare il rinnovo")
		return
	}
	token, err := v.ProviderToken(ctx, actor, "npm", endpoint, revision, nil)
	if err != nil {
		return
	}
	probe := &providerProbe{}
	a := catalog.Adapter{Endpoint: endpoint, Token: string(token), Client: &http.Client{Transport: probe, Timeout: 10 * time.Second}}
	clear(token)
	fresh, expires, err := a.RenewNPM(ctx)
	delay := time.Until(expires) / 2
	expired := npmExpired(a.Token)
	if errors.Is(err, catalog.ErrProviderDenied) || (expired && probe.status == http.StatusBadRequest) {
		if len(sealed) == 0 {
			log.Printf("NPM: rinnovo HTTP %d, token scaduto=%t, accesso precedente senza credenziali di recupero", probe.status, expired)
			return
		}
		raw, e := v.OpenNPMLogin(endpoint, sealed)
		if e != nil {
			return
		}
		var login npmLogin
		e = json.Unmarshal(raw, &login)
		clear(raw)
		if e != nil {
			return
		}
		fresh, err = catalog.NPMLogin(ctx, &http.Client{Timeout: 10 * time.Second}, endpoint, login.Email, login.Password)
		delay = 6 * time.Hour
	}
	if err != nil {
		log.Printf("NPM: rinnovo non riuscito (HTTP %d), nuovo tentativo tra 5 minuti", probe.status)
		return
	}
	a.Token = fresh
	if _, err = a.NPM(ctx); err != nil {
		log.Print("NPM: impossibile verificare il nuovo token")
		return
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return
	}
	defer tx.Rollback()
	// Same lock order as setup. A concurrent reconfiguration wins.
	var id string
	if tx.QueryRowContext(ctx, "SELECT id FROM secrets WHERE ref='secret://pilot/npm' AND version=$1 FOR UPDATE", version).Scan(&id) != nil {
		return
	}
	result, err := tx.ExecContext(ctx, `UPDATE providers SET npm_renew_at=now()+$1*interval '1 second'
 WHERE kind='npm' AND endpoint=$2 AND revision=$3 AND secret_id=$4`, int64(delay.Seconds()), endpoint, revision, id)
	if err != nil {
		return
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return
	}
	if v.SaveIntegration(ctx, tx, actor, "secret://pilot/npm", fresh) != nil || tx.Commit() != nil {
		log.Print("NPM: salvataggio del rinnovo non riuscito")
		return
	}
	log.Print("NPM: sessione rinnovata")
}

// The expiry is only a scheduling hint. NPM authenticates every new session.
func npmExpired(token string) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	var claims struct{ Exp int64 }
	return json.Unmarshal(payload, &claims) == nil && claims.Exp > 0 && claims.Exp <= time.Now().Unix()
}
