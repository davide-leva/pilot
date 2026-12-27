package operations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"time"

	"github.com/riverqueue/river"
	pb "pilot/api/proto"
	"pilot/internal/inventory"
)

type Target struct {
	Service   string `json:"service,omitempty"`
	Container string `json:"container,omitempty"`
	Stack     string `json:"stack,omitempty"`
}
type dockerPlan struct {
	Target
	Update *inventory.UpdatePlan `json:"update,omitempty"`
	Steps  []inventory.Step      `json:"steps"`
}

func containers(ctx context.Context, tx *sql.Tx, host int64) ([]inventory.Container, time.Time, error) {
	var data []byte
	var collected time.Time
	err := tx.QueryRowContext(ctx, `SELECT d.containers,d.collected_at FROM docker_environments d JOIN agents a ON a.host_id=d.host_id
 WHERE d.host_id=$1 AND d.local_id='local' AND d.available AND d.collected_at>now()-interval '30 seconds'
 AND 'docker.control.v1'=ANY(a.capabilities)`, host).Scan(&data, &collected)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, collected, ErrDocker
	}
	if err != nil {
		return nil, collected, err
	}
	var rows []inventory.Container
	if json.Unmarshal(data, &rows) != nil || rows == nil {
		return nil, collected, ErrDocker
	}
	return rows, collected, nil
}

var ErrDocker = errors.New("Docker non disponibile, inventario obsoleto o agent da aggiornare")

