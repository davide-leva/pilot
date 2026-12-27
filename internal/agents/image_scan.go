package agents

import (
	"context"
	"database/sql"
)

// The authenticated heartbeat is the scheduler. Only one request per Docker
// environment can be outstanding, shared by automatic and manual checks.
func (h *Hub) imageScan(ctx context.Context, host, completed int64, idle bool) (int64, error) {
	var request int64
	// A completed scan replaces successful checks and keeps the previous digest
	// for temporarily unreachable registries. Drop deleted container IDs here.
	// This cache is for display only; operations use the current inventory.
	err := h.db.QueryRowContext(ctx, `
 UPDATE docker_environments d SET
 scan_completed=CASE WHEN scan_requested=$2 THEN $2 ELSE scan_completed END,
 last_image_checks=CASE WHEN scan_requested=$2 THEN coalesce((
    SELECT jsonb_object_agg(c->>'id',CASE WHEN c#>>'{image_update,latest_version}' IS NOT NULL
      THEN c->'image_update' ELSE d.last_image_checks->(c->>'id') END)
    FROM jsonb_array_elements(d.containers) c
    WHERE c#>>'{image_update,latest_version}' IS NOT NULL OR d.last_image_checks ? (c->>'id')
 ),'{}') ELSE last_image_checks END
 WHERE host_id=$1 AND local_id='local' AND available AND scan_requested>scan_completed
 AND (scan_requested=$2 OR scan_requested_at>now()-interval '2 minutes')
 RETURNING CASE WHEN scan_requested>scan_completed THEN scan_requested ELSE 0 END`, host, completed).Scan(&request)
	if err != sql.ErrNoRows || !idle {
		return request, err
	}
	err = h.db.QueryRowContext(ctx, `
 UPDATE docker_environments SET scan_requested=scan_requested+1,scan_requested_at=now()
 WHERE host_id=$1 AND local_id='local' AND available AND jsonb_array_length(containers)>0
 AND (scan_requested_at IS NULL OR scan_requested_at<=now()-interval '10 minutes'
      OR (scan_requested>scan_completed AND scan_requested_at<=now()-interval '2 minutes'))
 RETURNING scan_requested`, host).Scan(&request)
	return request, err
}
