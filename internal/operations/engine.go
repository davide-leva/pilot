// Package operations manages reviewed plans and their durable execution.
package operations

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"pilot/internal/inventory"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/rivermigrate"
)

const CheckHost = "host.inventory.check"

var (
	ErrConflict  = errors.New("piano scaduto, modificato o non più applicabile")
	ErrForbidden = errors.New("operazione non autorizzata")
	ErrMissing   = errors.New("piano non trovato")
	ErrBusy      = errors.New("altra operazione in corso sull’host")
	ErrOffline   = errors.New("host offline o inventario non recente")
)

type Engine struct {
	RecoveryLogs func(context.Context, int64) map[string]int
	Deploy       func(context.Context, string) error
	db           *sql.DB
	client       *river.Client[*sql.Tx]
}
type Args struct {
	ID string `json:"operation_id"`
}

func (Args) Kind() string { return "pilot.operation" }

func New(ctx context.Context, db *sql.DB) (*Engine, error) {
	driver := riverdatabasesql.New(db)
	migrator, err := rivermigrate.New(driver, nil)
	if err != nil {
		return nil, err
	}
	if _, err = migrator.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
		return nil, err
	}
	e := &Engine{db: db}
	workers := river.NewWorkers()
	river.AddWorker(workers, &worker{engine: e})
	river.AddWorker(workers, &deploymentWorker{engine: e})
	e.client, err = river.NewClient(driver, &river.Config{
		Workers: workers, PollOnly: true, Queues: map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 4}},
		JobTimeout: 35 * time.Second, RescueStuckJobsAfter: 6 * time.Minute,
	})
	return e, err
}

func (e *Engine) Start(ctx context.Context) error {
	if err := e.client.Start(ctx); err != nil {
		return err
	}
	go e.followRecovery(ctx)
	go func() {
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for {
			e.reconcile(ctx)
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	return nil
}

// Snapshot only fields that affect the operation. CPU and counters change
// on every heartbeat and must not invalidate an otherwise identical plan.
const baselineSQL = `SELECT jsonb_build_object('hostname',h.hostname,'agent',a.id,'version',a.version,
 'address',s.address,'interfaces',(SELECT coalesce(jsonb_agg(p ORDER BY p->>'name'),'[]')
 FROM jsonb_array_elements(s.metrics->'network'->'interfaces') p)),s.received_at
 FROM hosts h JOIN agents a ON a.host_id=h.id
 JOIN LATERAL (SELECT * FROM host_samples WHERE host_id=h.id ORDER BY collected_at DESC LIMIT 1) s ON true
 WHERE h.id=$1 AND a.last_seen>now()-interval '30 seconds'
 AND s.received_at>now()-interval '30 seconds' AND s.collected_at>now()-interval '60 seconds'
 AND 'inventory.v1'=ANY(a.capabilities)`

func snapshot(ctx context.Context, tx *sql.Tx, host int64) ([]byte, error) {
	var data []byte
	var received time.Time
	err := tx.QueryRowContext(ctx, baselineSQL, host).Scan(&data, &received)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrOffline
	}
	return data, err
}

func allowed(ctx context.Context, tx *sql.Tx, user int64) error {
	var ok bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND username='admin')", user).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrForbidden
	}
	return nil
}

type Origin struct {
	Client, Conversation, Grant string
}

type Plan struct {
	Docker  *dockerPlan           `json:"docker,omitempty"`
	ID      string                `json:"id"`
	Version string                `json:"version"`
	State   string                `json:"state"`
	Update  *inventory.UpdatePlan `json:"update,omitempty"`
	Job     sql.NullInt64         `json:"-"`
}

func (e *Engine) Prepare(ctx context.Context, user, host int64, action string) (Plan, error) {
	return e.PrepareTarget(ctx, user, host, action, Target{})
}
func (e *Engine) PrepareTarget(ctx context.Context, user, host int64, action string, target Target) (Plan, error) {
	return e.Propose(ctx, user, host, action, target, Origin{})
}
func (e *Engine) Propose(ctx context.Context, user, host int64, action string, target Target, origin Origin) (Plan, error) {
	var p Plan
	if action == CheckHost && target != (Target{}) || action != CheckHost && (!inventory.DockerAction(action) || (target.Container == "") == (target.Stack == "")) {
		return p, ErrForbidden
	}
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	if err = allowed(ctx, tx, user); err != nil {
		return p, err
	}
	base, err := snapshot(ctx, tx, host)
	if err != nil {
		return p, err
	}
	if action != CheckHost {
		base, err = dockerBaseline(ctx, tx, host, action, target, base)
		if err != nil {
			return p, err
		}
	}
	if action != CheckHost {
		var preview struct{ Docker dockerPlan }
		if err = json.Unmarshal(base, &preview); err != nil {
			return p, err
		}
		p.Docker = &preview.Docker
		p.Update = preview.Docker.Update
	}
	p.ID = rand.Text()
	p.Version = fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s:%s:%d:%s", p.ID, action, host, base))))
	p.State = "planned"
	_, err = tx.ExecContext(ctx, "INSERT INTO operations(id,owner_id,host_id,action,version,baseline,proposed_by,conversation_id,grant_id) VALUES($1,$2,$3,$4,$5,$6,$7,nullif($8,'')::uuid,$9)", p.ID, user, host, action, p.Version, base, origin.Client, origin.Conversation, origin.Grant)
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}

