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
	PublishedPorts map[string]int    `json:"published_ports,omitempty"`
	Digests        map[string]string `json:"digests,omitempty"`
	injectionPlan
	Irreversible bool           `json:"irreversible"`
	Resources    []resourceStep `json:"resources"`
	HostID       int64          `json:"host_id"`
	Agent        string         `json:"agent"`
	Before       string         `json:"before"`
	Target       string         `json:"target"`
	Scope        string         `json:"scope"`
}

var stalePlan = errors.New("The plan expired or dependencies changed. Verify the release again.")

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
	var pins []byte
	capability := c.DeployCapability()
	err = a.db.QueryRowContext(ctx, `SELECT h.id,a.id,b.irreversible,b.digests FROM hosts h JOIN agents a ON a.host_id=h.id CROSS JOIN project_builds b WHERE h.hostname=$1 AND $10=ANY(a.capabilities)
 AND b.project=$2 AND origin=$3 AND repo_id=$4 AND run_id=$5 AND attempt=$6 AND sha=$7 AND digest=$8 AND policy=$9::jsonb AND b.status='verified'`, c.Host, c.Name, c.Origin, c.Repository.ID, i.Run, i.Attempt, i.SHA, i.Digest, policy, capability).Scan(&p.HostID, &p.Agent, &p.Irreversible, &pins)
	if c.Imported {
		if json.Unmarshal(pins, &p.Digests) != nil || p.Digests[c.Service] != i.Digest || c.StackCompose(p.Digests) == "" {
			return p, stalePlan
		}
		if len(c.Services) > 1 {
			targets := map[string]string{}
			for name, s := range c.Services {
				targets[name] = s.Image + "@" + p.Digests[name]
			}
			raw, _ := json.Marshal(targets)
			p.Target = string(raw)
		}
	}
	if err != nil {
		return p, stalePlan
	}
	p.PublishedPorts, err = c.PublishedPorts(grants.Values)
	if err != nil {
		return p, err
	}
	c.Policy = c.WithPublishedPorts(p.PublishedPorts)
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
		status, message := a.queueRelease(ctx, engine, c, user.(int64), input.ID)
		if status != 200 {
			fail(w, status, message)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"state": "queued"})
	}
}

func (a executor) queueRelease(ctx context.Context, engine *operations.Engine, c projects.Connector, user int64, id string) (int, string) {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return 503, "Database non disponibile"
	}
	defer tx.Rollback()
	var raw []byte
	if !reviewAllowed(ctx, tx, id) {
		return 403, "Delega revocata"
	}
	var saved releasePlan
	err = tx.QueryRowContext(ctx, `SELECT plan FROM deployments WHERE id=$1 AND project=$2 AND owner_id=$3 AND state='planned' AND created_at>now()-interval '5 minutes' FOR UPDATE`, id, c.Name, user).Scan(&raw)
	if err != nil || json.Unmarshal(raw, &saved) != nil {
		return 409, stalePlan.Error()
	}
	fresh, err := a.review(ctx, c, saved.injectionPlan)
	if err != nil || !reflect.DeepEqual(fresh, saved) {
		return 409, stalePlan.Error()
	}
	if err = engine.QueueDeployment(ctx, tx, id); err != nil || tx.Commit() != nil {
		return 409, "Destinazione occupata o coda non disponibile."
	}
	return 200, ""
}
