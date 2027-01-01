package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strconv"

	"time"

	"github.com/go-chi/chi/v5"
	"pilot/internal/catalog"
	"pilot/internal/secrets"
	instance "pilot/internal/settings"
)

type recordPreview struct {
	Provider string `json:"provider"`
	Revision string `json:"revision"`
	Key      string `json:"key"`
}
type publicationPreview struct {
	Records []recordPreview `json:"records"`
	ACME    []recordPreview `json:"acme,omitempty"`
	catalog.Publication
	IssueDNS01    bool   `json:"issue_dns01,omitempty"`
	DNSProvider   string `json:"dns_provider"`
	DNSRevision   string `json:"dns_revision"`
	ProxyRevision string `json:"proxy_revision"`
}
type PublicationResult struct {
	ID        int64              `json:"id"`
	Failure   string             `json:"publication_error,omitempty"`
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
	ctx, cancel := context.WithTimeout(parent, certificateTimeout)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return PublicationResult{}, errors.New("Database non disponibile.")
	}
	defer tx.Rollback()
	result, err := publishInTx(ctx, db, tx, v, user, id, plan, false)
	if err == nil && result.Failure != "" {
		err = errors.New(result.Failure)
	}
	return result, err
}

// New services already have an explicit create-and-publish action. Inspect
// both providers once under the same locks used for manual publication.
func publishInTx(ctx context.Context, db *sql.DB, tx *sql.Tx, v *secrets.Vault, user, id int64, plan string, creating bool) (PublicationResult, error) {
	result := PublicationResult{ID: id}
	p := &result.Preview
	p.Endpoint = providerURL("npm")

	database := errors.New("Database non disponibile. Rileggi le risorse prima di riprovare.")
	var err error
	p.Target, err = catalog.ProxyIP(instance.Get("PILOT_PROXY_IP"))
	if err != nil {
		return result, err
	}
	var paths []byte
	if tx.QueryRowContext(ctx, "SELECT domain,upstream,tls,websocket,proxy_paths FROM services WHERE id=$1 FOR UPDATE", id).Scan(&p.Domain, &p.Upstream, &p.TLS, &p.Websocket, &paths) != nil || json.Unmarshal(paths, &p.Paths) != nil {
		return result, errors.New("Seleziona un servizio salvato.")
	}
	if len(p.Paths) == 0 {
		p.Paths = nil
	}
	var expected publicationPreview
	if plan != "" {
		var raw []byte
		if tx.QueryRowContext(ctx, `SELECT preview FROM service_publications WHERE id=$1 AND service_id=$2 AND actor_id=$3 AND status='pending' AND expires_at>now() FOR UPDATE`, plan, id, user).Scan(&raw) != nil || json.Unmarshal(raw, &expected) != nil {
			return result, errors.New("Anteprima scaduta o già usata. Ricalcola il piano.")
		}
	}
	if !catalog.PublicationEnabled(p.Endpoint) {
		return result, errors.New("Collega Nginx Proxy Manager in Impostazioni e verifica che PILOT_SERVICE_PUBLISH_ORIGIN, se impostato, corrisponda al pannello.")
	}
	type source struct {
		provider, kind, zone, revision, key string
		adapter                             catalog.Adapter
		snapshot                            catalog.Snapshot
	}
	sources := []source{{provider: "npm", kind: "routes"}}
	if tx.QueryRowContext(ctx, "SELECT revision FROM providers WHERE kind='npm' AND endpoint=$1 FOR UPDATE", p.Endpoint).Scan(&p.ProxyRevision) != nil {
		return result, errors.New("Collega il provider npm da Impostazioni.")
	}
	sources[0].revision = p.ProxyRevision
	targets, err := dnsTargets(ctx, tx, p.Domain, false)
	if err != nil {
		return result, err
	}
	p.DNSProvider, p.DNSRevision = targets[0].Provider, targets[0].Revision
	for _, target := range targets {
		sources = append(sources, source{provider: target.Provider, kind: "records", zone: target.Zone, revision: target.Revision})
	}
	for i := range sources {
		s := &sources[i]
		endpoint := providerURL(s.provider)
		token, e := v.ProviderToken(ctx, user, s.provider, endpoint, s.revision, tx)
		if e != nil {
			return result, errors.New("Credenziale non disponibile per " + s.provider)
		}
		s.adapter = panelAdapter(ctx, tx, endpoint, string(token))
		clear(token)
		s.snapshot, e = s.adapter.Read(ctx, s.kind, s.zone)
		if e != nil {
			return result, errors.New("Inventario " + s.provider + " non leggibile. Verifica la connessione e le credenziali.")
		}
	}
	for i := 1; i < len(sources); i++ {
		s := &sources[i]
		if err = p.Inspect(s.snapshot, sources[0].snapshot); errors.Is(err, catalog.ErrCertificateMissing) {
			if !p.IssueDNS01 {
				acmeTargets, err := dnsTargets(ctx, tx, p.Domain, true)
				if err != nil {
					return result, err
				}
				for _, t := range acmeTargets {
					p.ACME = append(p.ACME, recordPreview{Provider: t.Provider, Revision: t.Revision})
				}
				p.IssueDNS01 = true
			}
		} else if err != nil {
			return result, err
		}
		s.key = p.RecordKey
		p.Records = append(p.Records, recordPreview{s.provider, s.revision, s.key})
	}
	p.RecordKey = sources[1].key
	sources[0].key = p.RouteKey
	for _, s := range sources {
		key := s.key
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
		plan = rand.Text()
		raw, _ := json.Marshal(p)
		if _, err = tx.ExecContext(ctx, "INSERT INTO service_publications(id,actor_id,service_id,preview) VALUES($1,$2,$3,$4)", plan, user, id, raw); err != nil {
			return result, database
		}
		if !creating {
			result.Plan = plan
			if tx.Commit() != nil {
				return result, database
			}
			return result, nil
		}
	} else {
		if !reflect.DeepEqual(expected, *p) {
			return result, errors.New("Servizio o provider cambiato. Ricalcola l’anteprima.")
		}
		var valid bool
		if tx.QueryRowContext(ctx, "SELECT expires_at>clock_timestamp() FROM service_publications WHERE id=$1", plan).Scan(&valid) != nil || !valid {
			return result, errors.New("Piano scaduto.")
		}
	}
	// Leave time to commit the service and the verified part of a publication
	// even if the provider stops responding after accepting a write.
	providerCtx := ctx
	if deadline, ok := ctx.Deadline(); ok {
		var cancel context.CancelFunc
		providerCtx, cancel = context.WithDeadline(ctx, deadline.Add(-5*time.Second))
		defer cancel()
	}
	if p.IssueDNS01 {
		progress(ctx, "Verifico il certificato TLS", false, false)
		sources[0].snapshot, _, err = issueCertificate(providerCtx, db, tx, v, user, sources[0].adapter, p.Domain, 0)
		if err != nil {
			return result, err
		}
		for i := 1; i < len(sources); i++ {
			s := &sources[i]
			s.snapshot, err = s.adapter.Read(providerCtx, "records", s.zone)
			if err != nil {
				return result, errors.New("Certificato installato. Inventario DNS non disponibile.")
			}
			if err = p.Inspect(s.snapshot, sources[0].snapshot); err != nil {
				return result, err
			}
			if s.key != p.RecordKey || sources[0].key != p.RouteKey {
				return result, errors.New("Risorse cambiate durante la verifica DNS-01. Ricalcola l’anteprima.")
			}
		}
		p.RecordKey = sources[1].key
		p.IssueDNS01 = false
	}
	status := "verified"
	var failure error
	for _, s := range sources {
		if s.kind == "routes" {
			progress(ctx, "Configuro il proxy Nginx", false, false)
		} else {
			progress(ctx, "Configuro il DNS", false, false)
		}
		publication := p.Publication
		if s.kind == "records" {
			publication.RecordKey = s.key
		}
		snapshot, item, e := s.adapter.Ensure(providerCtx, publication, s.zone, s.snapshot)
		if e != nil {
			status = "uncertain"
			denied := errors.Is(e, catalog.ErrProviderDenied)
			previous := failure
			switch {
			case s.provider == "cloudflare" && denied:
				failure = errors.New("Proxy verificato. Cloudflare ha rifiutato la scrittura. Controlla il token e il permesso DNS Edit sulla zona.")
			case s.kind == "records" && denied:
				failure = errors.New("Proxy verificato. Il provider DNS ha rifiutato la scrittura. Controlla i permessi del token sulla zona.")
			case s.kind == "records":
				failure = errors.New("Proxy verificato. Il provider non ha confermato il record DNS. Pilot aggiornerà l’inventario automaticamente.")
			case denied:
				failure = errors.New("NPM ha rifiutato la scrittura. Controlla il token e i permessi. DNS invariato.")
			default:
				failure = errors.New("Proxy non verificato. Pilot aggiornerà l’inventario automaticamente. DNS invariato.")
			}
			// Preflight succeeded. An explicit rejection leaves the inventory
			// usable. An ambiguous write requires a fresh read before editing.
			data, _ := json.Marshal(s.snapshot)
			if _, err = tx.ExecContext(ctx, "UPDATE providers SET healthy=$1,checked_at=clock_timestamp(),revision=$2,snapshot=$3 WHERE kind=$4", denied, rand.Text(), data, s.provider); err != nil {
				return result, database
			}
			if s.kind == "records" && len(targets) > 1 {
				failure = errors.Join(previous, errors.New(s.provider+" · "+failure.Error()))
				continue
			}
			break
		}
		data, _ := json.Marshal(snapshot)
		if _, err = tx.ExecContext(ctx, "UPDATE providers SET healthy=true,checked_at=clock_timestamp(),revision=$1,snapshot=$2 WHERE kind=$3", rand.Text(), data, s.provider); err != nil {
			return result, database
		}
		// A matching item already on the provider retains its original ownership.
		if s.key != "" {
			continue
		}
		desired, _ := json.Marshal(item)
		res, e := tx.ExecContext(ctx, `INSERT INTO resource_bindings(provider,kind,resource,service_id,desired,created_by_service) VALUES($1,$2,$3,$4,$5,true)
 ON CONFLICT(provider,kind,resource) DO UPDATE SET desired=excluded.desired WHERE resource_bindings.service_id=excluded.service_id AND resource_bindings.created_by_service`, s.provider, s.kind, item.Key, id, desired)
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
	if _, err = tx.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", user, "DNS and proxy publication · "+p.Domain+" · "+status+" · "+plan); err != nil || tx.Commit() != nil {
		return result, database
	}
	result.Published = failure == nil
	if failure != nil {
		result.Failure = failure.Error()
	}
	return result, nil
}
