package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"pilot/internal/pve"
	"pilot/internal/secrets"
)

func (a api) pvePowerRoutes(r chi.Router, v *secrets.Vault) {
	configure := a.admin(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		id, rev := chi.URLParam(r, "id"), r.Header.Get("If-Match")
		enable := r.Method == http.MethodPut
		if enable {
			var in struct {
				Enabled bool `json:"enabled"`
			}
			if !bodyJSON(w, r, &in) || !in.Enabled {
				fail(w, 400, "Conferma l’abilitazione della gestione VM")
				return
			}
			var c pve.Config
			var sealed []byte
			err := a.db.QueryRowContext(ctx, "SELECT endpoint,ca_pem,token_id,(SELECT ciphertext FROM secrets WHERE id=pve_sources.secret_id) FROM pve_sources WHERE id=$1 AND revision=$2", id, rev).Scan(&c.Endpoint, &c.CA, &c.TokenID, &sealed)
			if errors.Is(err, sql.ErrNoRows) {
				fail(w, 409, "Ricarica l’origine PVE")
				return
			}
			if err != nil {
				unavailable(w)
				return
			}
			token, err := v.OpenPVE(pveBinding(id, c), sealed)
			if err != nil {
				fail(w, 409, "Aggiorna il token PVE")
				return
			}
			c.Token = string(token)
			clear(token)
			if err = pve.CheckPower(ctx, c, 0); err != nil {
				fail(w, 422, err.Error())
				return
			}
		}
		result, err := a.db.ExecContext(ctx, "UPDATE pve_sources SET power_enabled=$1,revision=$2 WHERE id=$3 AND revision=$4", enable, rand.Text(), id, rev)
		if err != nil {
			unavailable(w)
			return
		}
		if n, _ := result.RowsAffected(); n != 1 {
			fail(w, 409, "Origine PVE modificata. Ricarica l’elenco")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	r.Get("/pve/{id}/guests/{vmid}", a.guestDetail(v))
	r.Put("/pve/{id}/power", configure)
	r.Delete("/pve/{id}/power", configure)
	r.Post("/pve/{id}/power", a.admin(func(w http.ResponseWriter, r *http.Request) { a.pvePower(w, r, v) }))
}

type powerConfirmation struct {
	pve.Options
	Type       string    `json:"type"`
	HostID     int64     `json:"host_id"`
	ServiceIDs []int64   `json:"service_ids"`
	Action     string    `json:"action"`
	Name       string    `json:"name"`
	Node       string    `json:"node"`
	VMID       int       `json:"vmid"`
	Snapshot   time.Time `json:"checked_at"`
	Confirm    bool      `json:"confirm"`
}

func (in powerConfirmation) match(rows []pve.Resource) (pve.Resource, bool) {
	for _, vm := range rows {
		if (vm.Type == in.Type || in.Type == "" && vm.Type == "qemu") && vm.VMID == in.VMID && vm.Node == in.Node && vm.Name == in.Name && pve.Allowed(vm, in.Action) {
			return vm, true
		}
	}
	return pve.Resource{}, false
}

func (a api) pvePower(w http.ResponseWriter, r *http.Request, v *secrets.Vault) {
	var in powerConfirmation
	labels := map[string]string{"start": "Start", "shutdown": "Graceful shutdown", "reboot": "Restart", "maintenance": "Maintenance", "snapshot": "Create snapshot", "delete-snapshot": "Delete snapshot", "rollback": "Restore", "configure": "Configuration", "backup": "Backup"}
	if !bodyJSON(w, r, &in) || !in.Confirm || labels[in.Action] == "" || in.VMID <= 0 || in.Node == "" || in.Snapshot.IsZero() {
		fail(w, 400, "Conferma VM o comando non valido")
		return
	}
	ctx := r.Context()
	id, rev := chi.URLParam(r, "id"), r.Header.Get("If-Match")
	var c pve.Config
	var secret, raw []byte
	err := a.db.QueryRowContext(ctx, `SELECT name,endpoint,ca_pem,token_id,(SELECT ciphertext FROM secrets WHERE id=pve_sources.secret_id),resources FROM pve_sources
 WHERE id=$1 AND revision=$2 AND checked_at=$3 AND failure='' AND checked_at>=now()-interval '15 minutes' AND power_enabled`, id, rev, in.Snapshot).Scan(&c.Name, &c.Endpoint, &c.CA, &c.TokenID, &secret, &raw)
	var rows []pve.Resource
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		unavailable(w)
		return
	}
	const changed = "Check VM management, node and state. Sync and confirm again"
	if err != nil || json.Unmarshal(raw, &rows) != nil {
		fail(w, 409, changed)
		return
	}
	vm, ok := in.match(rows)
	if !ok {
		fail(w, 409, changed)
		return
	}
	token, err := v.OpenPVE(pveBinding(id, c), secret)
	if err != nil {
		fail(w, 409, "Aggiorna il token PVE")
		return
	}
	c.Token = string(token)
	clear(token)

	resource := fmt.Sprintf("PVE · %s · %s · %s · %s %d %s", labels[in.Action], c.Name, vm.Node, map[string]string{"lxc": "LXC", "qemu": "VM"}[vm.Type], vm.VMID, vm.Name)
	switch in.Action {
	case "snapshot", "delete-snapshot", "rollback":
		resource += " · " + in.SnapshotName
	case "backup":
		resource += " · " + in.Storage
	}
	var event int64
	err = a.db.QueryRowContext(ctx, `INSERT INTO pve_actions(actor_id,source_id,vmid,snapshot,resource)
 VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING RETURNING id`, ctx.Value(userKey{}), id, in.VMID, in.Snapshot, resource).Scan(&event)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 409, "Comando già richiesto. Verifica Attività e sincronizza")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	state, message := "blocked", changed
	if err := pve.CheckAction(ctx, c, vm, in.Action, in.Options); err != nil {
		message = err.Error()
	} else if fresh, err := pve.Read(ctx, c); err != nil {
		message = err.Error()
	} else if _, ok := in.match(fresh); ok {
		var current bool
		if a.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM pve_sources WHERE id=$1 AND revision=$2 AND checked_at=$3 AND power_enabled AND failure='')", id, rev, in.Snapshot).Scan(&current) == nil && current && ctx.Err() == nil {
			// Once dispatched, finish recording the task even if the browser closes.
			task, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
			if in.Action == "maintenance" {
				state, message = a.maintainGuest(task, v, c, id, rev, vm, event, in)
			} else {
				state, message = pve.Run(task, c, vm, in.Action, in.Options)
			}
			cancel()
		}
	}
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
	defer cancel()
	if _, err = a.db.ExecContext(finish, "UPDATE pve_actions SET state=$1,message=$2 WHERE id=$3", state, message, event); err != nil {
		fail(w, 503, "Esito non registrato. Controlla Proxmox prima di riprovare")
		return
	}
	_ = syncPVE(finish, a.db, v, id)
	if state != "completed" {
		fail(w, 422, message)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
