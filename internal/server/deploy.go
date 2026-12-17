package server

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/go-chi/chi/v5"
	"maps"
	"net/http"
	"pilot/internal/operations"
	"pilot/internal/projects"
	"pilot/internal/secrets"
	"reflect"
)

type releasePlan struct {
	injectionPlan
	Irreversible bool           `json:"irreversible"`
	Resources    []resourceStep `json:"resources"`
	HostID       int64          `json:"host_id"`
	Agent        string         `json:"agent"`
	Before       string         `json:"before"`
	Target       string         `json:"target"`
	Scope        string         `json:"scope"`
}

var stalePlan = errors.New("Il piano è scaduto o le dipendenze sono cambiate. Verifica di nuovo la release.")

func (a executor) review(ctx context.Context, c projects.Connector, i injectionPlan) (releasePlan, error) {
	p := releasePlan{injectionPlan: i, Scope: scopeOf(c), Target: c.Image + "@" + i.Digest}
	view, err := a.projectView(ctx, c)
	if err != nil {
		return p, stalePlan
	}
	if blockers := view["blockers"].([]string); len(blockers) > 0 {
		return p, errors.New(blockers[0])
	}
	grants := view["settings"].(projectSettings)
	if !grants.Allowed || c.Domain != "" && !grants.Resources || grants.Revision != i.Revision || !maps.Equal(i.Pins, view["pins"].(map[string]secrets.Pin)) {
		return p, stalePlan
	}
	p.Before = view["observed_image"].(string)
	policy, _ := json.Marshal(c.Policy)
	err = a.db.QueryRowContext(ctx, `SELECT h.id,a.id,b.irreversible FROM hosts h JOIN agents a ON a.host_id=h.id CROSS JOIN project_builds b WHERE h.hostname=$1 AND 'compose.deploy.v1'=ANY(a.capabilities)
 AND b.project=$2 AND origin=$3 AND repo_id=$4 AND run_id=$5 AND attempt=$6 AND sha=$7 AND digest=$8 AND policy=$9::jsonb AND b.status='verified'`, c.Host, c.Name, c.Origin, c.Repository.ID, i.Run, i.Attempt, i.SHA, i.Digest, policy).Scan(&p.HostID, &p.Agent, &p.Irreversible)
	if err != nil {
		return p, stalePlan
	}
	r, err := a.resources(ctx, c)
	p.Resources = r.steps
	return p, err
}
func (a executor) deployPlan(engine *operations.Engine) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			ID      string        `json:"id"`
			Release injectionPlan `json:"release"`
		}
		if !bodyJSON(w, r, &input) {
			fail(w, 400, "Piano non valido.")
			return
		}
		ctx := r.Context()
		c, err := a.project(ctx, chi.URLParam(r, "project"))
		if err != nil {
			fail(w, 404, "Progetto non disponibile.")
			return
		}
		user := ctx.Value(userKey{})
		if input.ID == "" {
			p, err := a.review(ctx, c, input.Release)
			if err != nil {
				fail(w, 409, err.Error())
				return
			}
			var id string
			data, _ := json.Marshal(p)
			err = a.db.QueryRowContext(ctx, `INSERT INTO deployments(id,project,scope,host_id,stack,owner_id,plan) VALUES(gen_random_uuid(),$1,$2,$3,$4,$5,$6) RETURNING id`, c.Name, p.Scope, p.HostID, c.Stack, user, data).Scan(&id)
			if err != nil {
				unavailable(w)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"id": id, "plan": p})
			return
		}
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			unavailable(w)
			return
		}
		defer tx.Rollback()
		var raw []byte
		if !reviewAllowed(ctx, tx, input.ID) {
			fail(w, 403, "Delega revocata")
			return
		}
		var saved releasePlan
		err = tx.QueryRowContext(ctx, `SELECT plan FROM deployments WHERE id=$1 AND project=$2 AND owner_id=$3 AND state='planned' AND created_at>now()-interval '5 minutes' FOR UPDATE`, input.ID, c.Name, user).Scan(&raw)
		if err != nil || json.Unmarshal(raw, &saved) != nil {
			fail(w, 409, stalePlan.Error())
			return
		}
		fresh, err := a.review(ctx, c, saved.injectionPlan)
		if err != nil || !reflect.DeepEqual(fresh, saved) {
			fail(w, 409, stalePlan.Error())
			return
		}
		if err = engine.QueueDeployment(ctx, tx, input.ID); err != nil || tx.Commit() != nil {
			fail(w, 409, "Destinazione occupata o coda non disponibile.")
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"state": "queued"})
	}
}
