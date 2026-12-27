package server

import "net/http"

func (a api) notifications(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := ctx.Value(userKey{})
	if r.Method == http.MethodPut {
		var in struct{ Through int64 }
		if !bodyJSON(w, r, &in) || in.Through < 1 {
			fail(w, 400, "Evento non valido")
			return
		}
		if _, err := a.db.ExecContext(ctx, `UPDATE users SET notifications_seen=greatest(notifications_seen,least($2,coalesce((SELECT max(id) FROM monitor_events),0))) WHERE id=$1`, user, in.Through); err != nil {
			unavailable(w)
			return
		}
	}
	var raw []byte
	if a.db.QueryRowContext(ctx, `SELECT coalesce(json_agg(e ORDER BY e.id DESC),'[]') FROM (SELECT id,message,kind,severity,resource,channel,delivery,occurred_at,id>(SELECT notifications_seen FROM users WHERE id=$1) AS unread FROM monitor_events ORDER BY id DESC LIMIT 100)e`, user).Scan(&raw) != nil {
		unavailable(w)
		return
	}
	w.Write(raw)
}
