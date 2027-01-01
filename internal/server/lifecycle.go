package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"pilot/internal/catalog"
	"pilot/internal/secrets"
	"strconv"
	"strings"
	"time"
)

type resourceRequest struct {
	chatTarget   string
	ID, Revision string
	CheckOnly    bool `json:"check_only"`
	catalog.Mutation
}

func (a api) lifecycle(v *secrets.Vault, confirm bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in resourceRequest
		if !bodyJSON(w, r, &in) || confirm != (in.ID != "") || in.CheckOnly && (confirm || in.Action != "create") {
			fail(w, 400, "Piano non valido")
			return
		}
		result, status, message := a.runResource(r.Context(), v, r.Context().Value(userKey{}).(int64), in, nil)
		if status != 200 {
			fail(w, status, message)
			return
		}
		json.NewEncoder(w).Encode(result)
	}
}

// Chat and the catalog share validation, one-use plans and provider verification.
// Only the chat tool can attach a review, never a field from the HTTP request.
func (a api) runResource(parent context.Context, v *secrets.Vault, user int64, in resourceRequest, chat *principal) (object, int, string) {
	ctx, cancel := context.WithTimeout(parent, certificateTimeout)
	defer cancel()
	confirm := in.ID != ""
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		return nil, 503, "Database non disponibile"
	}
	defer tx.Rollback()
	var digest, body []byte
	if confirm {
		if !reviewAllowed(ctx, tx, in.ID) {
			return nil, 403, "Delega revocata"
		}
		in.Mutation = catalog.Mutation{}
		if tx.QueryRowContext(ctx, "SELECT mutation,revision,fingerprint FROM resource_plans WHERE id=$1 AND actor_id=$2 AND status='pending' AND expires_at>now() FOR UPDATE", in.ID, user).Scan(&body, &in.Revision, &digest) != nil || json.Unmarshal(body, &in.Mutation) != nil {
			return nil, 409, "Piano scaduto o già utilizzato"
		}
	}
	var targets []dnsTarget
	if in.Kind == "records" && in.Action == "create" {
		targets, e = dnsTargets(ctx, tx, zoneName(in.Item.Name), false)
		if e != nil {
			return nil, 400, e.Error()
		}
	}
	provider := "npm"
	if in.Kind == "records" {
		provider = recordProvider(ctx, tx, in.Revision)
		if provider == "" {
			return nil, 409, "Inventario DNS cambiato o scope Domain disabilitato"
		}
	}
	endpoint := providerURL(provider)
	var zone, domain string
	dns01 := in.Kind == "certs" && (in.Action == "create" || in.Action == "renew" || in.Action == "migrate")
	if !catalog.StaticWritable(endpoint) && !(dns01 && catalog.PublicationEnabled(endpoint)) {
		return nil, 409, "Scritture non abilitate per questo provider"
	}
	if tx.QueryRowContext(ctx, "SELECT zone_id,zone FROM providers p WHERE kind=$1 AND endpoint=$2 AND revision=$3 AND "+currentProvider+" FOR UPDATE", provider, endpoint, in.Revision).Scan(&zone, &domain) != nil {
		return nil, 409, "Aggiorna l’inventario e verifica i permessi di scrittura"
	}
	if in.Action == "create" {
		if in.Kind == "records" {
			in.Item.Name = zoneName(in.Item.Name)
			if in.Item.Name == "" || in.Item.Name != domain && !strings.HasSuffix(in.Item.Name, "."+domain) {
				return nil, 400, "Nome fuori dalla zona DNS"
			}
			// Technitium requires a concrete TTL. Normalize before preparing
			// either provider so the confirmed mutation is identical to the preview.
			if in.Item.TTL == 1 {
				for _, target := range targets {
					if target.Provider == "technitium" {
						in.Item.TTL = 300
					}
				}
			}
			if in.Item.RecordType == "CNAME" {
				in.Item.Value = zoneName(in.Item.Value)
			}
		} else if dns01 {
			in.Item.Domain = certificateDomain(in.Item.Domain)
			if in.Item.Domain == "" {
				return nil, 400, "Dominio non valido per DNS-01"
			}
		} else if in.Kind != "streams" {
			in.Item.Domain = zoneName(in.Item.Domain)
			if in.Item.Domain == "" {
				return nil, 400, "Dominio non valido"
			}
		}
	} else {
		var allowed bool
		if tx.QueryRowContext(ctx, "SELECT service_id IS NULL FROM resource_bindings WHERE provider=$1 AND kind=$2 AND resource=$3 FOR UPDATE", provider, in.Kind, in.Item.Key).Scan(&allowed) != nil || !allowed {
			return nil, 409, "Solo le risorse statiche possono essere modificate manualmente"
		}
	}
	token, e := v.ProviderToken(ctx, user, provider, endpoint, in.Revision, tx)
	defer clear(token)
	if e != nil {
		return nil, 409, "Token non disponibile"
	}
	adapter := panelAdapter(ctx, tx, endpoint, string(token))
	p, e := adapter.Prepare(ctx, zone, in.Mutation)
	if e != nil && in.Kind == "streams" {
		return nil, 409, e.Error()
	}
	if e != nil {
		return nil, 409, "Verifica inventario, dipendenze, conflitti e parametri. Nessuna modifica applicata."
	}
	var renewID int
	if dns01 {
		targets, e = dnsTargets(ctx, tx, p.Item.Domain, true)
		if e != nil {
			return nil, 409, e.Error()
		}
		if p.Migration != nil {
			var owned bool
			if tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM dns01_certificates WHERE endpoint=$1 AND certificate_id::text||'/'||domain=$2)", endpoint, p.Item.Key).Scan(&owned) != nil || owned {
				return nil, 409, "Il certificato è già gestito da Pilot tramite DNS-01."
			}
		}
		if in.Action == "renew" {
			prefix, _, _ := strings.Cut(p.Item.Key, "/")
			renewID, _ = strconv.Atoi(prefix)
			var owned bool
			if renewID <= 0 || tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM dns01_certificates WHERE endpoint=$1 AND domain=$2 AND certificate_id=$3)", endpoint, p.Item.Domain, renewID).Scan(&owned) != nil || !owned {
				return nil, 409, "Puoi rinnovare solo certificati DNS-01 emessi da Pilot."
			}
		}
	}
	if in.Kind == "locations" {
		parent := p.ParentKey
		if in.Action == "delete" {
			parent = strings.TrimSuffix(p.Item.Key, p.Item.Path)
		}
		if !staticProxy(ctx, tx, parent) {
			return nil, 409, "Il percorso richiede un proxy statico di Pilot."
		}
	}
	type mirror struct {
		target   dnsTarget
		adapter  catalog.Adapter
		prepared catalog.Prepared
	}
	var mirrors []mirror
	if len(targets) > 0 {
		h := sha256.New()
		h.Write(p.Fingerprint[:])
		json.NewEncoder(h).Encode(targets)
		for _, t := range targets {
			if dns01 || t.Provider == provider {
				continue
			}
			ep := providerURL(t.Provider)
			token, err := v.ProviderToken(ctx, user, t.Provider, ep, t.Revision, tx)
			if err != nil {
				return nil, 409, "Token non disponibile per " + t.Provider
			}
			other := panelAdapter(ctx, tx, ep, string(token))
			clear(token)
			prepared, err := other.Prepare(ctx, t.Zone, in.Mutation)
			if err != nil {
				return nil, 409, "Controlla i parametri e i conflitti su " + t.Provider
			}
			h.Write(prepared.Fingerprint[:])
			mirrors = append(mirrors, mirror{t, other, prepared})
		}
		copy(p.Fingerprint[:], h.Sum(nil))
	}
	if confirm && !bytes.Equal(p.Fingerprint[:], digest) {
		return nil, 409, "Piano cambiato. Ricalcola l’anteprima."
	}
	if in.CheckOnly {
		return object{"item": p.Item}, 200, ""
	}
	if !confirm {
		in.ID = rand.Text()
		body, _ = json.Marshal(p.Mutation)
		var expires time.Time
		e = tx.QueryRowContext(ctx, "INSERT INTO resource_plans(id,actor_id,revision,mutation,fingerprint) VALUES($1,$2,$3,$4,$5) RETURNING expires_at", in.ID, user, in.Revision, body, p.Fingerprint[:]).Scan(&expires)
		if e == nil && chat != nil {
			spec := catalogAction{kind: in.Kind, action: in.Action}
			name := spec.target(p.Item)
			if chat.user != user || name == "" || name != in.chatTarget || !spec.allowed(*chat, name) {
				return nil, 403, "Destinazione o delega non valida"
			}
			if in.Kind == "records" && p.Item.RecordType != "A" && p.Item.RecordType != "AAAA" && p.Item.RecordType != "CNAME" {
				return nil, 409, "Tipo DNS non supportato in chat"
			}
			_, e = tx.ExecContext(ctx, `INSERT INTO assistant_reviews(id,owner_id,client,conversation_id,grant_id,scope,resource,preview)
                VALUES($1,$2,'chat',$3,'',$4,$5,$6)`, in.ID, user, chat.conversation, spec.scope(), name, body)
		}
		if e != nil || tx.Commit() != nil {
			return nil, 503, "Database non disponibile"
		}
		return object{"id": in.ID, "item": p.Item, "migration": p.Migration, "dns_targets": targets, "expires_at": expires}, 200, ""
	}
	var valid bool
	if tx.QueryRowContext(ctx, "SELECT expires_at>clock_timestamp() FROM resource_plans WHERE id=$1", in.ID).Scan(&valid) != nil || !valid {
		return nil, 409, "Piano scaduto"
	}
	var snapshot catalog.Snapshot
	var item catalog.Resource
	var err error
	if dns01 {
		if p.Migration != nil {
			snapshot, item, err = a.migrateCertificate(ctx, tx, v, user, adapter, p)
		} else {
			snapshot, item, err = issueCertificate(ctx, a.db, tx, v, user, adapter, p.Item.Domain, renewID)
		}
		if err != nil {
			if p.Migration != nil {
				if snapshot != nil {
					raw, _ := json.Marshal(snapshot)
					_, _ = tx.ExecContext(ctx, "UPDATE providers SET snapshot=$1,checked_at=clock_timestamp(),revision=$2 WHERE kind='npm'", raw, rand.Text())
				}
				_, _ = tx.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", user, "DNS-01 migration incomplete · "+p.Item.Domain)
			}
			status := "uncertain"
			if errors.Is(err, catalog.ErrTXTTimeout) {
				status = "failed"
			}
			if _, e = tx.ExecContext(ctx, "UPDATE resource_plans SET status=$2 WHERE id=$1", in.ID, status); e == nil {
				_ = tx.Commit()
			}
			return nil, 409, err.Error()
		}
	} else {
		snapshot, item, err = adapter.Execute(ctx, zone, p)
	}
	if errors.Is(err, catalog.ErrProviderDenied) && !dns01 && len(mirrors) == 0 {
		if _, e = tx.ExecContext(ctx, "UPDATE resource_plans SET status='failed' WHERE id=$1", in.ID); e != nil || tx.Commit() != nil {
			return nil, 503, "Database non disponibile"
		}
		return nil, 403, "Il provider ha rifiutato la scrittura. Controlla il token e i permessi."
	}
	status := "verified"
	if err != nil {
		status = "uncertain"
	}
	e = saveResourceSnapshot(ctx, tx, provider, snapshot, err)
	if e == nil && err == nil && !dns01 {
		if in.Action == "delete" {
			_, e = tx.ExecContext(ctx, "DELETE FROM resource_bindings WHERE provider=$1 AND kind=$2 AND resource=$3 AND service_id IS NULL", provider, in.Kind, in.Item.Key)
			if e == nil && in.Kind == "certs" {
				_, e = tx.ExecContext(ctx, "DELETE FROM dns01_certificates WHERE endpoint=$1 AND certificate_id::text||'/'||domain=$2", endpoint, in.Item.Key)
			}
		} else {
			desired, _ := json.Marshal(item)
			_, e = tx.ExecContext(ctx, "INSERT INTO resource_bindings(provider,kind,resource,desired) VALUES($1,$2,$3,$4) ON CONFLICT(provider,kind,resource) DO UPDATE SET desired=excluded.desired WHERE $5='renew' AND resource_bindings.service_id IS NULL", provider, in.Kind, item.Key, desired, in.Action)
		}
	}
	for _, m := range mirrors {
		if e != nil {
			break
		}
		snapshot, record, writeErr := m.adapter.Execute(ctx, m.target.Zone, m.prepared)
		e = saveResourceSnapshot(ctx, tx, m.target.Provider, snapshot, writeErr)
		if writeErr != nil {
			err = writeErr
			status = "uncertain"
		} else if e == nil {
			desired, _ := json.Marshal(record)
			_, e = tx.ExecContext(ctx, "INSERT INTO resource_bindings(provider,kind,resource,desired) VALUES($1,'records',$2,$3)", m.target.Provider, record.Key, desired)
		}
		provider += " + " + m.target.Provider
	}
	if e == nil {
		_, e = tx.ExecContext(ctx, "UPDATE resource_plans SET status=$2 WHERE id=$1", in.ID, status)
	}
	if e == nil {
		_, e = tx.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", user, provider+" · "+in.Kind+" · "+in.Action+" · "+status+" · "+in.ID)
	}
	if e != nil || tx.Commit() != nil || err != nil {
		return nil, 409, "Esito incerto. Sincronizza il provider prima di riprovare."
	}
	return object{"id": in.ID, "item": item}, 200, ""
}

func saveResourceSnapshot(ctx context.Context, tx *sql.Tx, provider string, snapshot catalog.Snapshot, writeErr error) error {
	data, _ := json.Marshal(snapshot)
	_, err := tx.ExecContext(ctx, `UPDATE providers SET healthy=$1,checked_at=CASE WHEN $1 THEN clock_timestamp() ELSE checked_at END,
 revision=$2,snapshot=CASE WHEN $1 THEN $3::jsonb ELSE snapshot END WHERE kind=$4`, writeErr == nil, rand.Text(), data, provider)
	return err
}

// NPM rewrites the parent document when editing a location.
func staticProxy(ctx context.Context, tx *sql.Tx, key string) bool {
	var ok bool
	return tx.QueryRowContext(ctx, "SELECT service_id IS NULL FROM resource_bindings WHERE provider='npm' AND kind='routes' AND resource=$1 FOR SHARE", key).Scan(&ok) == nil && ok
}
