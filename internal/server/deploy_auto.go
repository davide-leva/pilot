package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"time"

	"pilot/internal/operations"
	"pilot/internal/projects"
)

const superseded = "Una build verificata più recente ha superato questa release."

func (x executor) newer(ctx context.Context, c projects.Connector, i injectionPlan) (bool, error) {
	policy, _ := json.Marshal(c.Policy)
	var newer bool
	err := x.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM project_builds WHERE project=$1 AND origin=$2 AND repo_id=$3 AND policy=$4::jsonb AND status='verified' AND (run_id,attempt)>($5,$6))`, c.Name, c.Origin, c.Repository.ID, policy, i.Run, i.Attempt).Scan(&newer)
	return newer, err
}

// Capture consent at the first verified delivery, never on a redelivery.
// Keep the intent durable while its host is busy. Locking the source row
// prevents two servers from consuming the same build.
func (x executor) automatic(ctx context.Context, e *operations.Engine) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		step, cancel := context.WithTimeout(ctx, 25*time.Second)
		err := x.schedule(step, e)
		cancel()
		if err != nil && !errors.Is(err, operations.ErrBusy) && !errors.Is(err, sql.ErrNoRows) {
			log.Print("Deploy automatico in attesa di una nuova verifica")
		}
	}
}
func (x executor) schedule(ctx context.Context, e *operations.Engine) error {
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var name, scope, origin, stack string
	var repo, host int64
	var i injectionPlan
	err = tx.QueryRowContext(ctx, `SELECT b.project,b.auto_scope,b.origin,b.repo_id,b.run_id,b.attempt,b.sha,b.digest,b.auto_revision,h.id,b.policy->>'Stack'
 FROM project_builds b JOIN hosts h ON h.hostname=b.policy->>'Host'
 WHERE b.auto_revision IS NOT NULL AND b.status='verified'
 AND NOT EXISTS(SELECT FROM deployments WHERE host_id=h.id AND state IN ('queued','running'))
 AND NOT EXISTS(SELECT FROM operations WHERE host_id=h.id AND state IN ('queued','running','retrying','verified'))
 ORDER BY b.received_at LIMIT 1 FOR UPDATE OF b SKIP LOCKED`).Scan(&name, &scope, &origin, &repo, &i.Run, &i.Attempt, &i.SHA, &i.Digest, &i.Revision, &host, &stack)
	if err != nil {
		return err
	}
	state, message := "blocked", stalePlan.Error()
	p := releasePlan{injectionPlan: i, Scope: scope, HostID: host}
	c, err := x.project(ctx, name)
	if err == nil && scopeOf(c) == scope {
		newer, err := x.newer(ctx, c, i)
		if err != nil {
			return err
		}
		grants, err := settings(ctx, tx, c)
		if err != nil {
			return err
		}
		switch {
		case newer:
			state, message = "superseded", superseded
		case grants.Automatic && grants.Revision == i.Revision:
			choices, err := sources(ctx, tx, c)
			if err != nil {
				return err
			}
			i.Pins, err = projectPins(ctx, tx, c, choices)
			if err != nil {
				return err
			}
			fresh, err := x.review(ctx, c, i)
			if err == nil && fresh.HostID == host {
				p = fresh
				state, message = "planned", ""
			} else if err != nil {
				message = err.Error()
			}
		}
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	var id string
	err = tx.QueryRowContext(ctx, `INSERT INTO deployments(id,project,scope,host_id,stack,plan,state,message,confirmed_at,finished_at) VALUES(gen_random_uuid(),$1,$2,$3,$4,$5,$6,$7,now(),CASE WHEN $6='planned' THEN NULL ELSE now() END) RETURNING id`, name, scope, host, stack, data, state, message).Scan(&id)
	if err != nil {
		return err
	}
	if state == "planned" {
		if err = e.QueueDeployment(ctx, tx, id); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE project_builds SET auto_revision=NULL WHERE project=$1 AND origin=$2 AND repo_id=$3 AND run_id=$4 AND attempt=$5`, name, origin, repo, i.Run, i.Attempt)
	if err != nil {
		return err
	}
	return tx.Commit()
}
