package operations

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/riverqueue/river"
)

// Both the installation and the admin must select the exact target.
// No wildcards, repository-supplied grants or implicit access from Copilot.
func RecoveryAllowed(host int64, container, upstream string) bool {
	if len(container) != 64 || host <= 0 || upstream == "" {
		return false
	}
	wanted := fmt.Sprintf("%d/%s", host, container)
	for _, pair := range strings.Split(os.Getenv("PILOT_AUTONOMOUS_TARGETS"), ",") {
		if strings.TrimSpace(pair) == wanted {
			for _, url := range strings.Split(os.Getenv("PILOT_MONITOR_URLS"), ",") {
				if strings.TrimSpace(url) == upstream {
					return true
				}
			}
		}
	}
	return false
}

func (e *Engine) followRecovery(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		step, cancel := context.WithTimeout(ctx, 4*time.Second)
		if err := e.RecoverOnce(step); err != nil && ctx.Err() == nil {
			log.Print("Controllo ripristini automatici non disponibile")
		}
		cancel()
	}
}
func (e *Engine) RecoverOnce(ctx context.Context) error {
	if err := e.verifyRecoveries(ctx); err != nil {
		return err
	}
	if os.Getenv("PILOT_AUTONOMOUS_TARGETS") == "" {
		return nil
	}
	rows, err := e.db.QueryContext(ctx, "SELECT id FROM recovery_signals WHERE eligible AND triggered ORDER BY authorized_at")
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if rows.Err() != nil {
		return rows.Err()
	}
	var first error
	for _, id := range ids {
		if err = e.queueRecovery(ctx, id); err != nil && !errors.Is(err, sql.ErrNoRows) && !errors.Is(err, ErrOffline) && !errors.Is(err, ErrDocker) && first == nil {
			first = err
		}
	}
	return first
}

