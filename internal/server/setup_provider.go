package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"pilot/internal/catalog"
	"pilot/internal/secrets"
	instance "pilot/internal/settings"
)

type dnsScopes struct {
	Domain bool
	ACME   bool
}
type providerInput struct {
	Scopes                                                             *dnsScopes
	ScopesOnly                                                         bool
	Kind, URL, Email, Password, Token, Zone, ProviderRevision, ProxyIP string
	Revision                                                           int64
}

// Verify before committing. A failed login, an ambiguous zone or an incomplete
// inventory must leave the previous credentials and snapshot untouched.
func (a api) connectProvider(v *secrets.Vault) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in providerInput
		if !bodyJSON(w, r, &in) {
			fail(w, 400, "Controlla i dati del provider")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		probe := &providerProbe{}
		adapter := catalog.Adapter{Client: &http.Client{Transport: probe, Timeout: 10 * time.Second}}
		var zoneNameInput, zoneID string
		var snapshot catalog.Snapshot
		var err error
		if in.ScopesOnly || in.Scopes != nil {
			if in.Kind != "technitium" && in.Kind != "cloudflare" || in.Scopes == nil {
				fail(w, 400, "Scope DNS non valido")
				return
			}
			if in.ScopesOnly {
				a.updateDNSScopes(w, r, in)
				return
			}
		}
		switch in.Kind {
		case "technitium":
			adapter.Endpoint = strings.TrimRight(strings.TrimSpace(in.URL), "/")
			adapter.Token = strings.TrimSpace(in.Token)
			if strings.HasPrefix(strings.ToLower(adapter.Token), "bearer ") {
				adapter.Token = strings.TrimSpace(adapter.Token[7:])
			}
			zoneNameInput = zoneName(in.Zone)
			zoneID = zoneNameInput
			if !catalog.ValidEndpoint(adapter.Endpoint) || adapter.Endpoint == catalog.Cloudflare || adapter.Endpoint == providerURL("npm") || strings.HasSuffix(adapter.Endpoint, "/api") || zoneID == "" || adapter.Token == "" {
				fail(w, 400, "Controlla URL del pannello Technitium (senza /api), zona e token API.")
				return
			}
			snapshot, err = adapter.Technitium(ctx, zoneID)
		case "cloudflare":
			adapter.Token = strings.TrimSpace(in.Token)
			if adapter.Token == "" {
				fail(w, 400, "Inserisci il token Cloudflare")
				return
			}
			adapter.Endpoint = catalog.Cloudflare
			zoneNameInput = zoneName(in.Zone)
			if zoneNameInput == "" {
				fail(w, 400, "Inserisci il nome della zona Cloudflare, per esempio example.com.")
				return
			}
			if strings.HasPrefix(strings.ToLower(adapter.Token), "bearer ") {
				adapter.Token = strings.TrimSpace(adapter.Token[7:])
			}
			zoneID, err = adapter.ResolveZone(ctx, zoneNameInput)
			if err == nil {
				snapshot, err = adapter.Cloudflare(ctx, zoneID)
			}
		case "npm":
			if in.ProxyIP != "" {
				in.ProxyIP, err = catalog.ProxyIP(in.ProxyIP)
				if err != nil {
					fail(w, 400, err.Error())
					return
				}
			}
			adapter.Endpoint = strings.TrimRight(strings.TrimSpace(in.URL), "/")
			if !catalog.ValidEndpoint(adapter.Endpoint) || adapter.Endpoint == catalog.TechnitiumURL() {
				fail(w, 400, "Inserisci l’URL HTTP o HTTPS del pannello Nginx Proxy Manager, senza /api.")
				return
			}
			if !strings.Contains(in.Email, "@") || in.Password == "" {
				fail(w, 400, "Inserisci email e password")
				return
			}
			adapter.Token, err = catalog.NPMLogin(ctx, adapter.Client, adapter.Endpoint, strings.TrimSpace(in.Email), in.Password)
			if err == nil {
				snapshot, err = adapter.NPM(ctx)
			}
		default:
			fail(w, 400, "Provider non valido")
			return
		}
		if err != nil {
			message := err.Error()
			switch probe.status {
			case 0:
				message = "Destinazione irraggiungibile"
			case 401:
				message = "Credenziali respinte"
			case 403:
				message = "Permessi insufficienti"
			}
			if in.Kind == "technitium" && probe.status == 200 {
				switch err {
				case catalog.ErrProviderDenied:
					message = "Technitium ha rifiutato il token. Verifica che sia valido e non scaduto."
				case catalog.ErrProvider:
					message = "Risposta API Technitium non valida. Verifica l’URL del pannello e il reverse proxy."
				}
			}
			if in.Kind == "cloudflare" {
				switch {
				case probe.status == 429:
					message = "Cloudflare ha limitato le richieste. Riprova tra poco."
				case zoneID != "" && (probe.status == 401 || probe.status == 403):
					message = "Zona trovata. Il token deve poter leggere i record DNS della zona (DNS Read)."
				case zoneID != "" && probe.status == 200:
					message = "Zona trovata. Cloudflare ha restituito un inventario DNS incompleto."
				case probe.status == 401 || probe.status == 403:
					message = "Cloudflare ha rifiutato la ricerca della zona. Controlla il token API, il permesso Zone Read e l’accesso alla zona indicata."
				}
			}
			fail(w, 422, message)
			return
		}
		settingLock.Lock()
		defer settingLock.Unlock()
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			unavailable(w)
			return
		}
		defer tx.Rollback()
		var raw []byte
		if tx.QueryRowContext(ctx, "SELECT settings FROM pilot_setup WHERE revision=$1 FOR UPDATE", in.Revision).Scan(&raw) != nil {
			fail(w, 409, "Impostazioni cambiate. Ricarica la pagina.")
			return
		}
		var values map[string]string
		if json.Unmarshal(raw, &values) != nil {
			unavailable(w)
			return
		}
		if in.Kind == "npm" {
			values["PILOT_NPM_URL"] = adapter.Endpoint
			if in.ProxyIP != "" {
				values["PILOT_PROXY_IP"] = in.ProxyIP
			}
		} else if in.Kind == "technitium" {
			values["PILOT_TECHNITIUM_URL"] = adapter.Endpoint
		}
		ref := "secret://pilot/" + in.Kind
		user := ctx.Value(userKey{}).(int64)
		if err = v.SaveIntegration(ctx, tx, user, ref, adapter.Token); err != nil {
			secretError(w, err)
			return
		}
		data, _ := json.Marshal(snapshot)
		res, err := tx.ExecContext(ctx, `INSERT INTO providers(kind,endpoint,zone,zone_id,secret_id,revision,checked_at,healthy,snapshot)
 SELECT $1,$2,$3,$4,id,$5,now(),true,$6 FROM secrets WHERE ref=$7
 ON CONFLICT(kind) DO UPDATE SET secret_id=excluded.secret_id,revision=excluded.revision,checked_at=now(),healthy=true,snapshot=excluded.snapshot,zone=excluded.zone
 WHERE providers.revision=$8 AND providers.endpoint=excluded.endpoint AND providers.zone_id=excluded.zone_id`, in.Kind, adapter.Endpoint, zoneNameInput, zoneID, rand.Text(), data, ref, in.ProviderRevision)
		if err != nil {
			unavailable(w)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			fail(w, 409, "Provider cambiato. Per sostituire zona o indirizzo scollegalo prima da Impostazioni → Provider.")
			return
		}
		if in.Scopes != nil {
			if _, err = tx.ExecContext(ctx, "UPDATE providers SET domain_scope=$2,acme_scope=$3 WHERE kind=$1", in.Kind, in.Scopes.Domain, in.Scopes.ACME); err != nil {
				unavailable(w)
				return
			}
		}
		if in.Kind == "npm" {
			login, _ := json.Marshal(npmLogin{strings.TrimSpace(in.Email), in.Password})
			sealed := v.SealNPMLogin(adapter.Endpoint, login)
			clear(login)
			if _, err = tx.ExecContext(ctx, "UPDATE providers SET npm_login=$1,npm_renew_at=now()+interval '6 hours' WHERE kind='npm'", sealed); err != nil {
				unavailable(w)
				return
			}
		}
		raw, _ = json.Marshal(values)
		if _, err = tx.ExecContext(ctx, "UPDATE pilot_setup SET revision=revision+1,settings=$1", raw); err != nil {
			unavailable(w)
			return
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", user, "Provider verified · "+in.Kind); err != nil || tx.Commit() != nil {
			unavailable(w)
			return
		}
		instance.Publish(values)
		a.setupState(w, r)
	}
}

// Scope changes preserve credentials and invalidate pending provider plans.
func (a api) updateDNSScopes(w http.ResponseWriter, r *http.Request, in providerInput) {
	settingLock.Lock()
	defer settingLock.Unlock()
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	var revision int64
	if tx.QueryRowContext(ctx, "UPDATE pilot_setup SET revision=revision+1 WHERE revision=$1 RETURNING revision", in.Revision).Scan(&revision) != nil ||
		tx.QueryRowContext(ctx, "UPDATE providers SET domain_scope=$1,acme_scope=$2,revision=$3 WHERE kind=$4 AND revision=$5 RETURNING revision", in.Scopes.Domain, in.Scopes.ACME, rand.Text(), in.Kind, in.ProviderRevision).Scan(&in.ProviderRevision) != nil {
		fail(w, 409, "Configurazione cambiata. Ricarica la pagina.")
		return
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", ctx.Value(userKey{}), "DNS scopes updated · "+in.Kind); err != nil || tx.Commit() != nil {
		unavailable(w)
		return
	}
	a.setupState(w, r)
}
