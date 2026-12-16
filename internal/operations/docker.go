package operations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/riverqueue/river"
	pb "pilot/api/proto"
	"pilot/internal/inventory"
)

type Target struct {
	Container string `json:"container,omitempty"`
	Stack     string `json:"stack,omitempty"`
}
type dockerPlan struct {
	Target
	Steps []inventory.Step `json:"steps"`
}

func containers(ctx context.Context, tx *sql.Tx, host int64) ([]inventory.Container, error) {
	var data []byte
	err := tx.QueryRowContext(ctx, `SELECT d.containers FROM docker_environments d JOIN agents a ON a.host_id=d.host_id
 WHERE d.host_id=$1 AND d.local_id='local' AND d.available AND d.collected_at>now()-interval '30 seconds'
 AND 'docker.control.v1'=ANY(a.capabilities)`, host).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDocker
	}
	if err != nil {
		return nil, err
	}
	var rows []inventory.Container
	if json.Unmarshal(data, &rows) != nil {
		return nil, ErrDocker
	}
	return rows, nil
}

var ErrDocker = errors.New("Docker non disponibile, inventario obsoleto o agent da aggiornare")

func dockerBaseline(ctx context.Context, tx *sql.Tx, host int64, action string, target Target, base []byte) ([]byte, error) {
	rows, err := containers(ctx, tx, host)
	if err != nil {
		return nil, err
	}
	steps, err := inventory.Steps(rows, action, target.Container, target.Stack)
	if err != nil {
		return nil, err
	}
	plan, err := json.Marshal(dockerPlan{target, steps})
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
	err := e.db.QueryRowContext(ctx, `UPDATE operations SET state='running',attempt=1,progress=15,message='In attesa dell’agent'
 WHERE id=$1 AND job_id=$2 AND state='queued' RETURNING state`, id, job).Scan(&state)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	_, err = e.db.ExecContext(ctx, `UPDATE operations SET state='failed',results=CASE WHEN dispatched_at IS NOT NULL THEN results||'["unknown"]'::jsonb ELSE results END,message='Tempo scaduto. Verifica lo stato dei container prima di riprovare.'
 WHERE id=$1 AND job_id=$2 AND state='running' AND (dispatched_at<now()-interval '45 seconds'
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
	var id, action string
	var user int64
	var data []byte
	var pos int
	var sent sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT id,action,owner_id,baseline->'docker',jsonb_array_length(results),dispatched_at
 FROM operations WHERE host_id=$1 AND baseline->>'agent'=$2 AND state='running' AND baseline ? 'docker' FOR UPDATE`, host, agent).Scan(&id, &action, &user, &data, &pos, &sent)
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
		return fail("Autorizzazione revocata")
	} else if err != nil {
		return nil, err
	}
	rows, err := containers(ctx, tx, host)
	if errors.Is(err, ErrDocker) {
		return fail("Inventario Docker non disponibile")
	} else if err != nil {
		return nil, err
	}
	if !sent.Valid {
		reviewed, err := inventory.Steps(rows, action, plan.Container, plan.Stack)
		if err != nil || !slices.Equal(reviewed, plan.Steps) {
			return fail("Piano cambiato prima dell’esecuzione")
		}
	}
	if sent.Valid {
		if result == nil || result.Operation != id || result.Id != step.ID {
			return nil, nil
		}
		if !result.Success || !inventory.Verified(action, step, rows) {
			return fail("Esito non verificato. Controlla il container.")
		}
		pos++
		done := pos == len(plan.Steps)
		_, err = tx.ExecContext(ctx, `UPDATE operations SET results=results||'["completed"]'::jsonb,dispatched_at=NULL,
  progress=$2,message=$3,state=CASE WHEN $4 THEN 'completed' ELSE 'running' END,
  verified_at=CASE WHEN $4 THEN now() END WHERE id=$1`, id, 15+85*pos/len(plan.Steps), step.Name+" · Stato verificato", done)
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
		return fail("Stato o dipendenze cambiati")
	}
	_, err = tx.ExecContext(ctx, `UPDATE operations SET dispatched_at=now(),message=$2 WHERE id=$1`, id, step.Name+" · Invio all’agent")
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &pb.DockerCommand{Operation: id, Action: action, Id: step.ID, Started: step.Started, Mode: step.Mode, Owner: step.Owner, Expires: time.Now().Add(15 * time.Second).Unix()}, nil
}