func (target Target) serviceValid(ctx context.Context, tx *sql.Tx, host int64, action string) bool {
	if target.Service == "" {
		return true
	}
	if action != "docker.start" || target.Container == "" {
		return false
	}
	var ok bool
	return tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM service_targets t JOIN services s USING(id)
 JOIN docker_environments d ON d.id=t.docker_env_id
 WHERE t.id::text=$1 AND t.host_id=$2 AND t.resolved_id=$3 AND d.local_id='local'
 AND t.container_state IN ('created','exited') AND coalesce(s.maintenance_until<=now(),true))`, target.Service, host, target.Container).Scan(&ok) == nil && ok
}
func dockerBaseline(ctx context.Context, tx *sql.Tx, host int64, action string, target Target, base []byte) ([]byte, error) {
	if !target.serviceValid(ctx, tx, host, action) {
		return nil, ErrDocker
	}
	rows, _, err := containers(ctx, tx, host)
	if err != nil {
		return nil, err
	}
	steps, err := inventory.Steps(rows, action, target.Container, target.Stack)
	if err != nil {
		return nil, err
	}
	d := dockerPlan{Target: target, Steps: steps}
	if action == inventory.UpdateAction {
		var enabled bool
		if err = tx.QueryRowContext(ctx, `SELECT 'docker.update.v1'=ANY(a.capabilities) AND scan_requested=scan_completed FROM agents a JOIN docker_environments d USING(host_id) WHERE host_id=$1 AND local_id='local'`, host).Scan(&enabled); err != nil {
			return nil, err
		}
		if !enabled {
			return nil, ErrDocker
		}
		d.Update, err = inventory.PlanUpdate(rows, target.Container)
		if err != nil {
			return nil, err
		}
		d.Steps = steps[:1]
	}
	plan, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	var data []byte
	err = tx.QueryRowContext(ctx, `SELECT jsonb_set($1::jsonb,'{docker}',$2::jsonb)`, base, plan).Scan(&data)
	return data, err
}

// River owns the lifecycle, but the authenticated agent pulls each step.
// A lost receipt must never cause a restart to be replayed.
func (e *Engine) runDocker(ctx context.Context, id string, job int64) error {
	var state string
	err := e.db.QueryRowContext(ctx, `UPDATE operations SET state='running',attempt=1,progress=15,message='Waiting for the agent'
 WHERE id=$1 AND job_id=$2 AND state='queued' RETURNING state`, id, job).Scan(&state)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = e.db.ExecContext(ctx, `UPDATE operations SET state='failed',results=CASE WHEN dispatched_at IS NOT NULL THEN results||'["unknown"]'::jsonb ELSE results END,message='Timed out. Check container status before retrying.'
 WHERE id=$1 AND job_id=$2 AND state='running' AND (dispatched_at<now()-CASE WHEN action='docker.update' THEN interval '6 minutes' ELSE interval '45 seconds' END
 OR (dispatched_at IS NULL AND confirmed_at<now()-interval '45 seconds'))`, id, job)
	if err != nil {
		return err
	}
	if err = e.db.QueryRowContext(ctx, "SELECT state FROM operations WHERE id=$1 AND job_id=$2", id, job).Scan(&state); err != nil {
		return err
	}
	if state == "running" {
		return river.JobSnooze(3 * time.Second)
	}
	return nil
}

// Exchange is called only after persisting a fresh snapshot from this agent.
func Exchange(ctx context.Context, db *sql.DB, host int64, agent string, result *pb.DockerResult) (*pb.DockerCommand, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var id, action, origin string
	var user int64
	var data []byte
	var pos int
	var sent, stopSample sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT id,action,owner_id,baseline->'docker',jsonb_array_length(results),dispatched_at,proposed_by,stop_receipt_sample
 FROM operations WHERE host_id=$1 AND baseline->>'agent'=$2 AND state='running' AND baseline ? 'docker' FOR UPDATE`, host, agent).Scan(&id, &action, &user, &data, &pos, &sent, &origin, &stopSample)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var plan dockerPlan
	if json.Unmarshal(data, &plan) != nil || pos >= len(plan.Steps) {
		return nil, ErrConflict
	}
	step := plan.Steps[pos]
	fail := func(msg string) (*pb.DockerCommand, error) {
		_, err := tx.ExecContext(ctx, `UPDATE operations SET state='failed',message=$2,results=results||'["failed"]'::jsonb WHERE id=$1`, id, step.Name+" · "+msg)
		if err != nil {
			return nil, err
		}
		return nil, tx.Commit()
	}
	if err = allowed(ctx, tx, user); errors.Is(err, ErrForbidden) {
		return fail("Authorization revoked")
	} else if err != nil {
		return nil, err
	}
	rows, collected, err := containers(ctx, tx, host)
	if errors.Is(err, ErrDocker) {
		return fail("Docker inventory unavailable")
	} else if err != nil {
		return nil, err
	}
	if !sent.Valid && origin == "autonomous" && (!recoveryValid(ctx, tx, id, host, plan.Container) || len(plan.Steps) != 1) {
		return fail("Rule suspended, issue resolved or target changed")
	}
	if !sent.Valid && !plan.Target.serviceValid(ctx, tx, host, action) {
		return fail("Service under maintenance or target changed")
	}
	if !sent.Valid && action == inventory.UpdateAction {
		current, err := inventory.PlanUpdate(rows, step.ID)
		if err != nil || !reflect.DeepEqual(current, plan.Update) {
			return fail("Image or dependencies changed")
		}
	} else if !sent.Valid {
		reviewed, err := inventory.Steps(rows, action, plan.Container, plan.Stack)
		if err != nil || !slices.Equal(reviewed, plan.Steps) {
			return fail("Plan changed before execution")
		}
	}
	if sent.Valid {
		confirmedStop := action == "docker.stop" && stopSample.Valid
		if confirmedStop {
			if !collected.After(stopSample.Time) {
				return nil, nil
			}
		} else if result == nil || result.Operation != id || result.Id != step.ID {
			return nil, nil
		}
		verified := inventory.Verified(action, step, rows)
		if action == inventory.UpdateAction {
			verified = plan.Update != nil && plan.Update.Verified(rows, result)
			if !result.Success {
				switch result.FailureStage {
				case "pull":
					return fail("Download or digest unverified")
				case "network":
					return fail("Network or VPN unverified. Check dependent containers before restarting them.")
				case "recreate":
					return fail("Recreation incomplete. Check containers and stopped copies.")
				default:
					return fail("Preflight check failed. Check configuration and image.")
				}
			}
		}
		if !confirmedStop && !result.Success {
			return fail("The agent did not confirm the command. Check the container.")
		}
		outcome, message := "completed", "State verified"
		if action == "docker.stop" {
			// Docker can acknowledge stop before --rm has finished. The first
			// list may still contain the ID even if inspect already returned 404.
			index := slices.IndexFunc(rows, func(c inventory.Container) bool { return c.ID == step.ID })
			switch {
			case index < 0:
				outcome, message = "removed", "Stop and removal verified"
			case !confirmedStop:
				_, err = tx.ExecContext(ctx, `UPDATE operations SET stop_receipt_sample=$2,message=$3 WHERE id=$1`,
					id, collected, step.Name+" · Stop confirmed by the agent. Checking inventory.")
				if err != nil {
					return nil, err
				}
				return nil, tx.Commit()
			case verified:
				message = "Stop verified"
			case rows[index].State == "removing" || rows[index].Detail == nil:
				// Keep the original dispatch deadline while removal is in progress.
				return nil, nil
			default:
				return fail("Stop unverified. Check the container status.")
			}
		} else if !verified {
			return fail("Result unverified. Check the container.")
		}
		pos++
		done := pos == len(plan.Steps)
		_, err = tx.ExecContext(ctx, `UPDATE operations SET results=results||jsonb_build_array($5::text),dispatched_at=NULL,stop_receipt_sample=NULL,
  progress=$2,message=$3,state=CASE WHEN $4 THEN 'completed' ELSE 'running' END,
  verified_at=CASE WHEN $4 THEN now() END WHERE id=$1`, id, 15+85*pos/len(plan.Steps), step.Name+" · "+message, done, outcome)
		if err != nil {
			return nil, err
		}
		if done {
			return nil, tx.Commit()
		}
		step = plan.Steps[pos]
	}
	current, err := inventory.Steps(rows, action, step.ID, "")
	if err != nil || current[0] != step {
		return fail("State or dependencies changed")
	}
	_, err = tx.ExecContext(ctx, `UPDATE operations SET dispatched_at=now(),message=$2 WHERE id=$1`, id, step.Name+" · Sending to the agent")
	if err != nil {
		return nil, err
	}
	if action == "docker.restart" || action == inventory.UpdateAction || action == "docker.stop" {
		ids := []string{step.ID}
		if plan.Update != nil {
			for _, dep := range plan.Update.Dependents {
				ids = append(ids, dep.ID)
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO maintenance_jobs(service_id,job,reason,deadline)
            SELECT t.id,$1,$2,now()+interval '8 minutes' FROM service_targets t
            JOIN docker_environments d ON d.id=t.docker_env_id
            WHERE t.host_id=$3 AND d.local_id='local' AND t.resolved_id=ANY($4::text[])
            ON CONFLICT(service_id,job) DO UPDATE SET deadline=excluded.deadline`, id, action, host, ids)
		if err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	var update []byte
	if plan.Update != nil {
		update, _ = json.Marshal(plan.Update)
	}
	return &pb.DockerCommand{UpdatePlan: update, Operation: id, Action: action, Id: step.ID, Started: step.Started, Mode: step.Mode, Owner: step.Owner, Expires: time.Now().Add(15 * time.Second).Unix()}, nil
}
