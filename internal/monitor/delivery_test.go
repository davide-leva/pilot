package monitor

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"pilot/internal/secrets"
	"pilot/internal/testdb"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestTelegramUsesVaultAndFixedDestination(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	if _, err := db.Exec("INSERT INTO users(username,password_hash) VALUES('admin','unused')"); err != nil {
		t.Fatal(err)
	}
	v, err := secrets.Open(ctx, db, filepath.Join(t.TempDir(), "key"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = v.Apply(ctx, 1, "", "create", secrets.Change{Ref: "secret://monitor/telegram", Value: "123:TEST_ONLY"})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PILOT_TELEGRAM_CHAT_ID", "-42")
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	calls := 0
	http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://api.telegram.org/bot123:TEST_ONLY/sendMessage" || r.FormValue("chat_id") != "-42" || r.FormValue("text") != "Test" {
			t.Fatal("unexpected Telegram request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	})
	if notify(ctx, v, "Test") != "sent" || calls != 1 {
		t.Fatal("delivery failed")
	}
}
func TestMetricsExport(t *testing.T) {
	var body string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/import/prometheus" || r.Method != "POST" {
			t.Error("wrong export endpoint")
		}
		data, _ := io.ReadAll(r.Body)
		body = string(data)
		w.WriteHeader(204)
	}))
	defer s.Close()
	t.Setenv("PILOT_VICTORIAMETRICS_URL", s.URL)
	exportMetrics(context.Background(), Resources{"host": {{"id": "1", "cpu": 30.0, "name": "private"}}})
	if body != "pilot_host_cpu{resource=\"1\"} 30\n" {
		t.Fatal(body)
	}
}

func TestChannelDispatchUsesOwnVaultEntry(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	if _, e := db.Exec("INSERT INTO users(username,password_hash) VALUES('admin','unused')"); e != nil {
		t.Fatal(e)
	}
	vault, e := secrets.Open(ctx, db, filepath.Join(t.TempDir(), "key"))
	if e != nil {
		t.Fatal(e)
	}
	for _, channel := range []string{"Webhook", "Gotify"} {
		key := "test-" + channel
		_, e = vault.Apply(ctx, 1, "", "create", secrets.Change{Ref: "secret://monitor/" + strings.ToLower(channel), Value: key})
		if e != nil {
			t.Fatal(e)
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if channel == "Webhook" && r.Header.Get("Authorization") != "Bearer "+key || channel == "Gotify" && r.Header.Get("X-Gotify-Key") != key {
				t.Error("wrong credential")
			}
			http.Redirect(w, r, "/other", 307)
		}))
		t.Setenv("PILOT_"+strings.ToUpper(channel)+"_URL", srv.URL)
		if dispatch(ctx, vault, 1, channel, "Allarme", "Alta", "prova", "alert", "service/1") != "failed" {
			t.Error("redirect")
		}
		srv.Close()
	}
}
