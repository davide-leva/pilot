package server

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"time"

	"pilot/internal/monitor"
	"pilot/internal/secrets"
)

const monitorSQL = `SELECT json_build_object(
 'revision',revision,'rules',rules,'states',states,'sampled_at',sampled_at,
 'resources',CASE WHEN sampled_at>now()-interval '16 seconds' THEN resources ELSE '{}'::jsonb END,
 'gotify',$2::boolean AND EXISTS(SELECT FROM secrets WHERE ref='secret://monitor/gotify'),
 'webhook',$3::boolean AND EXISTS(SELECT FROM secrets WHERE ref='secret://monitor/webhook'),
 'telegram',$1::boolean AND EXISTS(SELECT 1 FROM secrets WHERE ref='secret://monitor/telegram'),
 'services',coalesce((SELECT json_agg(json_build_object(
 'id',s.id,'name',s.name,'domain',s.domain,'tls',s.tls,'maintenance_countdown',sm.maintenance_countdown,'maintenance',sm.active,'maintenance_manual',sm.manual,'maintenance_auto',sm.automatic,'maintenance_page',sm.maintenance_page,'maintenance_managed',sm.managed,
 'maintenance_until',s.maintenance_until,
 'status',h.status) ORDER BY s.name)
 FROM services s JOIN service_maintenance sm USING(id) JOIN service_health h USING(id)),'[]'),
 'history',coalesce((SELECT json_object_agg(service_id,series) FROM (
 SELECT service_id,json_agg(json_build_object('start',first_ms,'end',last_ms,'count',n,'state',ratio) ORDER BY first_ms) series FROM (
 SELECT service_id,extract(epoch FROM first_seen)*1000 first_ms,extract(epoch FROM last_seen)*1000 last_ms,
 observed n,healthy::float/observed ratio FROM monitor_history WHERE last_seen>=now()-interval '30 days') buckets GROUP BY service_id) history),'{}'),
 'events',coalesce((SELECT json_agg(e) FROM (SELECT id,message,kind,severity,resource,channel,delivery,occurred_at FROM monitor_events ORDER BY id DESC LIMIT 100)e),'[]')
 ) FROM monitor_config`

func (a api) monitoring(w http.ResponseWriter, r *http.Request) {
	var raw []byte
	if err := a.db.QueryRowContext(r.Context(), monitorSQL, monitor.TelegramEnabled(), monitor.Enabled("Gotify"), monitor.Enabled("Webhook")).Scan(&raw); err != nil {
		unavailable(w)
		return
	}
	w.Write(raw)
}
func (a api) monitorChange(w http.ResponseWriter, r *http.Request, v *secrets.Vault) {
	var in struct {
		Revision  int64          `json:"revision"`
		Rules     []monitor.Rule `json:"rules"`
		Service   int64          `json:"service_id"`
		Countdown *int           `json:"maintenance_countdown"`
		Minutes   *int           `json:"minutes"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || in.Revision < 1 || in.Countdown != nil && (in.Service <= 0 || *in.Countdown < 0 || *in.Countdown > 120) || (in.Service == 0) == (in.Rules == nil) || in.Service < 0 || (in.Service > 0) != (in.Minutes != nil) || in.Minutes != nil && (*in.Minutes < 0 || *in.Minutes > 10080) {
		fail(w, 400, "Configurazione non valida")
		return
	}
	ctx := r.Context()
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		unavailable(w)
		return
	}
	defer tx.Rollback()
	var raw, old []byte
	var rev int64
	if tx.QueryRowContext(ctx, "SELECT revision,rules,states FROM monitor_config FOR UPDATE").Scan(&rev, &old, &raw) != nil {
		unavailable(w)
		return
	}
	if rev != in.Revision {
		fail(w, 409, "Configurazione cambiata. Ricarica prima di modificare.")
		return
	}
	var states monitor.States
	var rules []monitor.Rule
	if json.Unmarshal(raw, &states) != nil || json.Unmarshal(old, &rules) != nil {
		unavailable(w)
		return
	}
	msg, resource := "Regole aggiornate", "monitor"
	if in.Service != 0 {
		var until *time.Time
		if *in.Minutes > 0 {
			t := time.Now().Add(time.Duration(*in.Minutes) * time.Minute)
			until = &t
			msg = "Manutenzione avviata"
		} else {
			msg = "Manutenzione terminata"
		}
		var name string
		if tx.QueryRowContext(ctx, "UPDATE services SET maintenance_until=$1,maintenance_countdown=coalesce($3,maintenance_countdown),maintenance_page=CASE WHEN $3 IS NOT NULL AND $3<>maintenance_countdown AND maintenance_page='on' THEN 'pending' ELSE maintenance_page END WHERE id=$2 RETURNING name,id::text", until, in.Service, in.Countdown).Scan(&name, &resource) != nil {
			fail(w, 404, "Servizio non disponibile")
			return
		}
		msg += " · " + name
		for _, rule := range rules {
			if rule.Group == "service" {
				delete(states[rule.ID], resource)
			}
		}
		resource = "service/" + resource
	} else {
		var telegram bool
		if tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM secrets WHERE ref='secret://monitor/telegram')").Scan(&telegram) != nil {
			unavailable(w)
			return
		}
		if !monitor.Valid(in.Rules) {
			fail(w, 400, "Controlla condizioni, soglie, durata e canale")
			return
		}
		keep := monitor.States{}
		for _, rule := range in.Rules {
			unchanged := false
			for _, prev := range rules {
				if reflect.DeepEqual(prev, rule) {
					unchanged = true
					if states[rule.ID] != nil {
						keep[rule.ID] = states[rule.ID]
					}
					break
				}
			}
			if !unchanged && rule.Enabled && (rule.Channel == "Gotify" || rule.Channel == "Webhook") {
				var ok bool
				if !monitor.Enabled(rule.Channel) || tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM secrets WHERE ref='secret://monitor/'||lower($1))", rule.Channel).Scan(&ok) != nil || !ok {
					fail(w, 409, "Configura "+rule.Channel+" prima di attivare la regola")
					return
				}
			}
			if !unchanged && rule.Enabled && rule.Channel == "Telegram" && (!telegram || !monitor.TelegramEnabled()) {
				fail(w, 409, "Configura Telegram prima di attivare la regola")
				return
			}
		}
		states = keep
		rules = in.Rules
	}
	data, _ := json.Marshal(rules)
	state, _ := json.Marshal(states)
	_, err = tx.ExecContext(ctx, "UPDATE monitor_config SET rules=$1,states=$2,revision=revision+1", data, state)
	if err == nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO monitor_events(actor_id,resource,message,severity,kind) VALUES($1,$2,$3,'','config')`, ctx.Value(userKey{}), resource, msg)
	}
	if err != nil || tx.Commit() != nil {
		unavailable(w)
		return
	}
	if in.Service != 0 {
		x := executor{api: a, vault: v}
		x.syncMaintenance(ctx, in.Service)
	}
	json.NewEncoder(w).Encode(map[string]int64{"revision": rev + 1})
}
