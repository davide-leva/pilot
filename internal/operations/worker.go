package operations

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"time"

	"github.com/riverqueue/river"
)

type worker struct {
	river.WorkerDefaults[Args]
	engine *Engine
}

func (w *worker) Work(ctx context.Context, job *river.Job[Args]) error {
	var docker bool
	if err := w.engine.db.QueryRowContext(ctx, "SELECT baseline ? 'docker' FROM operations WHERE id=$1 AND job_id=$2", job.Args.ID, job.ID).Scan(&docker); err != nil {
		return err
	}
	if docker {
		return w.engine.runDocker(ctx, job.Args.ID, job.ID)
	}
	return w.run(ctx, job, 25*time.Second)
}
func (w *worker) run(ctx context.Context, job *river.Job[Args], timeout time.Duration) error {
	id := job.Args.ID
	// Wait for a new observation, with enough time left to record a timeout.
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		done, err := w.engine.verify(ctx, id, job.ID, job.Attempt)
		if err != nil {
			return err
		}
		if done {
			return w.engine.finish(ctx, id)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		case <-deadline.C:
			state := "retrying"
			if job.Attempt >= job.MaxAttempts {
				state = "failed"
			}
			_, err = w.engine.db.ExecContext(ctx, `UPDATE operations SET state=$2,message='Tempo scaduto in attesa di un nuovo campione' WHERE id=$1 AND state='running'`, id, state)
			if err != nil {
				return err
			}
			return errors.New("inventory observation timed out")
		}
	}
}

// Each step locks the same row as cancellation. A receipt survives a crash
// between observation and completion, so redelivery never repeats the effect.
func (e *Engine) verify(ctx context.Context, id string, jobID int64, attempt int) (bool, error) {
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var state, action string
	var host, user int64
	var base []byte
	var confirmed time.Time
	err = tx.QueryRowContext(ctx, `SELECT state,host_id,owner_id,baseline,confirmed_at,action
 FROM operations WHERE id=$1 AND job_id=$2 FOR UPDATE`, id, jobID).Scan(&state, &host, &user, &base, &confirmed, &action)
	if err != nil {
		return false, err
	}
	switch state {
	case "queued", "running", "retrying":
	default:
		return true, nil
	}
	if err = allowed(ctx, tx, user); err != nil && !errors.Is(err, ErrForbidden) {
		return false, err
	}
	if err != nil || action != CheckHost {
		_, err = tx.ExecContext(ctx, "UPDATE operations SET state='failed',message='Autorizzazione revocata' WHERE id=$1", id)
		if err != nil {
			return false, err
		}
		return true, tx.Commit()
	}
	_, err = tx.ExecContext(ctx, `UPDATE operations SET state='running',attempt=$2,progress=40,message='In attesa di un nuovo campione dell’agent'
 WHERE id=$1 AND (state!='running' OR attempt!=$2)`, id, attempt)
	if err != nil {
		return false, err
	}
	var current []byte
	var received time.Time
	err = tx.QueryRowContext(ctx, baselineSQL, host).Scan(&current, &received)
	if errors.Is(err, sql.ErrNoRows) {
		return false, tx.Commit()
	}
	if err != nil {
		return false, err
	}
	if string(current) != string(base) {
		_, err = tx.ExecContext(ctx, "UPDATE operations SET state='obsolete',message='Inventario cambiato durante la verifica' WHERE id=$1", id)
	} else if !received.After(confirmed) {
		return false, tx.Commit()
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE operations SET state='verified',verified_at=$2,progress=90,message='Nuovo campione verificato' WHERE id=$1`, id, received)
	}
	if err != nil {
		return false, err
	}
	return true, tx.Commit()
}
func (e *Engine) finish(ctx context.Context, id string) error {
	_, err := e.db.ExecContext(ctx, `UPDATE operations SET state='completed',progress=100,message='Inventario confermato dall’agent' WHERE id=$1 AND state='verified' AND verified_at IS NOT NULL`, id)
	return err
}
func (e *Engine) reconcile(ctx context.Context) {
	for _, query := range []string{
		`DELETE FROM deployments WHERE state='planned' AND created_at<now()-interval '5 minutes'`,
		`UPDATE deployments d SET state='manual',finished_at=now(),message='Job interrotto. Verifica lo stato dello stack.' FROM river_job j WHERE j.id=d.job_id AND j.state IN ('discarded','cancelled','completed') AND d.state IN ('running','queued')`,
		`UPDATE operations SET state='expired',message='Piano scaduto' WHERE state='planned' AND expires_at<=now()`,
		`UPDATE operations SET state='completed',progress=100,message='Verifica recuperata' WHERE state='verified' AND verified_at IS NOT NULL`,
		`UPDATE operations o SET state='failed',message='Tentativi esauriti o job interrotto' FROM river_job j WHERE j.id=o.job_id AND j.state IN ('discarded','cancelled','completed') AND o.state IN ('running','queued','retrying')`,
	} {
		if _, err := e.db.ExecContext(ctx, query); err != nil && ctx.Err() == nil {
			log.Printf("Riconciliazione operazioni: %v", err)
		}
	}
}
