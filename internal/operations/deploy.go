package operations

import (
	"context"
	"database/sql"
	"errors"
	"github.com/riverqueue/river"
	"time"
)

type Deployment struct {
	ID string `json:"id"`
}

func (Deployment) Kind() string { return "pilot.deploy" }

type deploymentWorker struct {
	river.WorkerDefaults[Deployment]
	engine *Engine
}

func (*deploymentWorker) Timeout(*river.Job[Deployment]) time.Duration { return 5 * time.Minute }
func (w *deploymentWorker) Work(ctx context.Context, j *river.Job[Deployment]) error {
	if w.engine.Deploy == nil {
		return errors.New("esecutore deploy non configurato")
	}
	return w.engine.Deploy(ctx, j.Args.ID)
}
func (e *Engine) QueueDeployment(ctx context.Context, tx *sql.Tx, id string) error {
	var host int64
	if err := tx.QueryRowContext(ctx, "SELECT host_id FROM deployments WHERE id=$1 AND state='planned' FOR UPDATE", id).Scan(&host); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", host); err != nil {
		return err
	}
	var busy bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM operations WHERE host_id=$1 AND state IN ('queued','running','retrying','verified')) OR EXISTS(SELECT FROM deployments WHERE host_id=$1 AND state IN ('queued','running'))`, host).Scan(&busy); err != nil {
		return err
	}
	if busy {
		return ErrBusy
	}
	result, err := e.client.InsertTx(ctx, tx, Deployment{id}, &river.InsertOpts{MaxAttempts: 3})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE deployments SET state='queued',confirmed_at=now(),job_id=$2 WHERE id=$1", id, result.Job.ID)
	return err
}
