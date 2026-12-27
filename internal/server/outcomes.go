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

func (f outcome) summary(l chatLanguage) string {
	switch f.State {
	case "healthy":
		return l.text("The release passed all configured checks.")
	case "verified":
		return l.text("I checked the provider again and verified the change.")
	case "rolled_back":
		return l.text("The new release failed its checks. Pilot restored and verified the previous release.")
	case "manual":
		return l.text("Recovery is unconfirmed. Check the stack and deployment history before taking action.")
	case "blocked", "stale", "superseded":
		return l.text("The plan is no longer applicable. Check the target and prepare a new plan.")
	case "failed":
		return l.text("The operation failed. Check the steps already taken and the current status before trying again.")
	case "completed":
		if f.Action == "docker.stop" {
			return l.text("Shutdown complete. HTTP availability is not expected after shutdown.")
		}
		if len(f.Checks) == 0 {
			return l.text("Job finished. No linked services require an HTTP check.")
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
			parts = append(parts, l.text("HTTP checks are passing again for ")+strings.Join(restored, ", ")+".")
		}
		if len(down) > 0 {
			parts = append(parts, l.text("The job finished, but HTTP checks failed for ")+strings.Join(down, ", ")+l.text(". Check the service logs and proxy target."))
		}
		if len(unknown) > 0 {
			parts = append(parts, l.text("HTTP availability unverified for ")+strings.Join(unknown, ", ")+l.text(". Check maintenance and monitoring."))
		}
		if len(parts) == 0 {
			return l.text("All linked services responded to the HTTP check after the job.")
		}
		return strings.Join(parts, " ")
	}
	return l.text("Check in progress.")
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
func (f outcome) text(l chatLanguage) string {
	return fmt.Sprintf(l.text("Plan %s · %s · %s UTC\n\n%s"), f.Plan, f.Action, f.At.UTC().Format("02/01/2006 15:04:05"), f.summary(l))
}
