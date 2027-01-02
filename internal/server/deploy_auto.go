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

const superseded = "A newer verified build superseded this release."

func (x executor) newer(ctx context.Context, c projects.Connector, i injectionPlan) (bool, error) {
	policy, _ := json.Marshal(c.Policy)
	var newer bool
	err := x.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM project_builds WHERE project=$1 AND origin=$2 AND repo_id=$3 AND (policy=$4::jsonb OR auto_scope=$7) AND status='verified' AND (run_id,attempt)>($5,$6))`, c.Name, c.Origin, c.Repository.ID, policy, i.Run, i.Attempt, scopeOf(c)).Scan(&newer)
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
	var candidateJSON []byte
	err = tx.QueryRowContext(ctx, `SELECT b.project,b.auto_scope,b.origin,b.repo_id,b.run_id,b.attempt,b.sha,b.digest,b.auto_revision,h.id,b.policy->>'Stack',b.policy
 FROM project_builds b JOIN hosts h ON h.hostname=b.policy->>'Host' JOIN agents a ON a.host_id=h.id
 WHERE b.auto_revision IS NOT NULL AND b.status='verified'
 AND NOT EXISTS(SELECT FROM deployments WHERE host_id=h.id AND state IN ('queued','running'))
 AND NOT EXISTS(SELECT FROM operations WHERE host_id=h.id AND state IN ('queued','running','retrying','verified'))
 ORDER BY b.received_at LIMIT 1 FOR UPDATE OF b SKIP LOCKED`).Scan(&name, &scope, &origin, &repo, &i.Run, &i.Attempt, &i.SHA, &i.Digest, &i.Revision, &host, &stack, &candidateJSON)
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
		case grants.Allowed && grants.Automatic && grants.Revision == i.Revision:
			var candidate projects.Policy
			if err = json.Unmarshal(candidateJSON, &candidate); err != nil {
				return err
			}
			next := c
			next.Policy = candidate
			if scopeOf(next) != scope {
				if !candidate.Follows(c.Policy) || origin != c.Origin || repo != c.Repository.ID {
					break
				}
				return activateBuild(ctx, tx, c, next, i)
			}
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

// Activate a verified snapshot only once the host is idle. Leave the delivery
// pending for the normal planner, which reads the committed config and pins.
func activateBuild(ctx context.Context, tx *sql.Tx, old, next projects.Connector, i injectionPlan) error {
	before, after := scopeOf(old), scopeOf(next)
	var raw []byte
	var cfg projects.Configuration
	if err := tx.QueryRowContext(ctx, "SELECT config FROM project_configs WHERE name=$1 FOR UPDATE SKIP LOCKED", old.Name).Scan(&raw); err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return err
	}
	current := projects.Connector{Policy: cfg.Policy, Repository: projects.Repository{ID: cfg.RepoID, Name: cfg.Repo}, Origin: cfg.Origin}
	if scopeOf(current) != before || !next.Policy.Follows(current.Policy) {
		return sql.ErrNoRows
	}
	// A newer signed delivery may have landed while waiting for the row.
	var newer bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM project_builds WHERE project=$1 AND auto_scope=$2 AND status='verified' AND (run_id,attempt)>($3,$4))`, old.Name, before, i.Run, i.Attempt).Scan(&newer); err != nil {
		return err
	}
	if newer {
		return sql.ErrNoRows
	}
	var resources bool
	var values []byte
	err := tx.QueryRowContext(ctx, `UPDATE project_settings SET automatic=false,allowed=false,revision=revision+1
 WHERE scope=$1 AND revision=$2 AND allowed AND automatic RETURNING resources,variable_values`, before, i.Revision).Scan(&resources, &values)
	if err != nil {
		return err
	}
	var revision int64
	err = tx.QueryRowContext(ctx, `INSERT INTO project_settings(scope,project,allowed,automatic,resources,revision,variable_values) VALUES($1,$2,true,true,$3,$4,$5)
 ON CONFLICT(scope) DO UPDATE SET project=excluded.project,allowed=true,automatic=true,resources=excluded.resources,variable_values=excluded.variable_values,
 revision=greatest(project_settings.revision+1,excluded.revision) RETURNING revision`, after, old.Name, resources, i.Revision+1, values).Scan(&revision)
	if err != nil {
		return err
	}
	// Never revive mappings from a past version of this stack.
	if _, err = tx.ExecContext(ctx, "DELETE FROM project_secrets WHERE scope=$1", after); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE project_secrets SET scope=$2 WHERE scope=$1", before, after); err != nil {
		return err
	}
	cfg.Policy = next.Policy
	raw, err = json.Marshal(cfg)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE project_configs SET config=$2 WHERE name=$1", old.Name, raw); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE project_builds SET auto_scope=$1,auto_revision=$2 WHERE project=$3 AND origin=$4 AND repo_id=$5 AND run_id=$6 AND attempt=$7`, after, revision, old.Name, old.Origin, old.Repository.ID, i.Run, i.Attempt); err != nil {
		return err
	}
	return tx.Commit()
}
