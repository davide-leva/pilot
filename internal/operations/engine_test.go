package operations

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"pilot/internal/testdb"
)

func TestLifecycle(t *testing.T) {
	db := testdb.Open(t)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	e, err := New(ctx, db)
	check(err)
	exec := func(q string, args ...any) { t.Helper(); _, err := db.ExecContext(ctx, q, args...); check(err) }
	exec(`INSERT INTO users(username,password_hash) VALUES ('admin','test'),('reader','test');
 INSERT INTO hosts(hostname) VALUES('host');
 INSERT INTO agents(id,host_id,certificate_hash,version,last_seen,capabilities) VALUES('agent',1,'hash','1',now(),'{inventory.v1}')`)
	sample := func() {
		exec(`INSERT INTO host_samples(host_id,collected_at,address,metrics) VALUES(1,now(),'192.0.2.1','{"network":{"interfaces":[]}}')`)
	}
	if _, err = e.Prepare(ctx, 1, 1, CheckHost); !errors.Is(err, ErrOffline) {
		t.Fatalf("missing sample: %v", err)
	}
	sample()
	prepare := func() Plan { t.Helper(); p, err := e.Prepare(ctx, 1, 1, CheckHost); check(err); return p }
	decide := func(p Plan, cancel bool) Plan {
		t.Helper()
		v, err := e.Decide(ctx, 1, p.ID, p.Version, cancel)
		check(err)
		return v
	}
	if _, err = e.Prepare(ctx, 2, 1, CheckHost); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	if _, err = e.Prepare(ctx, 1, 1, "docker.restart"); !errors.Is(err, ErrForbidden) {
		t.Fatal(err)
	}
	p := prepare()
	if _, err = e.Decide(ctx, 1, p.ID, "wrong", false); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	exec("UPDATE hosts SET hostname='changed'")
	if _, err = e.Decide(ctx, 1, p.ID, p.Version, false); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	p = prepare()
	exec("UPDATE operations SET expires_at=now() WHERE id=$1", p.ID)
	if _, err = e.Decide(ctx, 1, p.ID, p.Version, false); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	p = prepare()
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if _, err := e.Decide(ctx, 1, p.ID, p.Version, false); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var n int
	check(db.QueryRow("SELECT count(*) FROM river_job").Scan(&n))
	if n != 1 {
		t.Fatalf("got %d jobs", n)
	}
	second := prepare()
	if _, err = e.Decide(ctx, 1, second.ID, second.Version, false); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	decide(p, true)
	q := decide(second, false)
	done, err := e.verify(ctx, q.ID, q.Job.Int64, 1)
	check(err)
	if done {
		t.Fatal("verified without a new sample")
	}
	sample()
	done, err = e.verify(ctx, q.ID, q.Job.Int64, 1)
	check(err)
	if !done {
		t.Fatal("receipt missing")
	}
	// Crash after the effect and before completion. Redelivery must reuse it.
	exec("UPDATE hosts SET hostname='later'")
	done, err = e.verify(ctx, q.ID, q.Job.Int64, 2)
	check(err)
	if !done {
		t.Fatal("repeated effect")
	}
	check(e.finish(ctx, q.ID))
	check(db.QueryRow("SELECT count(*) FROM operation_events WHERE operation_id=$1 AND state='verified'", q.ID).Scan(&n))
	if n != 1 {
		t.Fatalf("got %d verification events", n)
	}
	assertState := func(id, want string) {
		t.Helper()
		var got string
		check(db.QueryRow("SELECT state FROM operations WHERE id=$1", id).Scan(&got))
		if got != want {
			t.Fatalf("state %q, want %q", got, want)
		}
	}
	p = decide(prepare(), false)
	_, err = e.verify(ctx, p.ID, p.Job.Int64, 1)
	check(err)
	assertState(p.ID, "running")
	decide(p, true)
	sample()
	_, err = e.verify(ctx, p.ID, p.Job.Int64, 2)
	check(err)
	assertState(p.ID, "cancelled")

	p = decide(prepare(), false)
	exec("UPDATE users SET username='revoked' WHERE id=1")
	_, err = e.verify(ctx, p.ID, p.Job.Int64, 1)
	check(err)
	assertState(p.ID, "failed")
	exec("UPDATE users SET username='admin' WHERE id=1")

	p = decide(prepare(), false)
	w := worker{engine: e}
	job := &river.Job[Args]{JobRow: &rivertype.JobRow{ID: p.Job.Int64, Attempt: 1, MaxAttempts: 3}, Args: Args{ID: p.ID}}
	for i := 1; i <= 3; i++ {
		job.Attempt = i
		if err = w.run(ctx, job, time.Millisecond); err == nil {
			t.Fatal("expected timeout")
		}
		if i < 3 {
			assertState(p.ID, "retrying")
		}
	}
	assertState(p.ID, "failed")
	p = decide(prepare(), false)
	exec("UPDATE hosts SET hostname='new-name'")
	_, err = e.verify(ctx, p.ID, p.Job.Int64, 1)
	check(err)
	assertState(p.ID, "obsolete")

	p = decide(prepare(), false)
	sample()
	check(e.Start(ctx))
	defer e.client.Stop(context.Background())
	for {
		var state string
		check(db.QueryRowContext(ctx, "SELECT state FROM operations WHERE id=$1", p.ID).Scan(&state))
		if state == "completed" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if _, err = e.List(ctx, 1); err != nil {
		t.Fatal(err)
	}
}
