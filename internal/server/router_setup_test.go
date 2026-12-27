package server

import (
	"bytes"
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"pilot/internal/secrets"
	"pilot/internal/testdb"
)

func TestRouterOrigin(t *testing.T) {
	for _, bad := range []string{"127.0.0.1", "169.254.169.254", "8.8.8.8", "http://user@192.168.1.1", "192.168.1.1:0", "192.168.1.1/path", "https://router.invalid"} {
		if routerOrigin(bad) != "" {
			t.Fatal(bad)
		}
	}
	if routerOrigin("192.168.1.1") != "http://192.168.1.1" || routerOrigin("https://10.0.0.1:8443/") != "https://10.0.0.1:8443" {
		t.Fatal("valid panel rejected")
	}
}

func TestRouterSetup(t *testing.T) {
	db := testdb.Open(t)
	v, err := secrets.Open(context.Background(), db, t.TempDir()+"/key")
	if err != nil {
		t.Fatal(err)
	}
	model := "Archer NX200"
	calls := 0
	h := api{db: db}.routerSetup(v, func(_ context.Context, l routerLogin) (routerInfo, error) {
		calls++
		if l.Password != "local-test-password" {
			return routerInfo{}, errors.New("denied")
		}
		if l.Username != "user" || l.URL != "http://192.168.1.1" {
			t.Fatal("bad login metadata")
		}
		return routerInfo{Model: model, Hardware: "V2", Firmware: "1.3.0"}, nil
	})
	post := func(body string, status int) string {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/setup/router", strings.NewReader(body))
		w := httptest.NewRecorder()
		h(w, r)
		if w.Code != status || strings.Contains(w.Body.String(), "local-test-password") || strings.Contains(w.Body.String(), "router_login") {
			t.Fatalf("invalid response, status %d want %d", w.Code, status)
		}
		return w.Body.String()
	}
	connect := `{"model":"tplink-archer-nx200","action":"connect","url":"192.168.1.1","password":"local-test-password","revision":1}`
	post(strings.Replace(connect, "nx200", "other", 1), 400)
	if !strings.Contains(post(connect, 200), "1.3.0") {
		t.Fatal("missing firmware")
	}
	post(connect, 409)
	if calls != 1 {
		t.Fatal("unexpected access")
	}
	var sealed []byte
	if db.QueryRow("SELECT router_login FROM pilot_setup").Scan(&sealed) != nil || len(sealed) == 0 || bytes.Contains(sealed, []byte("local-test-password")) {
		t.Fatal("password storage")
	}
	if _, err = v.OpenRouter("http://10.0.0.2", sealed); err == nil {
		t.Fatal("wrong origin accepted")
	}
	post(strings.Replace(strings.Replace(connect, "local-test-password", "invalid", 1), "revision\":1", "revision\":2", 1), 422)
	model = "NX2000"
	post(`{"model":"tplink-archer-nx200","action":"refresh","revision":2}`, 422)
	model = "NX200"
	post(`{"model":"tplink-archer-nx200","action":"refresh","revision":2}`, 200)
	ctx := context.Background()
	reads := 0
	reader := func(_ context.Context, l routerLogin, collect bool) (routerInfo, error) {
		reads++
		if !collect || l.Password != "local-test-password" {
			t.Fatal("missing saved login")
		}
		if reads > 1 {
			return routerInfo{}, errors.New("offline")
		}
		return routerInfo{Model: "Archer NX200", Inventory: []byte(`{"mobile":{"technology":"5G NR"}}`)}, nil
	}
	for _, manual := range []bool{false, false, true} {
		if err := syncRouter(ctx, db, v, manual, reader); err != nil {
			t.Fatal(err)
		}
	}
	if reads != 2 {
		t.Fatal("poll interval ignored")
	}
	status := api{db: db}.routerStatus(v)
	read := func() string {
		w := httptest.NewRecorder()
		status(w, httptest.NewRequest("GET", "/api/network/router", nil))
		if w.Code != 200 || strings.Contains(w.Body.String(), "password") || strings.Contains(w.Body.String(), "username") {
			t.Fatal("invalid router response", w.Code)
		}
		return w.Body.String()
	}
	if body := read(); !strings.Contains(body, "5G NR") || !strings.Contains(body, "offline") {
		t.Fatal("lost last measurement")
	}
	post(`{"model":"tplink-archer-nx200","action":"disconnect","revision":3}`, 200)
	if strings.Contains(read(), "5G NR") {
		t.Fatal("retained inventory")
	}
	var empty bool
	if db.QueryRow("SELECT router_login IS NULL AND router IS NULL FROM pilot_setup").Scan(&empty) != nil || !empty {
		t.Fatal("credentials retained")
	}
}

func TestFritzSetupAndPoll(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	v, err := secrets.Open(ctx, db, t.TempDir()+"/key")
	if err != nil {
		t.Fatal(err)
	}
	check := func(_ context.Context, l routerLogin) (routerInfo, error) {
		if l.Model != fritzModel || l.Username != "pilot.local" || l.Password != "local-test-password" || l.URL != "http://192.168.178.1:49000" {
			t.Fatal("wrong FRITZ!Box login")
		}
		return routerInfo{Model: "FRITZ!Box 7590 AX", Hardware: "FRITZ!Box 7590 AX", Firmware: "7.59"}, nil
	}
	handler := api{db: db}.routerSetup(v, check)
	post := func(body string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest("POST", "/api/setup/router", strings.NewReader(body)))
		if w.Code != status || strings.Contains(w.Body.String(), "local-test-password") {
			t.Fatal("unexpected response", w.Code)
		}
	}
	connect := `{"model":"avm-fritzbox","action":"connect","url":"192.168.178.1","username":"pilot.local","password":"local-test-password","revision":1}`
	post(strings.Replace(connect, "pilot.local", "", 1), 400)
	post(connect, 200)
	post(`{"model":"tplink-archer-nx200","action":"refresh","revision":2}`, 409)
	post(`{"model":"avm-fritzbox","action":"refresh","revision":2}`, 200)
	err = syncRouter(ctx, db, v, true, func(ctx context.Context, l routerLogin, collect bool) (routerInfo, error) {
		info, err := check(ctx, l)
		info.Inventory = []byte(`{"network":{"devices":[{"name":"Studio"}]}}`)
		return info, err
	})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	api{db: db}.routerStatus(v)(w, httptest.NewRequest("GET", "/api/network/router", nil))
	if !strings.Contains(w.Body.String(), "Studio") || strings.Contains(w.Body.String(), "pilot.local") {
		t.Fatal("invalid snapshot")
	}
	post(`{"model":"avm-fritzbox","action":"disconnect","revision":3}`, 200)
}
