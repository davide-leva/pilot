package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"
)

// Capture a bounded post-operation observation independently of browser sessions.
// Do not schedule model calls, retry commands or convert missing probes to success.
func collectOutcomes(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
 WITH candidates AS (
 SELECT o.conversation_id,o.id,o.action,o.state,o.verified_at
 FROM operations o JOIN conversations c ON c.id=o.conversation_id AND c.owner_id=o.owner_id
 WHERE o.proposed_by='chat' AND o.state IN ('completed','failed','blocked')
 AND NOT EXISTS(SELECT FROM assistant_outcomes f WHERE f.conversation_id=c.id AND f.plan_id=o.id)
 UNION ALL
 SELECT a.conversation_id,r.id,r.scope,r.state,NULL
 FROM assistant_review_status r JOIN assistant_reviews a ON a.id=r.id
 JOIN conversations c ON c.id=a.conversation_id AND c.owner_id=r.owner_id
 WHERE r.client='chat' AND r.state IN ('verified','failed','healthy','rolled_back','manual','blocked','superseded','stale')
 AND NOT EXISTS(SELECT FROM assistant_outcomes f WHERE f.conversation_id=c.id AND f.plan_id=r.id)
 )
 INSERT INTO assistant_outcomes(conversation_id,plan_id,action,state,checks)
 SELECT j.conversation_id,j.id,j.action,j.state,coalesce(probes.checks,'[]'::jsonb)
 FROM candidates j LEFT JOIN LATERAL (
 SELECT jsonb_agg(jsonb_build_object('service_id',v.service_id,'status',v.status,'sampled_at',v.sampled_at,'before',prior.status,'before_at',prior.sampled_at) ORDER BY v.service_id) checks,
 bool_or(v.status='pending') waiting, bool_or(v.status IN ('down','error')) unhealthy
 FROM operation_checks v JOIN services s ON s.id::text=v.service_id
 JOIN operations o ON o.id=v.id
 LEFT JOIN LATERAL (SELECT status,sampled_at FROM monitor_samples WHERE service_id=s.id AND http_target=md5(s.upstream)
 AND sampled_at<=o.confirmed_at AND sampled_at>o.confirmed_at-interval '60 seconds' ORDER BY sampled_at DESC LIMIT 1) prior ON true
 WHERE v.id=j.id AND j.action LIKE 'docker.%'
 ) probes ON true
 WHERE (NOT coalesce(probes.waiting,false) OR now()-j.verified_at>=interval '100 seconds')
 AND (NOT coalesce(probes.unhealthy,false) OR now()-j.verified_at>=interval '20 seconds')
 LIMIT 100 ON CONFLICT DO NOTHING`)
	return err
}
func FollowInterventions(ctx context.Context, db *sql.DB) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		if err := collectOutcomes(ctx, db); err != nil && ctx.Err() == nil {
			log.Print("Verifica interventi non disponibile")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type outcome struct {
	Plan   string    `json:"plan_id"`
	Action string    `json:"action"`
	State  string    `json:"state"`
	At     time.Time `json:"observed_at"`
	Checks []struct {
		Service string `json:"service_id"`
		Status  string `json:"status"`
		Before  string `json:"before"`
	} `json:"checks"`
}

func (f outcome) summary() string {
	switch f.State {
	case "healthy":
		return "La release ha superato le verifiche configurate."
	case "verified":
		return "Ho riletto il provider e verificato la modifica."
	case "rolled_back":
		return "La nuova release non ha superato i controlli. Pilot ha ripristinato e verificato quella precedente."
	case "manual":
		return "Il ripristino non è confermato. Controlla lo stack e lo storico del deploy prima di intervenire."
	case "blocked", "stale", "superseded":
		return "Il piano non è più applicabile. Ricontrolla la destinazione e prepara un nuovo piano."
	case "failed":
		return "L’intervento è fallito. Controlla i passaggi eseguiti e lo stato attuale prima di riprovare."
	case "completed":
		if f.Action == "docker.stop" {
			return "Arresto completato. La disponibilità HTTP non è prevista dopo lo stop."
		}
		if len(f.Checks) == 0 {
			return "Il job è terminato. Nessun servizio associato da verificare via HTTP."
		}
		var down, unknown, restored []string
		for _, c := range f.Checks {
			id := "#" + c.Service
			switch c.Status {
			case "up":
				if c.Before == "down" || c.Before == "error" {
					restored = append(restored, id)
				}
			case "down", "error":
				down = append(down, id)
			default:
				unknown = append(unknown, id)
			}
		}
		var parts []string
		if len(restored) > 0 {
			parts = append(parts, "Il controllo HTTP è tornato positivo per "+strings.Join(restored, ", ")+".")
		}
		if len(down) > 0 {
			parts = append(parts, "Il job è terminato, ma il controllo HTTP è fallito per "+strings.Join(down, ", ")+". Verifica i log del servizio e la destinazione del proxy.")
		}
		if len(unknown) > 0 {
			parts = append(parts, "Disponibilità HTTP non verificata per "+strings.Join(unknown, ", ")+". Controlla manutenzione e monitoraggio.")
		}
		if len(parts) == 0 {
			return "Tutti i servizi associati hanno risposto al controllo HTTP dopo il job."
		}
		return strings.Join(parts, " ")
	}
	return "Verifica in corso."
}
func (o observer) lastOutcome(ctx context.Context, p principal) (outcome, error) {
	var f outcome
	var checks []byte
	err := o.db.QueryRowContext(ctx, `SELECT plan_id,action,state,observed_at,checks FROM assistant_outcomes f JOIN conversations c ON c.id=f.conversation_id WHERE c.owner_id=$1 AND c.id=$2 ORDER BY observed_at DESC,plan_id DESC LIMIT 1`, p.user, p.conversation).Scan(&f.Plan, &f.Action, &f.State, &f.At, &checks)
	if err == nil {
		err = json.Unmarshal(checks, &f.Checks)
	}
	return f, err
}
func (f outcome) text() string {
	return fmt.Sprintf("Piano %s · %s · %s UTC\n\n%s", f.Plan, f.Action, f.At.UTC().Format("02/01/2006 15:04:05"), f.summary())
}
