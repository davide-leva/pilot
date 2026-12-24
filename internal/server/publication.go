package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"pilot/internal/catalog"
	"pilot/internal/secrets"
)

type publicationPreview struct {
	catalog.Publication
	DNSRevision   string `json:"dns_revision"`
	ProxyRevision string `json:"proxy_revision"`
}
type PublicationResult struct {
	Plan      string             `json:"plan,omitempty"`
	Preview   publicationPreview `json:"preview"`
	Published bool               `json:"published"`
}

func (a api) publishService(v *secrets.Vault) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Plan string }
		id, e := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if e != nil || id <= 0 || !bodyJSON(w, r, &in) {
			fail(w, 400, "Servizio non valido")
			return
		}
		result, e := PublishService(r.Context(), a.db, v, r.Context().Value(userKey{}).(int64), id, in.Plan)
		if e != nil {
			fail(w, 409, e.Error())
			return
		}
		json.NewEncoder(w).Encode(result)
	}
}

// PublishService is shared by the admin UI and local operator command.
// Rebuild the preview under locks before accepting a single-use confirmation.
func PublishService(parent context.Context, db *sql.DB, v *secrets.Vault, user, id int64, plan string) (PublicationResult, error) {
	var result PublicationResult
	p := &result.Preview
	p.Endpoint = providerURL("npm")
	ctx, cancel := context.WithTimeout(parent, 55*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	database := errors.New("Database non disponibile. Rileggi le risorse prima di riprovare.")
	if err != nil {
		return result, database
	}
	defer tx.Rollback()
	if tx.QueryRowContext(ctx, "SELECT domain,upstream,tls,websocket FROM services WHERE id=$1 AND docker_env_id IS NULL FOR UPDATE", id).Scan(&p.Domain, &p.Upstream, &p.TLS, &p.Websocket) != nil {
		return result, errors.New("Seleziona un servizio esterno salvato.")
	}
	var expected publicationPreview
	if plan != "" {
		var raw []byte
		if tx.QueryRowContext(ctx, `SELECT preview FROM service_publications WHERE id=$1 AND service_id=$2 AND actor_id=$3 AND status='pending' AND expires_at>now() FOR UPDATE`, plan, id, user).Scan(&raw) != nil || json.Unmarshal(raw, &expected) != nil {
			return result, errors.New("Anteprima scaduta o già usata. Ricalcola il piano.")
		}
	}
	if !catalog.PublicationEnabled(p.Endpoint) {
		return result, errors.New("Pubblicazione disattivata. Collega NPM e configura PILOT_SERVICE_PUBLISH_ORIGIN con l’URL del pannello autorizzato.")
	}
	var zone, domain string
	type source struct {
		provider, kind string
		revision       *string
		adapter        catalog.Adapter
		snapshot       catalog.Snapshot
	}
	sources := []source{{provider: "npm", kind: "routes", revision: &p.ProxyRevision}, {provider: "cloudflare", kind: "records", revision: &p.DNSRevision}}
	for i := range sources {
		s := &sources[i]
		endpoint := providerURL(s.provider)
		var zoneID, zoneName string
		if tx.QueryRowContext(ctx, "SELECT zone_id,zone,revision FROM providers WHERE kind=$1 AND endpoint=$2 FOR UPDATE", s.provider, endpoint).Scan(&zoneID, &zoneName, s.revision) != nil {
			return result, errors.New("Collega il provider " + s.provider + " da Impostazioni.")
		}
		if s.provider == "cloudflare" {
			zone, domain = zoneID, zoneName
			if domain == "" || p.Domain != domain && !strings.HasSuffix(p.Domain, "."+domain) {
				return result, errors.New("Il dominio non appartiene alla zona Cloudflare configurata.")
			}
		}
		token, e := v.ProviderToken(ctx, user, s.provider, endpoint, *s.revision, tx)
		if e != nil {
			return result, errors.New("Credenziale non disponibile per " + s.provider)
		}
		s.adapter = catalog.Adapter{Endpoint: endpoint, Token: string(token)}
		clear(token)
		s.snapshot, e = s.adapter.Read(ctx, s.kind, zoneID)
		if e != nil {
			return result, errors.New("Inventario " + s.provider + " non leggibile. Verifica la connessione e le credenziali.")
		}
	}
	if err = p.Inspect(sources[1].snapshot, sources[0].snapshot); err != nil {
		return result, err
	}
	for _, s := range sources {
		key := p.RouteKey
		if s.kind == "records" {
			key = p.RecordKey
		}
		var conflict bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM resource_bindings WHERE provider=$1 AND kind=$2 AND
 ((resource=$3 AND service_id IS DISTINCT FROM $4) OR (service_id=$4 AND resource<>$3)))`, s.provider, s.kind, key, id).Scan(&conflict); err != nil {
			return result, database
		}
		if conflict {
			return result, errors.New("Una risorsa è già gestita o ha cambiato identità. Controlla le associazioni.")
		}
	}
	if plan == "" {
		result.Plan = rand.Text()
		raw, _ := json.Marshal(p)
		if _, err = tx.ExecContext(ctx, "INSERT INTO service_publications(id,actor_id,service_id,preview) VALUES($1,$2,$3,$4)", result.Plan, user, id, raw); err != nil || tx.Commit() != nil {
			return result, database
		}
		return result, nil
	}
	if expected != *p {
		return result, errors.New("Servizio o provider cambiato. Ricalcola l’anteprima.")
	}
	var valid bool
	if tx.QueryRowContext(ctx, "SELECT expires_at>clock_timestamp() FROM service_publications WHERE id=$1", plan).Scan(&valid) != nil || !valid {
		return result, errors.New("Piano scaduto.")
	}
	status := "verified"
	var failure error
	for _, s := range sources {
		snapshot, item, e := s.adapter.Ensure(ctx, p.Publication, zone, s.snapshot)
		if e != nil {
			status = "uncertain"
			failure = errors.New("Proxy non verificato. Controlla i permessi di NPM. DNS invariato.")
			if s.kind == "records" {
				failure = errors.New("Proxy verificato. DNS non verificato. Controlla DNS Edit su Cloudflare, poi riprova.")
			}
			if _, err = tx.ExecContext(ctx, "UPDATE providers SET healthy=false,checked_at=now(),revision=$1 WHERE kind=$2", rand.Text(), s.provider); err != nil {
				return result, database
			}
			break
		}
		data, _ := json.Marshal(snapshot)
		if _, err = tx.ExecContext(ctx, "UPDATE providers SET healthy=true,checked_at=now(),revision=$1,snapshot=$2 WHERE kind=$3", rand.Text(), data, s.provider); err != nil {
			return result, database
		}
		// A matching item already on the provider retains its original ownership.
		if s.kind == "records" && p.RecordKey != "" || s.kind == "routes" && p.RouteKey != "" {
			continue
		}
		desired, _ := json.Marshal(item)
		res, e := tx.ExecContext(ctx, `INSERT INTO resource_bindings(provider,kind,resource,service_id,desired) VALUES($1,$2,$3,$4,$5)
 ON CONFLICT(provider,kind,resource) DO UPDATE SET desired=excluded.desired WHERE resource_bindings.service_id=excluded.service_id`, s.provider, s.kind, item.Key, id, desired)
		if e != nil {
			return result, database
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return result, database
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE service_publications SET status=$1 WHERE id=$2", status, plan); err != nil {
		return result, database
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", user, "Pubblicazione DNS e proxy · "+p.Domain+" · "+status+" · "+plan); err != nil || tx.Commit() != nil {
		return result, database
	}
	result.Published = failure == nil
	return result, failure
}
