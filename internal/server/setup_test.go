package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pquerna/otp/totp"
	"pilot/internal/secrets"
	"pilot/internal/testdb"
)

func TestInitialSetup(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	v, err := secrets.Open(ctx, db, t.TempDir()+"/key")
	if err != nil {
		t.Fatal(err)
	}
	handler := Router(db, fstest.MapFS{}, nil, nil, v)
	post := func(path string, data object, token string, want int) map[string]any {
		t.Helper()
		buf, _ := json.Marshal(data)
		return call(t, handler, "POST", path, string(buf), token, want)
	}
	code := func() string {
		value, err := SetupCode(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	call(t, handler, "GET", "setup", "", "", 401)
	old := code()
	if _, err = db.Exec("UPDATE pilot_setup SET expires_at=now()"); err != nil {
		t.Fatal(err)
	}
	post("setup/prepare", object{"code": old}, "", 403)
	old = code()
	current := code()
	post("setup/prepare", object{"code": old}, "", 403)
	prepared := post("setup/prepare", object{"code": current}, "", 200)
	seed := prepared["seed"].(string)
	otp, err := totp.GenerateCode(seed, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	const password = "long-test-password"
	create := object{"code": current, "password": password, "otp": "wrong"}
	post("setup/admin", create, "", 400)
	create["otp"] = otp
	body, _ := json.Marshal(create)
	var wg sync.WaitGroup
	results := make(chan int, 2)
	for range 2 {
		wg.Go(func() {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/setup/admin", strings.NewReader(string(body))))
			results <- rec.Code
		})
	}
	wg.Wait()
	x, y := <-results, <-results
	if x+y != 603 || x != 200 && y != 200 {
		t.Fatalf("concurrent claims %d %d", x, y)
	}
	if _, err = SetupCode(ctx, db); err == nil {
		t.Fatal("setup reopened")
	}
	login := object{"username": "admin", "password": password, "otp": otp}
	post("login", login, "", 401)
	login["otp"] = prepared["recovery"].([]any)[0]
	token := post("login", login, "", 200)["token"].(string)
	post("login", login, "", 401)
	post("setup", object{"revision": 1, "next": 7}, token, 409)
	post("setup", object{"revision": 1, "next": 3, "skip": true}, token, 200)
	post("setup", object{"revision": 2, "next": 4}, token, 409)
	handler = Router(db, fstest.MapFS{}, nil, nil, v)
	state := call(t, handler, "GET", "setup", "", token, 200)
	if state["step"] != float64(3) || len(state["deferred"].([]any)) != 1 {
		t.Fatal("progress not restored")
	}
}

func TestSetupValidation(t *testing.T) {
	for _, in := range []setupOptions{
		{Section: "agent", Address: "localhost:8091;id"},
		{Section: "instance", Name: "Pilot", URL: "https://host", Timezone: "invalid/zone"},
		{Section: "channel", Channel: "Webhook", Destination: "https://user:pass@host"},
		{Section: "assistant", Provider: "openai", Model: "example", Limit: "0"},
		{Section: "assistant", Provider: "ollama", URL: "file:///etc", Model: "example"},
	} {
		if _, err := in.changes(); err == nil {
			t.Errorf("accepted invalid %s", in.Section)
		}
	}
}
