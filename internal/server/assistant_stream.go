package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
)

// A snapshot per conversation also covers missed events after reconnect.
// Never infer HTTP availability from the worker state.
func (o observer) planSnapshot(ctx context.Context, p principal) ([]byte, error) {
	var raw []byte
	err := o.db.QueryRowContext(ctx, `
 SELECT coalesce(jsonb_agg(to_jsonb(t)||jsonb_build_object('outcome',to_jsonb(f)) ORDER BY t.created_at DESC),'[]') FROM (
 SELECT id,action,CASE WHEN state='planned' AND expires_at<=now() THEN 'expired' ELSE state END AS state,job_id,created_at,
 CASE WHEN state='planned' AND expires_at>now() THEN jsonb_build_object('id',id,'version',version,'action',action,'hostname',baseline->>'hostname','docker',baseline->'docker','expires_at',expires_at) END AS review,
 (SELECT json_agg(c) FROM operation_checks c WHERE c.id=o.id) checks
 FROM operations o WHERE owner_id=$1 AND conversation_id=$2 AND proposed_by='chat'
 UNION ALL
 SELECT r.id,r.scope,r.state,r.job_id,r.created_at,CASE WHEN r.state='planned' THEN to_jsonb(r) END,NULL FROM assistant_review_status r JOIN assistant_reviews a ON a.id=r.id
 WHERE r.owner_id=$1 AND a.conversation_id=$2 AND r.client='chat'
 ORDER BY created_at DESC LIMIT 40)t LEFT JOIN assistant_outcomes f ON f.plan_id=t.id AND f.conversation_id=$2`, p.user, p.conversation).Scan(&raw)
	if err != nil {
		return nil, err
	}
	var plans []map[string]json.RawMessage
	if err = json.Unmarshal(raw, &plans); err != nil {
		return nil, err
	}
	for _, plan := range plans {
		var f outcome
		if json.Unmarshal(plan["outcome"], &f) == nil && f.Plan != "" {
			plan["summary"], _ = json.Marshal(f.summary(p.lang))
		}
	}
	return json.Marshal(plans)
}

func (o observer) planStream(w http.ResponseWriter, r *http.Request, p principal) {
	ctx := r.Context()
	p.conversation = chi.URLParam(r, "id")
	token := sessionDigest(r)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	rc := http.NewResponseController(w)
	defer rc.SetWriteDeadline(time.Time{})
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	for {
		var ok bool
		if o.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM conversations c JOIN users u ON u.id=c.owner_id JOIN sessions s ON s.user_id=u.id WHERE c.id::text=$1 AND u.id=$2 AND u.username='admin' AND s.token_hash=$3 AND s.expires_at>now() AND c.updated_at>now()-$4::int*interval '1 day')`, p.conversation, p.user, token[:], retention()).Scan(&ok) != nil || !ok {
			return
		}
		data, err := o.planSnapshot(ctx, p)
		if err != nil {
			return
		}
		rc.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, err = fmt.Fprintf(w, "data: %s\n\n", data); err != nil || rc.Flush() != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
