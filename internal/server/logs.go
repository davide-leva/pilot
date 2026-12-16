package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"pilot/internal/logs"
)

const sourcesSQL = `SELECT a.host_id,source FROM agents a LEFT JOIN docker_environments d ON d.host_id=a.host_id AND d.local_id='local'
 CROSS JOIN LATERAL (SELECT 'host' AS source WHERE $3='' UNION ALL SELECT c->>'id' FROM jsonb_array_elements(d.containers) c WHERE d.available
 AND ($3='' OR (c->'labels'->>'com.docker.compose.project')||' / '||(c->'labels'->>'com.docker.compose.service')=$3)) src
 WHERE 'logs.v1'=ANY(a.capabilities) AND a.last_seen>now()-interval '30 seconds'
 AND ($1::bigint=0 OR a.host_id=$1) AND ($2='' OR source=$2)`

func (a api) logStream(b *logs.Broker) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		host, err := strconv.ParseInt(q.Get("host_id"), 10, 64)
		if q.Has("host_id") && (err != nil || host <= 0) {
			fail(w, 400, "Host non valido")
			return
		}
		source := q.Get("container_id")
		tail := 100
		if q.Has("tail") {
			tail, err = strconv.Atoi(q.Get("tail"))
			if err != nil || tail < 1 || tail > 100 && tail != 500 {
				fail(w, 400, "Numero di righe non valido")
				return
			}
		}
		if source != "" && host == 0 {
			fail(w, 400, "Host richiesto")
			return
		}
		if tail == 500 && !b.Archived() {
			fail(w, 409, "Storico non configurato")
			return
		}
		ctx := r.Context()
		digest := sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
		valid := func() bool {
			var ok bool
			return a.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=$1 AND s.expires_at>now() AND u.username='admin')`, digest[:]).Scan(&ok) == nil && ok
		}
		if !valid() {
			fail(w, 403, "Accesso ai log non autorizzato")
			return
		}
		rows, err := a.db.QueryContext(ctx, sourcesSQL, host, source, q.Get("compose"))
		if err != nil {
			unavailable(w)
			return
		}
		defer rows.Close()
		var keys []logs.Source
		pending := map[logs.Source]bool{}
		for rows.Next() {
			var k logs.Source
			if rows.Scan(&k.Host, &k.ID) != nil {
				unavailable(w)
				return
			}
			keys = append(keys, k)
			pending[k] = true
		}
		if rows.Err() != nil {
			unavailable(w)
			return
		}
		if len(keys) == 0 {
			fail(w, 404, "Sorgente non disponibile o agent offline")
			return
		}
		sub, closeSub := b.Subscribe(keys)
		defer closeSub()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("X-Accel-Buffering", "no")
		w.Header().Set("X-Pilot-Archive", strconv.FormatBool(b.Archived()))
		rc := http.NewResponseController(w)
		write := func(data any) bool {
			rc.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if data == nil {
				_, err = fmt.Fprint(w, ": live\n\n")
			} else {
				payload, _ := json.Marshal(data)
				_, err = fmt.Fprintf(w, "data: %s\n\n", payload)
			}
			return err == nil && rc.Flush() == nil
		}
		defer rc.SetWriteDeadline(time.Time{})
		if !write(nil) {
			return
		}
		var history []logs.Record
		if tail == 500 {
			history, err = b.History(ctx, keys)
			if !valid() {
				return
			}
			if err != nil {
				write(map[string]string{"warning": "Storico non disponibile. Mostro i log in diretta."})
			}
		}
		// Merge initial snapshots from all selected sources before limiting the
		// tail. No single noisy container should determine the replay order.
		ready := false
		flush := func() bool {
			ready = true
			slices.SortStableFunc(history, func(a, b logs.Record) int { return a.Timestamp.Compare(b.Timestamp) })
			seen := map[string]bool{}
			keep := []logs.Record{}
			for i := len(history) - 1; i >= 0 && len(keep) < tail; i-- {
				row := history[i]
				key := fmt.Sprintf("%d:%s:%s", row.Host, row.Container, row.ID)
				if !seen[key] {
					keep = append(keep, row)
					seen[key] = true
				}
			}
			for i := len(keep) - 1; i >= 0; i-- {
				if !write(keep[i]) {
					return false
				}
			}
			history = nil
			return true
		}
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		timeout := time.NewTimer(6 * time.Second)
		defer timeout.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-sub.Done:
				return
			case <-tick.C:
				if !valid() {
					write(map[string]bool{"expired": true})
					return
				}
				if !write(nil) {
					return
				}
			case <-timeout.C:
				if !ready {
					if !write(map[string]string{"warning": "Alcune sorgenti non rispondono."}) || !flush() {
						return
					}
					if len(pending) == len(keys) {
						return
					}
				}
			case event := <-sub.Events:
				if event.Initial {
					delete(pending, event.Source)
				}
				if event.Unavailable {
					if !write(map[string]any{"warning": "Sorgente non disponibile", "host_id": event.Source.Host, "container_id": event.Source.ID}) {
						return
					}
				}
				if ready {
					for _, rec := range event.Records {
						if !write(rec) {
							return
						}
					}
				} else {
					history = append(history, event.Records...)
					if len(history) > tail*2 {
						slices.SortStableFunc(history, func(a, b logs.Record) int { return a.Timestamp.Compare(b.Timestamp) })
						history = slices.Clone(history[len(history)-tail:])
					}
					if len(pending) == 0 && !flush() {
						return
					}
				}
			}
		}
	}
}