// The locked plan is the idempotency key. Approval and enqueue share the
// transaction so that a lost response can safely be retried.
func (e *Engine) Decide(ctx context.Context, user int64, id, version string, cancel bool) (Plan, error) {
	var p Plan
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	if err = allowed(ctx, tx, user); err != nil {
		return p, err
	}
	var host int64
	var base []byte
	var expired, dispatched bool
	var action string
	err = tx.QueryRowContext(ctx, `SELECT id,version,state,job_id,host_id,baseline,expires_at<=now(),action,dispatched_at IS NOT NULL
 FROM operations WHERE id=$1 AND owner_id=$2 FOR UPDATE`, id, user).Scan(&p.ID, &p.Version, &p.State, &p.Job, &host, &base, &expired, &action, &dispatched)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrMissing
	}
	if err != nil {
		return p, err
	}
	if version != p.Version {
		return p, ErrConflict
	}
	if cancel {
		if dispatched {
			return p, ErrConflict
		}
		switch p.State {
		case "cancelled":
			return p, nil
		case "planned", "queued", "running", "retrying":
		default:
			return p, ErrConflict
		}
		if p.Job.Valid {
			if _, err = e.client.JobCancelTx(ctx, tx, p.Job.Int64); err != nil {
				return p, err
			}
		}
		p.State = "cancelled"
		_, err = tx.ExecContext(ctx, "UPDATE operations SET state='cancelled',message='Cancelled by user' WHERE id=$1", id)
		if err != nil {
			return p, err
		}
		return p, tx.Commit()
	}
	if p.Job.Valid {
		return p, nil
	}
	if p.State != "planned" {
		return p, ErrConflict
	}
	current, err := snapshot(ctx, tx, host)
	if err != nil && !errors.Is(err, ErrOffline) {
		return p, err
	}
	if err == nil && action != CheckHost {
		var old struct{ Docker Target }
		if json.Unmarshal(base, &old) != nil {
			return p, ErrConflict
		}
		current, err = dockerBaseline(ctx, tx, host, action, old.Docker, current)
		if err != nil && !errors.Is(err, ErrDocker) && !errors.Is(err, inventory.ErrImage) && !errors.Is(err, inventory.ErrHealth) && !errors.Is(err, inventory.ErrDependency) && !errors.Is(err, inventory.ErrTarget) {
			return p, err
		}
	}
	if expired || string(current) != string(base) {
		p.State = "obsolete"
		if expired {
			p.State = "expired"
		}
		_, err = tx.ExecContext(ctx, "UPDATE operations SET state=$2,message='Prepare a new plan' WHERE id=$1", id, p.State)
		if err != nil {
			return p, err
		}
		if err = tx.Commit(); err != nil {
			return p, err
		}
		return p, ErrConflict
	}
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", host); err != nil {
		return p, err
	}
	var busy bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM operations WHERE host_id=$1 AND state IN ('queued','running','retrying','verified')) OR EXISTS(SELECT 1 FROM deployments WHERE host_id=$1 AND state IN ('queued','running'))`, host).Scan(&busy); err != nil {
		return p, err
	}
	if busy {
		return p, ErrBusy
	}
	result, err := e.client.InsertTx(ctx, tx, Args{ID: id}, &river.InsertOpts{MaxAttempts: 3})
	if err != nil {
		return p, err
	}
	p.Job = sql.NullInt64{Int64: result.Job.ID, Valid: true}
	p.State = "queued"
	_, err = tx.ExecContext(ctx, `UPDATE operations SET confirmed_at=now(),job_id=$2,state='queued',progress=10,message='Plan confirmed and queued' WHERE id=$1`, id, p.Job.Int64)
	if err != nil {
		return p, err
	}
	return p, tx.Commit()
}

func (e *Engine) List(ctx context.Context, user int64) (json.RawMessage, error) {
	var data json.RawMessage
	err := e.db.QueryRowContext(ctx, `SELECT coalesce(json_agg(t),'[]') FROM (
 SELECT o.id,o.action,o.proposed_by,
 (SELECT json_agg(c) FROM operation_checks c WHERE c.id=o.id) checks,o.baseline->'docker' AS docker,o.results,o.dispatched_at,o.version,o.state,o.created_at,o.expires_at,o.confirmed_at,o.progress,o.message,o.attempt,o.job_id,o.host_id,o.verified_at,
 o.baseline->>'hostname' hostname,o.baseline->>'address' address,o.baseline->>'version' agent_version,
 jsonb_array_length(o.baseline->'interfaces') interfaces,
 (SELECT json_agg(ev ORDER BY ev.id) FROM operation_events ev WHERE ev.operation_id=o.id) events
 FROM operations o JOIN users u ON u.id=o.owner_id WHERE u.id=$1 AND u.username='admin'
 ORDER BY created_at DESC LIMIT 50) t`, user).Scan(&data)
	return data, err
}
