package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"pilot/internal/catalog"
	"pilot/internal/logs"
	"pilot/internal/monitor"
	"pilot/internal/operations"
)

// Keep only categories from the bounded observer window, never journal text.
func RecoveryLogs(b *logs.Broker) func(context.Context, int64) map[string]int {
	return func(ctx context.Context, host int64) map[string]int {
		r := observation{Read: time.Now()}
		if (observer{archive: b}).logFacts(ctx, strconv.FormatInt(host, 10), &r, 10, 100) != nil {
			return nil
		}
		counts := map[string]int{}
		for _, item := range r.Items {
			counts[item["category"].(string)]++
		}
		return counts
	}
}

const recoveryTargets = `SELECT t.id,t.name,t.host_id,t.resolved_id,md5(t.upstream),t.upstream
 FROM service_targets t JOIN services s ON s.id=t.id JOIN service_maintenance sm ON sm.id=t.id JOIN docker_environments d ON d.id=t.docker_env_id
 JOIN agents a ON a.host_id=t.host_id WHERE d.local_id='local' AND t.container_state='running'
 AND t.resolved_id=t.docker_container_id AND 'docker.control.v1'=ANY(a.capabilities)
 AND NOT sm.active`

func (a api) recovery(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	if r.Method == "GET" {
		rows, err := tx.QueryContext(ctx, recoveryTargets+" ORDER BY t.id")
		if err != nil {
			unavailable(w)
			return
		}
		targets := []map[string]any{}
		for rows.Next() {
			var service, host int64
			var name, container, target, url string
			if rows.Scan(&service, &name, &host, &container, &target, &url) != nil {
				rows.Close()
				unavailable(w)
				return
			}
			if catalog.ValidEndpoint(url) && operations.RecoveryAllowed(host, container, url) {
				targets = append(targets, map[string]any{"service_id": service, "host_id": host, "name": name, "container": container, "target": target})
			}
		}
		rows.Close()
		var rules, runs json.RawMessage
		if rows.Err() != nil || tx.QueryRowContext(ctx, `SELECT
  coalesce((SELECT json_agg(x) FROM (SELECT id,service_id,name,host_id,container,target,failures,cooldown,channel,eligible,authorized_at FROM recovery_signals ORDER BY authorized_at DESC)x),'[]'),
  coalesce((SELECT json_agg(x) FROM (SELECT run.*,r.service_id,r.host_id,r.container,o.state FROM recovery_runs run JOIN recovery_rules r ON r.id=run.rule_id JOIN operations o ON o.id=run.operation_id ORDER BY run.created_at DESC LIMIT 20)x),'[]')`).Scan(&rules, &runs) != nil {
			unavailable(w)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"targets": targets, "rules": rules, "runs": runs})
		return
	}
	var in struct {
		Action, ID, Container, Target, Channel string
		Service                                int64 `json:"service_id"`
		Host                                   int64 `json:"host_id"`
		Failures, Cooldown                     int
	}
	if !bodyJSON(w, r, &in) {
		fail(w, 400, "Regola non valida")
		return
	}
	if in.Action == "pause" {
		res, err := tx.ExecContext(ctx, "UPDATE recovery_rules SET enabled=false,paused_at=now() WHERE id=$1 AND enabled", in.ID)
		if err != nil {
			unavailable(w)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			fail(w, 409, "Regola già sospesa o assente")
			return
		}
		finishCatalog(w, r, tx, "Automatic restart suspended · "+in.ID, in.ID)
		return
	}
	if in.Action != "enable" || in.Failures < 3 || in.Failures > 10 || in.Cooldown < 15 || in.Cooldown > 1440 {
		fail(w, 400, "Controlla soglia e intervallo")
		return
	}
	if in.Channel != "Pannello" {
		var ok bool
		if !(monitor.Enabled(in.Channel) || in.Channel == "Telegram" && monitor.TelegramEnabled()) || tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM secrets WHERE ref='secret://monitor/'||lower($1))", in.Channel).Scan(&ok) != nil || !ok {
			fail(w, 409, "Configura prima il canale nelle notifiche")
			return
		}
	}
	var service, host int64
	var name, container, target, url string
	if tx.QueryRowContext(ctx, recoveryTargets+" AND t.id=$1 FOR UPDATE OF s", in.Service).Scan(&service, &name, &host, &container, &target, &url) != nil || host != in.Host || target != in.Target || container != in.Container || !catalog.ValidEndpoint(url) || !operations.RecoveryAllowed(host, container, url) {
		fail(w, 409, "Destinazione non disponibile o non autorizzata")
		return
	}
	id := rand.Text()
	res, err := tx.ExecContext(ctx, `INSERT INTO recovery_rules(id,actor_id,service_id,host_id,container,target,failures,cooldown,channel) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT DO NOTHING`, id, ctx.Value(userKey{}), service, host, container, target, in.Failures, in.Cooldown, in.Channel)
	if err != nil {
		unavailable(w)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		fail(w, 409, "Esiste già una regola per questo servizio o container")
		return
	}
	finishCatalog(w, r, tx, "Automatic restart authorized · "+name+" · "+id, id)
}
