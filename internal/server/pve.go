package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"pilot/internal/pve"
	"pilot/internal/secrets"
)

func pveBinding(id string, c pve.Config) string {
	return secrets.PVEBinding(id, c.Endpoint, c.TokenID, c.CA)
}

func (a api) pveRoutes(r chi.Router, v *secrets.Vault) {
	r.Get("/pve", a.admin(func(w http.ResponseWriter, r *http.Request) {
		var data json.RawMessage
		err := a.db.QueryRowContext(r.Context(), `SELECT coalesce(json_agg(t),'[]') FROM (
    SELECT id, revision, name, endpoint, token_id, power_enabled, secret_id, ca_pem, resources, checked_at, attempted_at, failure,
      (failure<>'' OR checked_at < now()-interval '15 minutes') stale
    FROM pve_sources ORDER BY name,id) t`).Scan(&data)
		if err != nil {
			unavailable(w)
			return
		}
		w.Write(data)
	}))
	save := a.admin(func(w http.ResponseWriter, r *http.Request) {
		var c pve.Config
		if !bodyJSON(w, r, &c) {
			fail(w, 400, "Configurazione PVE non valida")
			return
		}
		if err := c.Validate(); err != nil {
			fail(w, 400, err.Error())
			return
		}
		ctx := r.Context()
		id := chi.URLParam(r, "id")
		create := id == ""
		if create {
			id = rand.Text()
		}
		resources, err := pve.Inventory(ctx, c)
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		raw, _ := json.Marshal(resources)
		sealed := v.SealPVE(pveBinding(id, c), []byte(c.Token))
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			unavailable(w)
			return
		}
		defer tx.Rollback()
		actor := ctx.Value(userKey{})
		secretID := rand.Text()
		action := "create"
		if create {
			// Reserve the short name once. Additional origins never rotate another token.
			result, e := tx.ExecContext(ctx, "INSERT INTO secrets(id,ref,ciphertext) VALUES($1,'secret://pilot/pve',$2) ON CONFLICT(ref) DO NOTHING", secretID, sealed)
			if e != nil {
				unavailable(w)
				return
			}
			if n, _ := result.RowsAffected(); n == 0 {
				if _, e = tx.ExecContext(ctx, "INSERT INTO secrets(id,ref,ciphertext) VALUES($1,$2,$3)", secretID, "secret://pilot/pve-"+id, sealed); e != nil {
					unavailable(w)
					return
				}
			}
		} else {
			action = "rotate"
			err = tx.QueryRowContext(ctx, `UPDATE secrets SET ciphertext=$1,version=version+1,revision=revision+1,updated_at=now()
            WHERE id=(SELECT secret_id FROM pve_sources WHERE id=$2 AND revision=$3) RETURNING id`, sealed, id, r.Header.Get("If-Match")).Scan(&secretID)
			if errors.Is(err, sql.ErrNoRows) {
				fail(w, 409, "Origine PVE modificata. Ricarica l’elenco")
				return
			}
			if err != nil {
				unavailable(w)
				return
			}
		}
		args := []any{id, rand.Text(), c.Name, c.Endpoint, c.TokenID, c.CA, secretID, raw}
		query := `INSERT INTO pve_sources(id,revision,name,endpoint,token_id,ca_pem,secret_id,resources)
    VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT(endpoint) DO NOTHING`
		if !create {
			// Replacing a token must never reassign the origin to another cluster.
			query = `UPDATE pve_sources SET revision=$2,name=$3,token_id=$5,ca_pem=$6,secret_id=$7,resources=$8,
      power_enabled=power_enabled AND ca_pem=$6 AND token_id=$5,
      checked_at=now(),attempted_at=now(),failure='' WHERE id=$1 AND endpoint=$4 AND revision=$9`
			args = append(args, r.Header.Get("If-Match"))
		}
		result, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			unavailable(w)
			return
		}
		if n, _ := result.RowsAffected(); n != 1 {
			fail(w, 409, "Origine PVE già presente o modificata. Ricarica l’elenco")
			return
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO secret_events(secret_id,ref,actor_id,action,version) SELECT id,ref,$2,$3,version FROM secrets WHERE id=$1`, secretID, actor, action); err != nil || tx.Commit() != nil {
			unavailable(w)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"id": id})
	})
	a.pvePowerRoutes(r, v)
	r.Post("/pve", save)
	r.Put("/pve/{id}", save)
	r.Post("/pve/{id}/sync", a.admin(func(w http.ResponseWriter, r *http.Request) {
		err := syncPVE(r.Context(), a.db, v, chi.URLParam(r, "id"))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				fail(w, 409, "Origine PVE modificata. Ricarica l’elenco")
				return
			}
			unavailable(w)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	r.Delete("/pve/{id}", a.admin(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		res, err := a.db.ExecContext(ctx, `WITH removed AS (
        DELETE FROM pve_sources WHERE id=$1 AND revision=$2 RETURNING secret_id
        ), deleted AS (
        DELETE FROM secrets WHERE id IN (SELECT secret_id FROM removed) RETURNING id,ref,version
        ) INSERT INTO secret_events(secret_id,ref,actor_id,action,version)
          SELECT id,ref,$3,'delete',version FROM deleted`, chi.URLParam(r, "id"), r.Header.Get("If-Match"), ctx.Value(userKey{}))
		if err != nil {
			unavailable(w)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			fail(w, 409, "Origine PVE modificata. Ricarica l’elenco")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

// Keep the last good snapshot. A concurrent sync, token rotation or removal
// invalidates this read before it can replace newer data.
func syncPVE(ctx context.Context, db *sql.DB, v *secrets.Vault, id string) error {
	var c pve.Config
	var sealed []byte
	var revision string
	var attempted time.Time
	err := db.QueryRowContext(ctx, `SELECT endpoint,token_id,ca_pem,(SELECT ciphertext FROM secrets WHERE id=pve_sources.secret_id),revision,attempted_at FROM pve_sources WHERE id=$1`, id).Scan(&c.Endpoint, &c.TokenID, &c.CA, &sealed, &revision, &attempted)
	if err != nil {
		return err
	}
	token, err := v.OpenPVE(pveBinding(id, c), sealed)
	var snapshot []byte
	failure := "Credenziale PVE non disponibile. Aggiorna il token"
	if err == nil {
		c.Token = string(token)
		clear(token)
		data, e := pve.Inventory(ctx, c)
		if e != nil {
			failure = e.Error()
		} else {
			snapshot, _ = json.Marshal(data)
			failure = ""
		}
	}
	result, err := db.ExecContext(ctx, `UPDATE pve_sources SET attempted_at=now(),failure=$4,
  resources=coalesce($5::jsonb,resources),checked_at=CASE WHEN $4='' THEN now() ELSE checked_at END
  WHERE id=$1 AND revision=$2 AND attempted_at=$3`, id, revision, attempted, failure, snapshot)
	if err == nil {
		if n, _ := result.RowsAffected(); n != 1 {
			return sql.ErrNoRows
		}
	}
	return err
}

func pollPVE(ctx context.Context, db *sql.DB, v *secrets.Vault) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		_, _ = db.ExecContext(ctx, `UPDATE pve_actions SET state='manual', message='Check the result in Proxmox' WHERE state='running' AND created_at<now()-interval '12 minutes'`)
		rows, err := db.QueryContext(ctx, `SELECT id FROM pve_sources WHERE attempted_at <= now()-interval '3 minutes' ORDER BY attempted_at`)
		if err == nil {
			var ids []string
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					ids = append(ids, id)
				}
			}
			rows.Close()
			for _, id := range ids {
				if ctx.Err() != nil {
					return
				}
				_ = syncPVE(ctx, db, v, id)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
