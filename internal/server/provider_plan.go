package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/go-chi/chi/v5"
	"net/http"
	"strconv"
	"strings"
	"time"

	"pilot/internal/catalog"
	"pilot/internal/secrets"
)

type providerSelection struct {
	Kind     string `json:"kind"`
	Key      string `json:"key"`
	Revision string `json:"revision"`
	ID       string `json:"id"`
}

func (a api) providerPlan(v *secrets.Vault, confirm bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in providerSelection
		if !bodyJSON(w, r, &in) || confirm != (in.ID != "") {
			fail(w, 400, "Piano non valido")
			return
		}
		user := r.Context().Value(userKey{}).(int64)
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			unavailable(w)
			return
		}
		defer tx.Rollback()
		var digest []byte
		if confirm {
			if !reviewAllowed(ctx, tx, in.ID) {
				fail(w, 403, "Delega revocata")
				return
			}
			err = tx.QueryRowContext(ctx, `SELECT kind,resource,revision,fingerprint FROM provider_plans
    WHERE id=$1 AND actor_id=$2 AND status='pending' AND expires_at>now() FOR UPDATE`, in.ID, user).Scan(&in.Kind, &in.Key, &in.Revision, &digest)
			if err != nil {
				fail(w, 409, "Piano scaduto, già usato o non disponibile")
				return
			}
		}
		provider := "npm"
		if in.Kind == "records" {
			provider = "cloudflare"
		} else if !catalog.IngressKind(in.Kind) {
			fail(w, 400, "Risorsa non supportata")
			return
		}
		endpoint := providerURL(provider)
		if !catalog.StaticWritable(endpoint) {
			fail(w, 403, "Scrittura disabilitata per questo provider")
			return
		}
		var zone string
		err = tx.QueryRowContext(ctx, `SELECT zone_id FROM providers p WHERE kind=$1 AND endpoint=$2 AND revision=$3 AND `+currentProvider+` FOR UPDATE`, provider, endpoint, in.Revision).Scan(&zone)
		if err != nil {
			fail(w, 409, "Inventario cambiato o scaduto. Verifica gli inventari.")
			return
		}
		var body []byte
		var service sql.NullInt64
		err = tx.QueryRowContext(ctx, `SELECT desired,service_id FROM resource_bindings WHERE provider=$1 AND kind=$2 AND resource=$3 FOR UPDATE`, provider, in.Kind, in.Key).Scan(&body, &service)
		rule := catalog.Binding{Kind: in.Kind}
		if err != nil || json.Unmarshal(body, &rule.Desired) != nil || rule.Desired.Key != in.Key {
			fail(w, 409, "Associazione non disponibile")
			return
		}
		scope := chi.URLParam(r, "id")
		if service.Valid && (scope != strconv.FormatInt(service.Int64, 10) || !catalog.Writable(endpoint)) || !service.Valid && scope != "" {
			fail(w, 403, "Le risorse gestite seguono il servizio associato.")
			return
		}
		if in.Kind == "locations" && !service.Valid && !staticProxy(ctx, tx, strings.TrimSuffix(in.Key, rule.Desired.Path)) {
			fail(w, 409, "Il percorso richiede un proxy statico di Pilot.")
			return
		}
		if service.Valid {
			err = tx.QueryRowContext(ctx, "SELECT name,upstream,tls,websocket FROM services WHERE id=$1 FOR SHARE", service.Int64).Scan(&rule.Service, &rule.Upstream, &rule.TLS, &rule.Websocket)
			if err != nil {
				fail(w, 409, "Servizio non disponibile")
				return
			}
		}
		token, err := v.ProviderToken(ctx, user, provider, endpoint, in.Revision, tx)
		defer clear(token)
		if err != nil {
			secretError(w, err)
			return
		}
		adapter := catalog.Adapter{Endpoint: endpoint, Token: string(token)}
		change, err := adapter.Plan(ctx, zone, rule)
		if confirm && (err != nil || !bytes.Equal(digest, change.Fingerprint[:])) {
			if _, e := tx.ExecContext(ctx, "UPDATE provider_plans SET status='stale' WHERE id=$1", in.ID); e != nil || tx.Commit() != nil {
				unavailable(w)
				return
			}
			fail(w, 409, "Stato cambiato o non verificabile. Nessuna scrittura. Prepara un nuovo piano.")
			return
		}
		if err != nil {
			fail(w, 409, err.Error())
			return
		}
		if !confirm {
			if change.Comparison.Status == "aligned" {
				json.NewEncoder(w).Encode(map[string]any{"writes": 0, "comparison": change.Comparison})
				return
			}
			in.ID = rand.Text()
			var expires time.Time
			err = tx.QueryRowContext(ctx, `INSERT INTO provider_plans(id,actor_id,kind,resource,revision,fingerprint)
    VALUES($1,$2,$3,$4,$5,$6) RETURNING expires_at`, in.ID, user, in.Kind, in.Key, in.Revision, change.Fingerprint[:]).Scan(&expires)
			if err != nil || tx.Commit() != nil {
				unavailable(w)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"id": in.ID, "expires_at": expires, "writes": 1, "comparison": change.Comparison, "certificate": change.Certificate})
			return
		}
		// Recheck the deadline after network I/O, immediately before the single write.
		var valid bool
		if tx.QueryRowContext(ctx, "SELECT expires_at>clock_timestamp() FROM provider_plans WHERE id=$1", in.ID).Scan(&valid) != nil || !valid {
			fail(w, 409, "Piano scaduto")
			return
		}
		err = adapter.Apply(ctx, change)
		snapshot, readErr := adapter.Read(ctx, in.Kind, zone)
		verified := err == nil && readErr == nil && catalog.Compare(snapshot, []catalog.Binding{rule}, true)[0].Status == "aligned"
		status, msg := "verified", "Modifica verificata · "
		if !verified {
			status, msg = "failed", "Esito da verificare · "
			if errors.Is(err, catalog.ErrRestored) {
				msg = "Verifica fallita, proxy ripristinato · "
			}
		}
		restored := errors.Is(err, catalog.ErrRestored) && readErr == nil
		data, _ := json.Marshal(snapshot)
		_, err = tx.ExecContext(ctx, `UPDATE providers SET healthy=$1,checked_at=now(),snapshot=CASE WHEN $1 THEN $2::jsonb ELSE snapshot END,revision=$3 WHERE kind=$4`, verified || restored, data, rand.Text(), provider)
		if err == nil {
			_, err = tx.ExecContext(ctx, "UPDATE provider_plans SET status=$1 WHERE id=$2", status, in.ID)
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", user, msg+provider+" · "+in.Key+" · piano "+in.ID)
		}
		if err != nil || tx.Commit() != nil {
			unavailable(w)
			return
		}
		if restored {
			fail(w, 502, catalog.ErrRestored.Error())
			return
		}
		if !verified {
			fail(w, 502, "Modifica non verificata. Controlla il provider prima di riprovare.")
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"writes": 1, "status": status})
	}
}
