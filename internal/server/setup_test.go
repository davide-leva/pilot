package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pquerna/otp/totp"
	"pilot/internal/agents"
	"pilot/internal/secrets"
	instance "pilot/internal/settings"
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

func TestOptionalOTP(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	v, err := secrets.Open(ctx, db, t.TempDir()+"/key")
	if err != nil {
		t.Fatal(err)
	}
	h := Router(db, fstest.MapFS{}, nil, nil, v)
	post := func(path string, data object, token string, want int) object {
		t.Helper()
		buf, _ := json.Marshal(data)
		return call(t, h, "POST", path, string(buf), token, want)
	}
	code, err := SetupCode(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	const password = "long-test-password"
	post("setup/prepare", object{"code": code}, "", 200)
	create := object{"code": code, "password": password}
	post("setup/admin", create, "", 400)
	create["skipOTP"] = true
	token := post("setup/admin", create, "", 200)["token"].(string)
	credentials := object{"username": "admin", "password": password}
	other := post("login", credentials, "", 200)["token"].(string)
	post("setup/mfa", object{"action": "prepare"}, "", 401)
	key := post("setup/mfa", object{"action": "prepare"}, token, 200)
	seed := key["seed"].(string)
	otp, err := totp.GenerateCode(seed, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	enable := object{"action": "enable", "password": password, "otp": otp}
	post("setup/mfa", enable, other, 409)
	if post("setup/mfa", enable, token, 200)["mfa"] != true {
		t.Fatal("OTP not enabled")
	}
	call(t, h, "GET", "session", "", other, 401)
	post("login", object{"username": "admin", "password": "wrong"}, "", 401)
	challenge := func() string {
		t.Helper()
		result := post("login", credentials, "", 202)
		if result["token"] != nil {
			t.Fatal("session before OTP")
		}
		return result["challenge"].(string)
	}
	c := challenge()
	call(t, h, "GET", "session", "", c, 401)
	verify := func(c, code string, status int) object {
		t.Helper()
		return post("login/otp", object{"challenge": c, "otp": code}, "", status)
	}
	verify(c, otp, 401)
	recovery := key["recovery"].([]any)
	session := verify(c, recovery[0].(string), 200)["token"].(string)
	call(t, h, "GET", "session", "", session, 200)
	verify(c, recovery[1].(string), 410)
	c = challenge()
	for range 4 {
		verify(c, recovery[0].(string), 401)
	}
	verify(c, "bad", 410)
	verify(c, recovery[1].(string), 410)
	c = challenge()
	if _, err = db.Exec("UPDATE login_challenges SET expires_at=now()"); err != nil {
		t.Fatal(err)
	}
	verify(c, recovery[1].(string), 410)
	c = challenge()
	next, err := totp.GenerateCode(seed, time.Now().Add(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	verify(c, next, 200)
	c = challenge()
	disable := object{"action": "disable", "password": password, "otp": "bad"}
	post("setup/mfa", disable, token, 403)
	disable["otp"] = recovery[1]
	disable["password"] = "wrong"
	post("setup/mfa", disable, token, 403)
	disable["password"] = password
	if post("setup/mfa", disable, token, 200)["mfa"] != false {
		t.Fatal("OTP still enabled")
	}
	verify(c, recovery[2].(string), 410)
	call(t, h, "GET", "session", "", session, 401)
	post("login", credentials, "", 200)
}

func TestAgentUpdateSettings(t *testing.T) {
	in := setupOptions{Section: "agent-updates", URL: "https://github.com/davide-leva/pilot/", Enabled: true}
	if _, err := in.changes(); err == nil {
		t.Fatal("automatic agent updates accepted")
	}
	in.Enabled = false
	values, err := in.changes()
	if err != nil || values["agent_upstream"] != "https://github.com/davide-leva/pilot" || len(values) != 1 {
		t.Fatal(values, err)
	}
	in.URL = "https://github.com@other.example/repo"
	if _, err := in.changes(); err == nil {
		t.Fatal("invalid upstream")
	}
}

func TestSetupChatPermissions(t *testing.T) {
	changes, err := (setupOptions{Section: "assistant", Provider: "guided"}).changes()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := changes["PILOT_AI_MODE"]; ok {
		t.Fatal("provider changed chat permissions")
	}
	instance.Publish(map[string]string{"PILOT_AI_MODE": "observer"})
	t.Cleanup(func() { instance.Publish(nil) })
	t.Setenv("PILOT_AI_MODE", "copilot")
	if !copilotEnabled() {
		t.Fatal("legacy setup locked the chat")
	}
	t.Setenv("PILOT_AI_MODE", "observer")
	instance.Publish(map[string]string{"PILOT_AI_MODE": "copilot"})
	if copilotEnabled() {
		t.Fatal("read-only server allowed operations")
	}
}

func TestAgentRegistrationToken(t *testing.T) {
	db := testdb.Open(t)
	v, err := secrets.Open(t.Context(), db, t.TempDir()+"/key")
	if err != nil {
		t.Fatal(err)
	}
	hub, rpc, err := agents.New(db, t.TempDir()+"/ca")
	if err != nil {
		t.Fatal(err)
	}
	defer rpc.Stop()
	h := Router(db, fstest.MapFS{}, hub, nil, v)
	const path = "agents/registration-token"
	for _, user := range []string{"admin", "viewer"} {
		hash := sha256.Sum256([]byte(user))
		_, err := db.Exec(`WITH u AS (INSERT INTO users(username,password_hash) VALUES($1,'test') RETURNING id)
			INSERT INTO sessions(token_hash,user_id,expires_at) SELECT $2,id,now()+interval '1 hour' FROM u`, user, hash[:])
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, method := range []string{"GET", "POST"} {
		call(t, h, method, path, "", "", 401)
		call(t, h, method, path, "", "viewer", 403)
	}
	get := func() string { return call(t, h, "GET", path, "", "admin", 200)["code"].(string) }
	first := get()
	if !strings.Contains(first, ".") || first != get() {
		t.Fatal("missing or unstable registration code")
	}
	next := call(t, h, "POST", path, "", "admin", 200)["code"].(string)
	if next == first || get() != next {
		t.Fatal("rotation failed")
	}
}
