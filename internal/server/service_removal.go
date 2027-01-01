package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"pilot/internal/catalog"
	"pilot/internal/secrets"
)

type serviceRemoval struct {
	provider, kind, key, endpoint, zone, revision string
	raw                                           []byte
	removal                                       catalog.ServiceRemoval
}

// Lock in the same order as publication, then validate both providers before
// removing DNS first. Keep the service until every deletion is confirmed.
func removeService(ctx context.Context, w http.ResponseWriter, r *http.Request, tx *sql.Tx, v *secrets.Vault, id int64) {
	var domain string
	var paths []catalog.ServicePath
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT domain,proxy_paths FROM services WHERE id=$1 FOR UPDATE", id).Scan(&domain, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "Servizio non trovato")
		return
	}
	if err != nil || json.Unmarshal(raw, &paths) != nil {
		unavailable(w)
		return
	}
	rows, err := tx.QueryContext(ctx, `SELECT b.provider,b.kind,b.resource,b.desired,p.endpoint,p.zone_id,p.revision
        FROM resource_bindings b JOIN providers p ON p.kind=b.provider
        WHERE b.service_id=$1 AND b.created_by_service AND (b.kind<>'records' OR p.domain_scope) ORDER BY (b.provider='npm') DESC,b.provider FOR UPDATE OF p,b`, id)
	if err != nil {
		unavailable(w)
		return
	}
	defer rows.Close()
	var steps []serviceRemoval
	for rows.Next() {
		var s serviceRemoval
		if rows.Scan(&s.provider, &s.kind, &s.key, &s.raw, &s.endpoint, &s.zone, &s.revision) != nil {
			unavailable(w)
			return
		}
		steps = append(steps, s)
	}
	if rows.Err() != nil {
		unavailable(w)
		return
	}
	user := ctx.Value(userKey{}).(int64)
	remote, cancel := context.WithTimeout(ctx, 48*time.Second)
	defer cancel()
	for i := range steps {
		s := &steps[i]
		var item catalog.Resource
		if s.endpoint != providerURL(s.provider) || json.Unmarshal(s.raw, &item) != nil || s.key != item.Key {
			fail(w, 409, "Associazione o provider cambiato. Nessuna risorsa rimossa.")
			return
		}
		token, e := v.ProviderToken(remote, user, s.provider, s.endpoint, s.revision, tx)
		if e != nil {
			fail(w, 409, "Credenziale non disponibile per "+s.provider+". Nessuna risorsa rimossa.")
			return
		}
		adapter := catalog.Adapter{Endpoint: s.endpoint, Token: string(token)}
		clear(token)
		s.removal, e = adapter.PrepareServiceRemoval(remote, providerURL("npm"), domain, s.zone, s.kind, item, paths...)
		if e != nil {
			fail(w, 409, "Controllo di "+s.provider+" fallito. Nessuna risorsa rimossa. "+e.Error())
			return
		}
	}
	var removed []string
	for i := len(steps) - 1; i >= 0; i-- {
		s := steps[i]
		snapshot, e := s.removal.Remove(remote)
		if e != nil {
			message := "Rimozione non confermata su " + s.provider + ". "
			if len(removed) > 0 {
				message += "Rimozione già verificata su " + strings.Join(removed, ", ") + ". "
			}
			message += "Il servizio resta nel catalogo. " + e.Error() + ". Riprova per completare la rimozione."
			if _, err = tx.ExecContext(ctx, "UPDATE providers SET healthy=false,revision=$1 WHERE kind=$2", rand.Text(), s.provider); err == nil {
				_, err = tx.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", user, "Removal incomplete · "+domain+" · "+s.provider)
			}
			if err != nil || tx.Commit() != nil {
				unavailable(w)
				return
			}
			fail(w, 409, message)
			return
		}
		data, _ := json.Marshal(snapshot)
		if _, err = tx.ExecContext(ctx, "UPDATE providers SET healthy=true,checked_at=clock_timestamp(),revision=$1,snapshot=$2 WHERE kind=$3", rand.Text(), data, s.provider); err != nil {
			unavailable(w)
			return
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM resource_bindings WHERE provider=$1 AND kind=$2 AND resource=$3 AND service_id=$4 AND created_by_service`, s.provider, s.kind, s.key, id); err != nil {
			unavailable(w)
			return
		}
		removed = append(removed, s.provider)
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM services WHERE id=$1", id); err != nil {
		unavailable(w)
		return
	}
	message := "Service removed · " + domain
	if len(removed) > 0 {
		message += " · " + strings.Join(removed, ", ")
	}
	finishCatalog(w, r, tx, message, id)
}
