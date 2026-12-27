package server

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"pilot/internal/agents"
)

func (a api) updateAgent(w http.ResponseWriter, r *http.Request) {
	var in struct{ Repo string }
	if !bodyJSON(w, r, &in) || !agents.ValidUpstream(in.Repo) {
		fail(w, 400, "Repository GitHub non valido")
		return
	}
	// Pin the repository confirmed by the admin, even if the global setting
	// changes later. A single conditional write deduplicates concurrent clicks.
	var id string
	err := a.db.QueryRowContext(r.Context(), `WITH requested AS (
 UPDATE agents SET update_id=$2,update_status='queued',update_until=now()+interval '10 minutes',update_repo=$3
 WHERE id=$1 AND last_seen>now()-interval '30 seconds'
 AND 'agent.manual-update.v1'=ANY(capabilities)
 AND (update_status NOT IN ('queued','checking') OR update_until<=now())
 AND $3=`+agents.UpstreamSQL+`
 RETURNING id,host_id)
 INSERT INTO catalog_events(actor_id,message)
 SELECT $4,'Agent update on host '||host_id||' · '||$3 FROM requested RETURNING message`,
		chi.URLParam(r, "id"), rand.Text(), in.Repo, r.Context().Value(userKey{})).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 409, "Verifica che l’agent sia online e compatibile, il repository sia invariato e non ci siano aggiornamenti in corso.")
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	w.WriteHeader(http.StatusAccepted)
	w.Write([]byte(`{"status":"queued"}`))
}