// Lock the rule and the host before committing the River job and its evidence.
// Pause/re-authorize cannot reset a container's incident or cooldown.
func (e *Engine) queueRecovery(ctx context.Context, rule string) error {
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var actor, host, service int64
	var container, upstream string
	var evidence []byte
	err = tx.QueryRowContext(ctx, `SELECT v.actor_id,v.host_id,v.service_id,v.container,v.upstream,v.evidence FROM recovery_signals v JOIN recovery_rules locked ON locked.id=v.id AND locked.enabled JOIN services pinned ON pinned.id=v.service_id
 WHERE v.id=$1 AND eligible AND triggered FOR UPDATE OF locked,pinned SKIP LOCKED`, rule).Scan(&actor, &host, &service, &container, &upstream, &evidence)
	if err != nil {
		return err
	}
	if !RecoveryAllowed(host, container, upstream) {
		return nil
	}
	if err = allowed(ctx, tx, actor); err != nil {
		return err
	}
	var ready bool
	if err = tx.QueryRowContext(ctx, "SELECT pg_try_advisory_xact_lock($1)", host).Scan(&ready); err != nil || !ready {
		return err
	}
	err = tx.QueryRowContext(ctx, `SELECT NOT EXISTS(SELECT FROM operations WHERE host_id=$1 AND state IN ('queued','running','retrying','verified'))
 AND NOT EXISTS(SELECT FROM deployments WHERE host_id=$1 AND state IN ('queued','running'))
 AND NOT EXISTS(
 SELECT FROM recovery_runs run JOIN recovery_rules old ON old.id=run.rule_id JOIN recovery_rules r ON r.id=$3
 WHERE old.host_id=$1 AND old.container=$2 AND (run.finished_at IS NULL OR run.created_at+greatest(old.cooldown,r.cooldown)*interval '1 minute'>now()))
 AND coalesce((SELECT run.result='recovered' OR EXISTS(SELECT FROM monitor_samples m WHERE m.service_id=$4 AND m.http_target=md5($5) AND m.status='up' AND m.sampled_at>run.finished_at)
 FROM recovery_runs run JOIN recovery_rules old ON old.id=run.rule_id WHERE old.host_id=$1 AND old.container=$2 ORDER BY run.created_at DESC LIMIT 1),true)`, host, container, rule, service, upstream).Scan(&ready)
	if err != nil || !ready {
		return err
	}
	base, err := snapshot(ctx, tx, host)
	if err != nil {
		return err
	}
	base, err = dockerBaseline(ctx, tx, host, "docker.restart", Target{Container: container}, base)
	if err != nil {
		return err
	}
	id := rand.Text()
	version := fmt.Sprintf("%x", sha256.Sum256(append([]byte(id+rule), base...)))
	job, err := e.client.InsertTx(ctx, tx, Args{ID: id}, &river.InsertOpts{MaxAttempts: 1})
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO operations(id,owner_id,host_id,action,version,baseline,proposed_by,grant_id,confirmed_at,state,job_id,progress,message)
 VALUES($1,$2,$3,'docker.restart',$4,$5,'autonomous',$6,now(),'queued',$7,10,'Riavvio preautorizzato per errori HTTP consecutivi')`, id, actor, host, version, base, rule, job.Job.ID)
	if err != nil {
		return err
	}
	var facts map[string]int
	if e.RecoveryLogs != nil {
		short, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		facts = e.RecoveryLogs(short, host)
		cancel()
	}
	summary, _ := json.Marshal(facts)
	if _, err = tx.ExecContext(ctx, `INSERT INTO recovery_runs(operation_id,rule_id,evidence)
 SELECT $1,$2,jsonb_build_object('samples',$3::jsonb,'logs',$4::jsonb,
 'host',(SELECT jsonb_build_object('cpu',metrics#>'{cpu,usage_percent}','memory',metrics#>'{memory,used_percent}','disk',metrics#>'{disk,filesystems,0,used_percent}') FROM host_samples WHERE host_id=$5 AND collected_at>now()-interval '16 seconds' ORDER BY collected_at DESC LIMIT 1),
 'deployment',(SELECT jsonb_build_object('state',state,'at',confirmed_at) FROM deployments
 WHERE host_id=$5 AND stack=s.project AND confirmed_at>now()-interval '30 minutes' ORDER BY confirmed_at DESC LIMIT 1),
 'operation',(SELECT jsonb_build_object('state',state,'action',action,'at',confirmed_at) FROM operations
 WHERE host_id=$5 AND id<>$1 AND confirmed_at>now()-interval '30 minutes' AND baseline#>>'{docker,container}'=$6 ORDER BY confirmed_at DESC LIMIT 1))
 FROM services s WHERE s.id=$7`, id, rule, evidence, summary, host, container, service); err != nil {
		return err
	}
	return tx.Commit()
}
func recoveryValid(ctx context.Context, tx *sql.Tx, id string, host int64, container string) bool {
	var upstream string
	err := tx.QueryRowContext(ctx, `SELECT v.upstream FROM recovery_runs run JOIN recovery_signals v ON v.id=run.rule_id JOIN recovery_rules locked ON locked.id=v.id AND locked.enabled JOIN services pinned ON pinned.id=v.service_id
 JOIN operations o ON o.id=run.operation_id AND o.grant_id=v.id AND o.owner_id=v.actor_id
 WHERE run.operation_id=$1 AND v.host_id=$2 AND v.container=$3 AND v.eligible AND v.triggered
 AND o.action='docker.restart' AND run.created_at>now()-interval '45 seconds' AND run.result IS NULL FOR UPDATE OF locked,pinned`, id, host, container).Scan(&upstream)
	return err == nil && RecoveryAllowed(host, container, upstream)
}
func (e *Engine) verifyRecoveries(ctx context.Context) error {
	_, err := e.db.ExecContext(ctx, `WITH verdicts AS (
 SELECT run.operation_id,r.service_id,r.channel,
 CASE WHEN o.state='cancelled' THEN 'cancelled'
 WHEN o.state IN ('failed','obsolete','expired') THEN 'failed'
 WHEN o.state='completed' AND probes.ok AND probes.n=2 AND probes.span<=interval '12 seconds' AND probes.latest>now()-interval '12 seconds' THEN 'recovered'
 WHEN o.state='completed' AND o.verified_at<now()-interval '90 seconds' THEN 'unverified' END verdict
 FROM recovery_runs run JOIN operations o ON o.id=run.operation_id JOIN recovery_rules r ON r.id=run.rule_id
 LEFT JOIN LATERAL (SELECT count(*) n,max(sampled_at)-min(sampled_at) span,max(sampled_at) latest,bool_and(coalesce(http_target=r.target AND status='up',false)) ok FROM
 (SELECT sampled_at,http_target,status FROM monitor_samples m WHERE m.service_id=r.service_id AND m.sampled_at>o.verified_at ORDER BY sampled_at DESC LIMIT 2) m) probes ON true
 WHERE run.result IS NULL
 ), done AS (
 UPDATE recovery_runs run SET result=v.verdict,finished_at=now() FROM verdicts v WHERE v.verdict IS NOT NULL AND run.operation_id=v.operation_id AND run.result IS NULL
 RETURNING v.service_id,v.channel,run.result,run.operation_id
 )
 INSERT INTO monitor_events(resource,message,severity,kind,channel,delivery)
 SELECT 'service/'||service_id,'Servizio #'||service_id||' · '||
 CASE result WHEN 'recovered' THEN 'Dopo il riavvio automatico due controlli HTTP sono riusciti.'
 WHEN 'cancelled' THEN 'Riavvio automatico annullato.'
 WHEN 'failed' THEN 'Riavvio automatico non completato. Verifica il job.'
 ELSE 'Disponibilità HTTP non confermata dopo il riavvio automatico. Controlla il servizio.' END||' Piano '||operation_id,
 CASE WHEN result='recovered' THEN 'Bassa' ELSE 'Alta' END,'autonomous',channel,CASE WHEN channel='Pannello' THEN 'panel' ELSE 'queued' END FROM done`)
	return err
}
