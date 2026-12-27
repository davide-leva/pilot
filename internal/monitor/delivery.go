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
	"pilot/internal/settings"
	"regexp"
	"strings"
	"time"

	"pilot/internal/secrets"
)

var chatID = regexp.MustCompile(`^-?[0-9]+$`)
var botToken = regexp.MustCompile(`^[0-9]+:[a-zA-Z0-9_-]+$`)

func TelegramEnabled() bool { return chatID.MatchString(settings.Get("PILOT_TELEGRAM_CHAT_ID")) }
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
	payload := url.Values{"chat_id": {settings.Get("PILOT_TELEGRAM_CHAT_ID")}, "text": {message}}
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
		var msg, kind, severity, channel, resource string
		if e := db.QueryRowContext(ctx, `UPDATE monitor_events SET delivery='sending',attempted_at=now() WHERE id=(
 SELECT id FROM monitor_events WHERE delivery='queued' ORDER BY id FOR UPDATE SKIP LOCKED LIMIT 1)
 RETURNING id,message,kind,severity,channel,resource`).Scan(&id, &msg, &kind, &severity, &channel, &resource); e != nil {
			continue
		}
		label := "Allarme"
		if kind == "recovery" {
			label = "Rientro"
		}
		status := dispatch(ctx, v, id, channel, label, severity, msg, kind, resource)
		if _, e := db.ExecContext(ctx, "UPDATE monitor_events SET delivery=$1 WHERE id=$2", status, id); e != nil {
			log.Print("Esito notifica non registrato")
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
				available, measured := x["available"].(bool)
				if !measured {
					available = state == "up"
				}
				fmt.Fprintf(&out, "pilot_service_up{resource=%q} %d\n", x["id"], map[bool]int{true: 1}[available])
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

func destination(channel string) string {
	if channel != "Webhook" && channel != "Gotify" {
		return ""
	}
	raw := settings.Get("PILOT_" + strings.ToUpper(channel) + "_URL")
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")) {
		return ""
	}
	if channel == "Gotify" {
		return strings.TrimRight(raw, "/") + "/message"
	}
	return raw
}
func Enabled(channel string) bool { return destination(channel) != "" }
func dispatch(ctx context.Context, v *secrets.Vault, id int64, channel, label, severity, msg, kind, resource string) string {
	if channel == "Telegram" {
		return notify(ctx, v, label+" · "+severity+" · "+msg)
	}
	if !Enabled(channel) {
		return "failed"
	}
	token, e := v.NotificationToken(ctx, channel)
	defer clear(token)
	if e != nil || len(token) == 0 {
		return "failed"
	}
	return sendJSON(ctx, id, channel, label, severity, msg, kind, resource, string(token))
}
func sendJSON(ctx context.Context, id int64, channel, label, severity, msg, kind, resource, token string) string {
	payload := map[string]any{"title": label + " · " + severity, "message": msg, "id": id, "kind": kind, "severity": severity, "resource": resource}
	if channel == "Gotify" {
		payload = map[string]any{"title": label + " · " + severity, "message": msg, "priority": map[string]int{"Bassa": 2, "Media": 4, "Alta": 7, "Critica": 10}[severity]}
	}
	data, _ := json.Marshal(payload)
	req, e := http.NewRequestWithContext(ctx, "POST", destination(channel), strings.NewReader(string(data)))
	if e != nil {
		return "failed"
	}
	req.Header.Set("Content-Type", "application/json")
	if channel == "Gotify" {
		req.Header.Set("X-Gotify-Key", token)
	} else {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, e := client().Do(req)
	if e != nil {
		return "uncertain"
	}
	defer res.Body.Close()
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return "sent"
	}
	return "failed"
}

// TestChannel sends one explicit administrative test, outside the retry queue.
func TestChannel(ctx context.Context, v *secrets.Vault, channel string) string {
	return dispatch(ctx, v, 0, channel, "Pilot", "Bassa", "Prova notifiche", "test", "pilot")
}
