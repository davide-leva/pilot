package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"net/http"
	"pilot/internal/catalog"
	"pilot/internal/secrets"
	"strings"
)

func (a api) lifecycle(v *secrets.Vault, confirm bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			ID, Revision string
			catalog.Mutation
		}
		if !bodyJSON(w, r, &in) || confirm != (in.ID != "") {
			fail(w, 400, "Piano non valido")
			return
		}
		ctx := r.Context()
		user := ctx.Value(userKey{}).(int64)
		tx, e := a.db.BeginTx(ctx, nil)
		if e != nil {
			unavailable(w)
			return
		}
		defer tx.Rollback()
		var digest, body []byte
		if confirm {
			in.Mutation = catalog.Mutation{}
			if tx.QueryRowContext(ctx, "SELECT mutation,revision,fingerprint FROM resource_plans WHERE id=$1 AND actor_id=$2 AND status='pending' AND expires_at>now() FOR UPDATE", in.ID, user).Scan(&body, &in.Revision, &digest) != nil || json.Unmarshal(body, &in.Mutation) != nil {
				fail(w, 409, "Piano scaduto o già utilizzato")
				return
			}
		}
		provider := "npm"
		if in.Kind == "records" {
			provider = "cloudflare"
		}
		endpoint := providerURL(provider)
		var zone, domain string
		if !catalog.StaticWritable(endpoint) || tx.QueryRowContext(ctx, "SELECT zone_id,zone FROM providers p WHERE kind=$1 AND endpoint=$2 AND revision=$3 AND "+currentProvider+" FOR UPDATE", provider, endpoint, in.Revision).Scan(&zone, &domain) != nil {
			fail(w, 409, "Aggiorna l’inventario e verifica i permessi di scrittura")
			return
		}
		if in.Action == "create" {
			if in.Kind == "records" {
				in.Item.Name = zoneName(in.Item.Name)
				if in.Item.Name == "" || in.Item.Name != domain && !strings.HasSuffix(in.Item.Name, "."+domain) {
					fail(w, 400, "Nome fuori dalla zona DNS")
					return
				}
				if in.Item.RecordType == "CNAME" {
					in.Item.Value = zoneName(in.Item.Value)
				}
			} else if in.Kind != "streams" {
				in.Item.Domain = zoneName(in.Item.Domain)
				if in.Item.Domain == "" {
					fail(w, 400, "Dominio non valido")
					return
				}
			}
		} else {
			var allowed bool
			if tx.QueryRowContext(ctx, "SELECT service_id IS NULL FROM resource_bindings WHERE provider=$1 AND kind=$2 AND resource=$3 FOR UPDATE", provider, in.Kind, in.Item.Key).Scan(&allowed) != nil || !allowed {
				fail(w, 409, "Solo le risorse statiche possono essere modificate manualmente")
				return
			}
		}
		token, e := v.ProviderToken(ctx, user, provider, endpoint, in.Revision, tx)
		defer clear(token)
		if e != nil {
			fail(w, 409, "Token non disponibile")
			return
		}
		adapter := catalog.Adapter{Endpoint: endpoint, Token: string(token)}
		p, e := adapter.Prepare(ctx, zone, in.Mutation)
		if e != nil && in.Kind == "streams" {
			fail(w, 409, e.Error())
			return
		}
		if e != nil || confirm && !bytes.Equal(p.Fingerprint[:], digest) {
			fail(w, 409, "Verifica inventario, dipendenze, conflitti e parametri. Nessuna modifica applicata.")
			return
		}
		if in.Kind == "locations" {
			parent := p.ParentKey
			if in.Action == "delete" {
				parent = strings.TrimSuffix(p.Item.Key, p.Item.Path)
			}
			if !staticProxy(ctx, tx, parent) {
				fail(w, 409, "Il percorso richiede un proxy statico di Pilot.")
				return
			}
		}
		if !confirm {
			in.ID = rand.Text()
			body, _ = json.Marshal(p.Mutation)
			if _, e = tx.ExecContext(ctx, "INSERT INTO resource_plans(id,actor_id,revision,mutation,fingerprint) VALUES($1,$2,$3,$4,$5)", in.ID, user, in.Revision, body, p.Fingerprint[:]); e != nil || tx.Commit() != nil {
				unavailable(w)
				return
			}
			json.NewEncoder(w).Encode(object{"id": in.ID, "item": p.Item})
			return
		}
		var valid bool
		if tx.QueryRowContext(ctx, "SELECT expires_at>clock_timestamp() FROM resource_plans WHERE id=$1", in.ID).Scan(&valid) != nil || !valid {
			fail(w, 409, "Piano scaduto")
			return
		}
		snapshot, item, err := adapter.Execute(ctx, zone, p)
		status := "verified"
		if err != nil {
			status = "uncertain"
		}
		data, _ := json.Marshal(snapshot)
		_, e = tx.ExecContext(ctx, "UPDATE providers SET healthy=$1,checked_at=now(),revision=$2,snapshot=CASE WHEN $1 THEN $3::jsonb ELSE snapshot END WHERE kind=$4", err == nil, rand.Text(), data, provider)
		if e == nil && err == nil {
			if in.Action == "delete" {
				_, e = tx.ExecContext(ctx, "DELETE FROM resource_bindings WHERE provider=$1 AND kind=$2 AND resource=$3 AND service_id IS NULL", provider, in.Kind, in.Item.Key)
			} else {
				desired, _ := json.Marshal(item)
				_, e = tx.ExecContext(ctx, "INSERT INTO resource_bindings(provider,kind,resource,desired) VALUES($1,$2,$3,$4) ON CONFLICT(provider,kind,resource) DO UPDATE SET desired=excluded.desired WHERE $5='renew' AND resource_bindings.service_id IS NULL", provider, in.Kind, item.Key, desired, in.Action)
			}
		}
		if e == nil {
			_, e = tx.ExecContext(ctx, "UPDATE resource_plans SET status=$2 WHERE id=$1", in.ID, status)
		}
		if e == nil {
			_, e = tx.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", user, provider+" · "+in.Kind+" · "+in.Action+" · "+status+" · "+in.ID)
		}
		if e != nil || tx.Commit() != nil || err != nil {
			fail(w, 409, "Esito incerto. Sincronizza il provider prima di riprovare.")
			return
		}
		json.NewEncoder(w).Encode(object{"id": in.ID, "item": item})
	}
}

// NPM rewrites the parent document when editing a location.
func staticProxy(ctx context.Context, tx *sql.Tx, key string) bool {
	var ok bool
	return tx.QueryRowContext(ctx, "SELECT service_id IS NULL FROM resource_bindings WHERE provider='npm' AND kind='routes' AND resource=$1 FOR SHARE", key).Scan(&ok) == nil && ok
}
