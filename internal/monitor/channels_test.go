package monitor

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExternalNotifications(t *testing.T) {
	for _, c := range []string{"Gotify", "Webhook"} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || body["message"] != "test" {
				t.Error("payload")
			}
			if c == "Gotify" && (r.URL.Path != "/message" || r.Header.Get("X-Gotify-Key") != "key" || body["priority"] != float64(10)) {
				t.Error("gotify")
			}
			if c == "Webhook" && (r.Header.Get("Authorization") != "Bearer key" || body["resource"] != "host/1") {
				t.Error("webhook")
			}
			w.WriteHeader(204)
		}))
		env := "PILOT_" + strings.ToUpper(c) + "_URL"
		t.Setenv(env, s.URL)
		if sendJSON(context.Background(), 1, c, "Allarme", "Critica", "test", "alert", "host/1", "key") != "sent" {
			t.Fatal(c)
		}
		s.Close()
		t.Setenv(env, "https://user:token@example.org")
		if Enabled(c) {
			t.Fatal("embedded credentials")
		}
	}
}
