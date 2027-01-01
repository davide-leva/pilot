package server

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"pilot/internal/catalog"
	"pilot/internal/secrets"
)

// Adoption is local. Accept only the identity the admin reviewed, never a
// client-supplied desired state, service association or provider destination.
func (a api) adoptResource(v *secrets.Vault) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		kind := chi.URLParam(r, "kind")
		provider := "npm"
		if kind != "records" && kind != "certs" && !catalog.IngressKind(kind) {
			fail(w, 404, "Risorsa non valida")
			return
		}
		var in struct{ Key, Revision string }
		if !bodyJSON(w, r, &in) || in.Key == "" || in.Revision == "" {
			fail(w, 400, "Indica chiave e revisione della risorsa.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		if kind == "records" {
			provider = recordProvider(ctx, a.db, in.Revision)
			if provider == "" {
				fail(w, 409, "Inventario DNS cambiato o scope Domain disabilitato")
				return
			}
		}
		live, err := readInventory(ctx, a.db, v, provider, ctx.Value(userKey{}).(int64), false)
		if err != nil || !live.healthy || live.revision != in.Revision {
			fail(w, 409, "Inventario cambiato o provider non raggiungibile. Aggiorna i dati e riprova.")
			return
		}
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			unavailable(w)
			return
		}
		defer tx.Rollback()
		// Serialize with publication, provider reconnection and other adoptions.
		// Compare just this resource, rejecting duplicate or missing provider keys.
		res, err := tx.ExecContext(ctx, `WITH locked AS (
   SELECT snapshot FROM providers p WHERE kind=$1 AND endpoint=$2 AND revision=$3 AND `+currentProvider+` FOR UPDATE
  ), previous AS (
   SELECT item FROM locked CROSS JOIN jsonb_array_elements(snapshot->$4::text) item WHERE item->>'key'=$5
  ), live AS (
   SELECT item FROM jsonb_array_elements($6::jsonb->$4::text) item WHERE item->>'key'=$5
  )
  INSERT INTO resource_bindings(provider,kind,resource,desired)
  SELECT $1,$4,$5,item FROM live WHERE ($1<>'technitium' OR NOT coalesce((item->>'custom')::boolean,false)) AND (SELECT count(*) FROM live)=1 AND (SELECT count(*) FROM previous)=1
   AND EXISTS(SELECT FROM previous WHERE previous.item=live.item)
  ON CONFLICT DO NOTHING`, provider, providerURL(provider), in.Revision, kind, in.Key, live.data)
		if err != nil {
			unavailable(w)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			fail(w, 409, "Risorsa cambiata, assente o già in gestione. Aggiorna l’inventario.")
			return
		}
		finishCatalog(w, r, tx, "Resource adopted as static · "+provider+" · "+kind+" · "+in.Key, in.Key)
	}
}
