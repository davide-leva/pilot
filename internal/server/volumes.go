package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"net/http"
	pb "pilot/api/proto"
	"pilot/internal/agents"
	"pilot/internal/inventory"
	"strconv"
	"time"
)

func (a api) volumeRoutes(r chi.Router, hub *agents.Hub) {
	const path = "/docker-envs/{id}/volumes"
	r.Get(path, a.authorized(func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil || id < 1 {
			fail(w, 400, "Host non valido")
			return
		}
		var raw []byte
		if a.db.QueryRowContext(r.Context(), `SELECT coalesce(json_agg(json_build_object('id', c->>'id','name',c->'names'->>0,'state',c->>'state','mounts',c#>'{inspection,Mounts}')), '[]') FROM docker_environments d, jsonb_array_elements(d.containers) c WHERE d.id=$1`, id).Scan(&raw) != nil {
			unavailable(w)
			return
		}
		w.Write(raw)
	}))
	if hub == nil {
		return
	}
	r.Post(path, a.admin(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Action, Name, Created, Confirm string }
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil || id < 1 || !bodyJSON(w, r, &in) {
			fail(w, 400, "Richiesta non valida")
			return
		}
		if in.Action != "list" && ((in.Action != "create" && in.Action != "delete") || !inventory.VolumeName.MatchString(in.Name) || in.Confirm != in.Name || in.Action == "delete" && in.Created == "") {
			fail(w, 400, "Verifica nome e conferma")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer cancel()
		var agent, host string
		if a.db.QueryRowContext(ctx, `SELECT a.id,h.hostname FROM docker_environments d JOIN hosts h ON h.id=d.host_id JOIN agents a ON a.host_id=d.host_id WHERE d.id=$1 AND d.local_id='local' AND d.available AND a.last_seen>now()-interval '30 seconds' AND 'docker.volumes.v1'=ANY(a.capabilities)`, id).Scan(&agent, &host) != nil {
			fail(w, 409, "Agent da aggiornare o non raggiungibile")
			return
		}
		audit := func(msg string) error {
			_, err := a.db.ExecContext(ctx, "INSERT INTO catalog_events(actor_id,message) VALUES($1,$2)", ctx.Value(userKey{}), msg+" · "+in.Name+" · "+host)
			return err
		}
		if in.Action != "list" && audit(map[string]string{"create": "Volume creation requested", "delete": "Volume deletion requested"}[in.Action]) != nil {
			unavailable(w)
			return
		}
		result, err := hub.Volume(ctx, agent, &pb.VolumeCommand{Id: rand.Text(), Action: in.Action, Name: in.Name, Created: in.Created, Expires: time.Now().Unix() + 25})
		if err == agents.ErrVolumeBusy {
			fail(w, 409, "Agent occupato, riprova")
			return
		}
		if err != nil {
			fail(w, 504, "Esito sconosciuto. Aggiorna i volumi prima di riprovare.")
			return
		}
		if result.Error != "" {
			msg := map[string]string{"exists": "Volume già presente", "changed": "Volume cambiato o protetto", "in_use": "Volume in uso", "uncertain": "Esito sconosciuto. Aggiorna i volumi.", "limit": "Troppi volumi", "busy": "Agent occupato"}[result.Error]
			if msg == "" {
				msg = "Operazione Docker non disponibile"
			}
			fail(w, 409, msg)
			return
		}
		if in.Action != "list" {
			audit(map[string]string{"create": "Volume created", "delete": "Volume deleted"}[in.Action])
		}
		rows := make([]map[string]any, 0, len(result.Volumes))
		for _, v := range result.Volumes {
			rows = append(rows, map[string]any{"name": v.Name, "driver": v.Driver, "created": v.Created, "size": v.Size, "references": v.References, "removable": v.Removable})
		}
		json.NewEncoder(w).Encode(rows)
	}))
}
