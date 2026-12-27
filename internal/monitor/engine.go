package monitor

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"strconv"
	"sync"
	"time"

	"pilot/internal/secrets"
)

func Run(ctx context.Context, db *sql.DB, v *secrets.Vault) {
	go deliver(ctx, db, v)
	exports := make(chan Resources, 1)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case x := <-exports:
				exportMetrics(ctx, x)
			}
		}
	}()
	checks := newScheduler(ctx)
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		step, cancel := context.WithTimeout(ctx, 9*time.Second)
		resources, err := sample(step, db, checks)
		cancel()
		if err != nil {
			log.Print("Monitoraggio: campione non acquisito: ", err)
		} else if resources != nil {
			select {
			case exports <- resources:
			default:
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func Sample(ctx context.Context, db *sql.DB) (Resources, error) { return sample(ctx, db, nil) }
func sample(ctx context.Context, db *sql.DB, checks *scheduler) (Resources, error) {
	now := time.Now()
	resources, services, err := collect(ctx, db, now)
	if err != nil {
		return nil, err
	}
	if checks != nil {
		checks.update(now, services)
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 12)
	for i := range services {
		slots <- struct{}{}
		wg.Add(1)
		go func() { defer wg.Done(); defer func() { <-slots }(); probe(ctx, &services[i]) }()
	}
	wg.Wait()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var rawRules, rawState []byte
	var last sql.NullTime
	if err = tx.QueryRowContext(ctx, "SELECT rules,states,sampled_at FROM monitor_config FOR UPDATE").Scan(&rawRules, &rawState, &last); err != nil {
		return nil, err
	}
	if last.Valid && now.Sub(last.Time) < 3*time.Second {
		return nil, nil
	}
	resources["service"] = []Resource{}
	for _, s := range services {
		// A maintenance switch or target edit during the probe invalidates the result.
		health := s.summary(now)
		payload, _ := json.Marshal(health)
		res, e := tx.ExecContext(ctx, `INSERT INTO monitor_samples(service_id,sampled_at,status,response_ms,http_target,http_code,health,health_revision)
 SELECT id,$2,$3,$4,CASE WHEN $8 THEN md5(upstream) END,$9,$10,health_revision FROM services WHERE id=$1 AND upstream=$5 AND (SELECT active FROM service_maintenance WHERE id=services.id)=$6 AND tls=$7 AND health_revision=$11`, s.ID, now, s.Status, s.Latency, s.Upstream, s.Maintenance, s.TLS, s.HTTPProbe, s.HTTPCode, payload, s.Revision)
		if e != nil {
			return nil, e
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		x := Resource{"id": strconv.FormatInt(s.ID, 10), "name": s.Name, "skip": s.Maintenance, "tls": map[bool]string{true: "yes", false: "no"}[s.TLS]}
		if health.Code != "unknown" && !s.Maintenance {
			if s.Sample.Valid && !s.Published {
				x["sample"] = float64(s.Sample.Time.UnixMilli())
			}
			available := health.Code == "up"
			if s.Published {
				available = health.Checks["public"].Code == "up"
			}
			x["available"] = available
			_, e = tx.ExecContext(ctx, `INSERT INTO monitor_history(service_id,bucket,first_seen,last_seen,observed,healthy)
 VALUES($1,date_bin(interval '30 minutes',$2::timestamptz,timestamptz '2000-01-01 UTC'),$2,$2,1,$3)
 ON CONFLICT(service_id,bucket) DO UPDATE SET last_seen=excluded.last_seen,observed=monitor_history.observed+1,healthy=monitor_history.healthy+excluded.healthy`, s.ID, now, map[bool]int{true: 1}[available])
			if e != nil {
				return nil, e
			}
			x["status"] = health.Code
		}
		resources["service"] = append(resources["service"], x)
	}
	var rules []Rule
	var states States
	if err = json.Unmarshal(rawRules, &rules); err != nil {
		return nil, err
	}
	if err = json.Unmarshal(rawState, &states); err != nil {
		return nil, err
	}
	if err = evaluate(ctx, tx, rules, states, resources, now); err != nil {
		return nil, err
	}
	data, err := json.Marshal(resources)
	if err != nil {
		return nil, err
	}
	state, err := json.Marshal(states)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE monitor_config SET states=$1,resources=$2,sampled_at=$3", state, data, now); err != nil {
		return nil, err
	}
	if !last.Valid || last.Time.UTC().Hour() != now.UTC().Hour() {
		if _, err = tx.ExecContext(ctx, "DELETE FROM monitor_samples WHERE sampled_at<now()-interval '1 hour'; DELETE FROM monitor_history WHERE bucket<now()-interval '30 days 30 minutes'"); err != nil {
			return nil, err
		}
	}
	return resources, tx.Commit()
}
func evaluate(ctx context.Context, tx *sql.Tx, rules []Rule, states States, resources Resources, now time.Time) error {
	for _, r := range rules {
		if !r.Enabled {
			delete(states, r.ID)
			continue
		}
		prev := states[r.ID]
		next := map[string]State{}
		for _, x := range resources[r.Group] {
			id := x["id"].(string)
			if r.Target != "" && id != r.Target {
				continue
			}
			s := prev[id]
			transition := s.observe(r, x, now)
			next[id] = s
			if transition == "" {
				continue
			}
			delivery := "panel"
			if r.Channel != "Pannello" {
				delivery = "queued"
			}
			msg := r.message(x["name"].(string), transition)
			if _, e := tx.ExecContext(ctx, `INSERT INTO monitor_events(occurred_at,rule_id,resource,message,severity,kind,delivery,channel) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, now, r.ID, r.Group+"/"+id, msg, r.Severity, transition, delivery, r.Channel); e != nil {
				return e
			}
		}
		// Losing a resource is not evidence that an active incident recovered.
		for id, s := range prev {
			if _, ok := next[id]; !ok && s.Active {
				s.Since = 0
				next[id] = s
			}
		}
		states[r.ID] = next
	}
	return nil
}
