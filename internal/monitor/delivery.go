package monitor

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"pilot/internal/secrets"
)

var chatID = regexp.MustCompile(`^-?[0-9]+$`)
var botToken = regexp.MustCompile(`^[0-9]+:[a-zA-Z0-9_-]+$`)

func TelegramEnabled() bool { return chatID.MatchString(os.Getenv("PILOT_TELEGRAM_CHAT_ID")) }
func client() *http.Client {
	return &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
func notify(ctx context.Context, v *secrets.Vault, message string) string {
	if !TelegramEnabled() {
		return "failed"
	}
	token, e := v.TelegramToken(ctx)
	defer clear(token)
	if e != nil || !botToken.Match(token) {
		return "failed"
	}
	payload := url.Values{"chat_id": {os.Getenv("PILOT_TELEGRAM_CHAT_ID")}, "text": {message}}
	req, e := http.NewRequestWithContext(ctx, "POST", "https://api.telegram.org/bot"+string(token)+"/sendMessage", strings.NewReader(payload.Encode()))
	if e != nil {
		return "failed"
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, e := client().Do(req)
	if e != nil {
		return "uncertain"
	}
	defer res.Body.Close()
	var reply struct{ OK bool }
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&reply) != nil {
		return "uncertain"
	}
	if res.StatusCode == 200 && reply.OK {
		return "sent"
	}
	return "failed"
}

// sendMessage has no idempotency key. Never replay a delivery after a lost
// acknowledgement. Keep the uncertain result visible in the panel.
func deliver(ctx context.Context, db *sql.DB, v *secrets.Vault) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if _, e := db.ExecContext(ctx, "UPDATE monitor_events SET delivery='uncertain' WHERE delivery='sending' AND attempted_at<now()-interval '1 minute'"); e != nil {
			continue
		}
		var id int64
		var msg, kind, severity string
		if e := db.QueryRowContext(ctx, `UPDATE monitor_events SET delivery='sending',attempted_at=now() WHERE id=(
 SELECT id FROM monitor_events WHERE delivery='queued' ORDER BY id FOR UPDATE SKIP LOCKED LIMIT 1)
 RETURNING id,message,kind,severity`).Scan(&id, &msg, &kind, &severity); e != nil {
			continue
		}
		label := "Allarme"
		if kind == "recovery" {
			label = "Rientro"
		}
		status := notify(ctx, v, label+" · "+severity+" · "+msg)
		if _, e := db.ExecContext(ctx, "UPDATE monitor_events SET delivery=$1 WHERE id=$2", status, id); e != nil {
			log.Print("Esito Telegram non registrato")
		}
	}
}

func exportMetrics(ctx context.Context, resources Resources) {
	endpoint := strings.TrimRight(os.Getenv("PILOT_VICTORIAMETRICS_URL"), "/")
	if endpoint == "" {
		return
	}
	var out strings.Builder
	for group, items := range resources {
		for _, x := range items {
			for _, key := range []string{"cpu", "memory", "disk", "offline", "ram", "expiry"} {
				if n, ok := x[key].(float64); ok {
					fmt.Fprintf(&out, "pilot_%s_%s{resource=%q} %g\n", group, key, x["id"], n)
				}
			}
			if state, ok := x["status"].(string); ok {
				fmt.Fprintf(&out, "pilot_service_up{resource=%q} %d\n", x["id"], map[bool]int{true: 1}[state == "up"])
			}
		}
	}
	if out.Len() == 0 {
		return
	}
	req, e := http.NewRequestWithContext(ctx, "POST", endpoint+"/api/v1/import/prometheus", strings.NewReader(out.String()))
	if e != nil {
		return
	}
	req.Header.Set("Content-Type", "text/plain")
	res, e := client().Do(req)
	if e != nil {
		log.Print("VictoriaMetrics non raggiungibile")
		return
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		log.Print("VictoriaMetrics: campione rifiutato")
	}
}
