package server

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"pilot/internal/catalog"
	"pilot/internal/projects"
	"pilot/internal/secrets"
	instance "pilot/internal/settings"
	"pilot/internal/testdb"
)

func TestCreateAndPublishService(t *testing.T) {
	db := testdb.Open(t)
	ctx := context.Background()
	defer instance.Publish(nil)
	t.Setenv("PILOT_PROVIDER_WRITES", "0")
	t.Setenv("PILOT_SERVICE_PUBLISH_ORIGIN", "")
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(Bootstrap(ctx, db, "test-publish-password"))
	v, err := secrets.Open(ctx, db, t.TempDir()+"/key")
	check(err)
	h := Router(db, fstest.MapFS{}, nil, nil, v)
	token := call(t, h, "POST", "login", `{"username":"admin","password":"test-publish-password"}`, "", 200)["token"].(string)
	post := func(path, body string, status int) object {
		t.Helper()
		return call(t, h, "POST", path, body, token, status)
	}
	const zone = "0123456789abcdef0123456789abcdef"
	const panel = "http://admin.example.net:81"
	const ip = "10.0.5.123"
	var routes, records []object
	var idOffset int
	techRecords := []object{}
	const tech = "https://dns.example.org"
	var replacement object
	var writes []string
	var deletes []string
	denyProxyDelete := false
	var changes []object
	denyEdit := false
	dnsFailure := 0
	dnsReads := 0
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = zoneTransport(func(r *http.Request) (*http.Response, error) {
		path := r.URL.Scheme + "://" + r.URL.Host + r.URL.Path
		status := 200
		var out any = []object{}
		var input object
		if r.URL.Host == "dns.example.org" {
			if r.PostFormValue("token") != "tech-test" || r.FormValue("zone") != "example.org" {
				t.Fatal("wrong Technitium credential or zone")
			}
			switch path {
			case tech + "/api/zones/records/get":
				out = object{"status": "ok", "response": object{"zone": object{"type": "Forwarder", "name": "example.org"}, "records": techRecords}}
			case tech + "/api/zones/records/add":
				writes = append(writes, "tech")
				techRecords = append(techRecords, object{"name": r.FormValue("domain"), "type": r.FormValue("type"), "ttl": 300, "comments": r.FormValue("comments"), "rData": object{"ipAddress": r.FormValue("ipAddress")}})
				out = object{"status": "ok"}
			default:
				t.Fatal(path)
			}
			raw, _ := json.Marshal(out)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
		}
		if r.Method == "POST" || r.Method == "PUT" {
			check(json.NewDecoder(r.Body).Decode(&input))
		}
		switch path {
		case "https://acme-v02.api.letsencrypt.org/directory":
			status = 403
		case panel + "/api/tokens":
			out = object{"token": "test-login"}
		case panel + "/api/nginx/certificates/99":
			if r.Method != "GET" {
				t.Fatal("overwriting replaced certificate")
			}
			out = object{"id": 99, "provider": "letsencrypt", "domain_names": []string{"old.example.org"}}
		case panel + "/api/nginx/certificates/5":
			if r.Method != "GET" {
				t.Fatal("modified original certificate")
			}
			out = object{"id": 5, "provider": "letsencrypt", "domain_names": []string{"*.example.org"}}
		case panel + "/api/nginx/certificates/6":
			if r.Method != "GET" {
				t.Fatal("unnecessary issuance")
			}
			out = replacement
		case panel + "/api/nginx/certificates":
			out = []object{{"id": 5, "domain_names": []string{"*.example.org"}, "expires_on": "2099-01-01 10:00:00"}}
			if replacement != nil {
				out = append(out.([]object), replacement)
			}
		case panel + "/api/nginx/redirection-hosts", panel + "/api/nginx/streams":
		case panel + "/api/nginx/proxy-hosts":
			if r.Method == "POST" {
				if input["forward_host"] != "10.20.1.2" || input["forward_port"] != float64(8080) || input["certificate_id"] != float64(5) || input["allow_websocket_upgrade"] != true {
					t.Fatal(input)
				}
				writes = append(writes, "npm")
				input["id"] = idOffset + len(routes) + 1
				input["enabled"] = true
				if !strings.Contains(fmt.Sprint(input["advanced_config"]), "maintenance-events") {
					t.Fatal("missing live listener")
				}
				input["meta"] = object{"nginx_online": true}
				routes = append(routes, input)
				out = input
			} else if len(routes) > 0 {
				out = routes
			}
		case panel + "/api/nginx/proxy-hosts/1":
			if r.Method == "DELETE" {
				deletes = append(deletes, "npm")
				if denyProxyDelete {
					status = 403
					break
				}
				routes = routes[1:]
				out = true
				break
			}
			if r.Method == "PUT" {
				changes = append(changes, input)
				if denyEdit {
					status = 403
					break
				}
				for key, value := range input {
					routes[0][key] = value
				}
			}
			out = routes[0]
		case catalog.Cloudflare + "/zones/" + zone + "/dns_records/" + fmt.Sprintf("%032x", 1):
			if r.Method == "DELETE" {
				deletes = append(deletes, "dns")
				records = records[1:]
				out = object{"success": true, "result": object{"id": fmt.Sprintf("%032x", 1)}}
				break
			}
			if len(records) == 0 || records[0]["id"] != fmt.Sprintf("%032x", 1) {
				status = 404
				break
			}
			out = object{"success": true, "result": records[0]}
		case catalog.Cloudflare + "/zones":
			out = object{"success": true, "result": []object{{"id": zone, "name": "example.org"}}}
		case catalog.Cloudflare + "/zones/" + zone + "/dns_records":
			if r.Method == "POST" {
				if input["content"] != ip || input["type"] != "A" || input["proxied"] != false || input["name"] != "manual.example.org" && input["name"] != routes[len(routes)-1]["domain_names"].([]any)[0] {
					t.Fatal(input)
				}
				writes = append(writes, "dns")
				if dnsFailure != 0 {
					status = dnsFailure
					break
				}
				input["id"] = fmt.Sprintf("%032x", idOffset+len(records)+1)
				records = append(records, input)
				out = object{"success": true, "result": input}
			} else {
				dnsReads++
				out = object{"success": true, "result": append([]object{}, records...), "result_info": object{"page": 1, "total_count": len(records)}}
			}
		default:
			t.Fatal("unexpected provider request", path)
		}
		raw, _ := json.Marshal(out)
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(string(raw)))}, nil
	})
	post("setup/provider-check", `{"kind":"npm","url":"http://admin.example.net:81","email":"a@example.net","password":"secret","revision":1}`, 200)
	post("setup/provider-check", `{"kind":"cloudflare","zone":"example.org","token":"test","revision":2}`, 200)
	post("services", `{"name":"Missing IP","domain":"test.example.org","upstream":"http://10.20.1.2:8080"}`, 409)
	if len(writes) != 0 {
		t.Fatal("provider changed without a configured proxy IP")
	}
	post("setup/options", `{"section":"proxy","address":"10.0.5.123:81","revision":3}`, 400)
	post("setup/options", `{"section":"proxy","address":"10.0.5.123","revision":3}`, 200)
	check(instance.Load(ctx, db))
	if instance.Get("PILOT_PROXY_IP") != ip || catalog.Writable(panel) || catalog.Writable(catalog.Cloudflare) {
		t.Fatal("proxy setting or permissions")
	}
	var revision string
	check(db.QueryRow("SELECT revision FROM providers WHERE kind='npm'").Scan(&revision))
	preview := func(domain string, status int) {
		post("reconcile/resources/plan", fmt.Sprintf(`{"revision":%q,"kind":"certs","action":"create","item":{"domain":%q}}`, revision, domain), status)
	}
	preview("*.sub.example.org", 200)
	preview("otherexample.org", 409)
	var sid int64
	check(db.QueryRow(`INSERT INTO services(name,domain,upstream,tls,websocket) VALUES('Deep','deep.app.example.org','http://web:80',true,false) RETURNING id`).Scan(&sid))
	path := fmt.Sprintf("services/%d/publish", sid)
	plan := post(path, "{}", 200)
	var accounts int
	check(db.QueryRow("SELECT count(*) FROM acme_account").Scan(&accounts))
	if plan["preview"].(map[string]any)["issue_dns01"] != true || accounts != 0 || len(writes) != 0 {
		t.Fatal("unsafe DNS-01 preview", plan)
	}
	post(path, fmt.Sprintf(`{"plan":%q}`, plan["plan"]), 409)
	check(db.QueryRow("SELECT count(*) FROM acme_account").Scan(&accounts))
	if accounts != 1 || len(writes) != 0 {
		t.Fatal("failed order should stop publication")
	}
	account, err := v.ACMEAccount(ctx)
	check(err)
	again, err := v.ACMEAccount(ctx)
	check(err)
	if !account.Equal(again) {
		t.Fatal("ACME account changed")
	}
	_, err = db.Exec("DELETE FROM services WHERE id=$1", sid)
	check(err)
	_, err = db.Exec("INSERT INTO dns01_certificates VALUES($1,'old.example.org',99,'changed',now(),now())", panel)
	check(err)
	renewDue(ctx, db, v)
	var backedOff bool
	check(db.QueryRow("SELECT next_attempt>now()+interval '5 hours' FROM dns01_certificates WHERE certificate_id=99").Scan(&backedOff))
	if !backedOff || len(writes) != 0 {
		t.Fatal("unsafe renewal")
	}
	const fields = `"upstream":"http://10.20.1.2:8080","tls":true,"websocket":true`
	before := dnsReads
	result := post("services", `{"name":"App","domain":"app.example.org","paths":[{"path":"/api","upstream":"https://backend"}],`+fields+`}`, 200)
	appID := int64(result["id"].(float64))
	locations := routes[0]["locations"].([]any)
	if len(locations) != 1 {
		t.Fatal(locations)
	}
	loc := locations[0].(map[string]any)
	if loc["path"] != "/api" || loc["forward_host"] != "backend" || loc["forward_port"] != float64(443) || loc["forward_scheme"] != "https" {
		t.Fatal(loc)
	}

	if dnsReads != before+1 || result["published"] != true || strings.Join(writes, ",") != "npm,dns" {
		t.Fatal(result, writes)
	}
	_, err = db.Exec(`INSERT INTO hosts(hostname) VALUES('box'); INSERT INTO agents(id,host_id,certificate_hash,last_seen) VALUES('agent',1,'hash',now());
 INSERT INTO docker_environments(host_id,local_id,available,collected_at,containers) VALUES(1,'local',true,now(),'[{"id":"abc","names":["/box"]}]')`)
	check(err)
	dnsFailure = 403
	result = post("services", `{"name":"Box","domain":"box.example.org","docker_env_id":1,"docker_container_id":"abc",`+fields+`}`, 200)
	if result["published"] != false || result["publication_error"] == nil || len(routes) != 2 {
		t.Fatal(result)
	}
	var healthy bool
	check(db.QueryRow("SELECT healthy FROM providers WHERE kind='cloudflare'").Scan(&healthy))
	if !healthy || !strings.Contains(fmt.Sprint(result["publication_error"]), "DNS Edit") {
		t.Fatal("wrong status after forbidden write", result)
	}
	dnsFailure = 0
	path = fmt.Sprintf("services/%.0f/publish", result["id"])
	plan = post(path, "{}", 200)
	result = post(path, fmt.Sprintf(`{"plan":%q}`, plan["plan"]), 200)
	if result["published"] != true || strings.Join(writes, ",") != "npm,dns,npm,dns,dns" {
		t.Fatal(result, writes)
	}
	var count int
	check(db.QueryRow("SELECT count(*) FROM resource_bindings WHERE service_id IS NOT NULL").Scan(&count))
	if count != 4 {
		t.Fatal(count)
	}
	records = append(records, object{"id": "existing", "type": "A", "content": "10.20.0.1", "name": "conflict.example.org"})
	post("services", `{"name":"Conflict","domain":"conflict.example.org",`+fields+`}`, 409)
	if len(writes) != 5 {
		t.Fatal("conflicting record overwritten")
	}
	check(db.QueryRow("SELECT count(*) FROM services").Scan(&count))
	if count != 2 {
		t.Fatal("conflict left an unpublished service")
	}
	dnsFailure = 503
	result = post("services", `{"name":"Slow","domain":"slow.example.org",`+fields+`}`, 200)
	if result["published"] != false || strings.Contains(fmt.Sprint(result["publication_error"]), "DNS Edit") || len(writes) != 7 {
		t.Fatal("incorrect diagnosis or duplicate write", result, writes)
	}
	check(db.QueryRow("SELECT healthy FROM providers WHERE kind='cloudflare'").Scan(&healthy))
	if healthy {
		t.Fatal("unconfirmed write left inventory writable")
	}
	refreshProvider(ctx, db, v, "cloudflare")
	check(db.QueryRow("SELECT healthy FROM providers WHERE kind='cloudflare'").Scan(&healthy))
	if !healthy || len(writes) != 7 {
		t.Fatal("inventory did not recover with reads alone", writes)
	}
	edit := func(origin string, tls, ws bool, status int) {
		t.Helper()
		call(t, h, "PUT", fmt.Sprintf("services/%d", appID), fmt.Sprintf(`{"name":"App","domain":"app.example.org","upstream":%q,"tls":%t,"websocket":%t}`, origin, tls, ws), token, status)
	}
	const updated = "https://10.20.1.2:8080"
	before = dnsReads
	edit(updated, true, true, 200)
	edit(updated, true, true, 200)
	check(SyncServiceProxy(ctx, db, v, 1, appID))
	if len(changes) != 1 || len(changes[0]) != 1 || changes[0]["forward_scheme"] != "https" || routes[0]["certificate_id"] != float64(5) || dnsReads != before || len(writes) != 7 {
		t.Fatal("wrong service update", changes, writes)
	}
	var desired string
	check(db.QueryRow("SELECT desired->>'upstream' FROM resource_bindings WHERE service_id=$1 AND kind='routes'", appID).Scan(&desired))
	if desired != updated {
		t.Fatal("stale binding", desired)
	}
	denyEdit = true
	edit("https://10.20.1.2:8006", true, true, 409)
	var saved string
	check(db.QueryRow("SELECT upstream FROM services WHERE id=$1", appID).Scan(&saved))
	if saved != updated || routes[0]["forward_port"] != float64(8080) {
		t.Fatal("failed update committed")
	}
	denyEdit = false
	routes[0]["domain_names"] = []any{"app.example.org", "shared.example.org"}
	edit("https://10.20.1.2:8006", true, true, 409)
	routes[0]["domain_names"] = []any{"app.example.org"}
	routes[0]["forward_port"] = float64(9000)
	edit("https://10.20.1.2:8006", true, true, 409)
	if len(changes) != 2 {
		t.Fatal("overwrote a shared or changed proxy")
	}
	routes[0]["forward_port"] = float64(8080)
	edit(updated, false, false, 200)
	if routes[0]["certificate_id"] != float64(0) || routes[0]["ssl_forced"] != false || routes[0]["allow_websocket_upgrade"] != false {
		t.Fatal("inconsistent TLS or WebSocket settings")
	}
	edit(updated, true, true, 200)
	if routes[0]["certificate_id"] != float64(5) || routes[0]["ssl_forced"] != true || len(changes) != 4 {
		t.Fatal("missing wildcard certificate", changes)
	}

	maintenance := func(revision, minutes int, want string) {
		t.Helper()
		call(t, h, "PUT", "monitor", fmt.Sprintf(`{"revision":%d,"service_id":%d,"minutes":%d,"maintenance_countdown":12}`, revision, appID, minutes), token, 200)
		var page string
		check(db.QueryRow("SELECT maintenance_page FROM services WHERE id=$1", appID).Scan(&page))
		if page != want {
			t.Fatal("wrong page state", page, want)
		}
	}
	maintenance(1, 30, "on")
	if !strings.Contains(fmt.Sprint(routes[0]["advanced_config"]), "Torniamo tra poco") || !strings.Contains(fmt.Sprint(routes[0]["advanced_config"]), "data: on:12") {
		t.Fatal("missing artwork page")
	}
	_, err = db.Exec(`INSERT INTO deployments(id,project,scope,host_id,stack,plan,state) VALUES('00000000-0000-0000-0000-000000000001','demo','demo',1,'demo','{}','running')`)
	check(err)
	x := executor{api: api{db: db}, vault: v}
	end, e := x.deployMaintenance(ctx, "00000000-0000-0000-0000-000000000001", projects.Connector{Domain: "app.example.org"}, 1)
	check(e)
	maintenance(2, 0, "on")
	end()
	if !strings.Contains(fmt.Sprint(routes[0]["advanced_config"]), "data: off") || routes[0]["certificate_id"] != float64(5) || routes[0]["forward_scheme"] != "https" {
		t.Fatal("failed to restore after deploy")
	}
	maintenance(3, 1, "on")
	_, err = db.Exec("UPDATE services SET maintenance_until=now()-interval '1 second' WHERE id=$1", appID)
	check(err)
	x.syncMaintenance(ctx, appID)
	if !strings.Contains(fmt.Sprint(routes[0]["advanced_config"]), "data: off") {
		t.Fatal("expired page still present")
	}
	routes[0]["advanced_config"] = "custom"
	maintenance(4, 10, "error")
	maintenance(5, 0, "off")
	if routes[0]["advanced_config"] != "custom" {
		t.Fatal("overwrote custom configuration")
	}
	routes[0]["advanced_config"] = ""
	x.syncMaintenance(ctx, appID)
	remove := func(status int) {
		t.Helper()
		call(t, h, "DELETE", fmt.Sprintf("services/%d", appID), "", token, status)
	}
	routes[0]["domain_names"] = []any{"app.example.org", "shared.example.org"}
	remove(409)
	routes[0]["domain_names"] = []any{"app.example.org"}
	routes[0]["locations"] = []any{object{"path": "/custom"}}
	remove(409)
	routes[0]["locations"] = locations
	records[0]["content"] = "10.0.5.222"
	remove(409)
	records[0]["content"] = ip
	if len(deletes) > 0 {
		t.Fatal("deleted before checking both providers", deletes)
	}
	denyProxyDelete = true
	remove(409)
	check(db.QueryRow("SELECT count(*) FROM services s JOIN resource_bindings b ON b.service_id=s.id WHERE s.id=$1 AND b.created_by_service AND b.kind='routes'", appID).Scan(&count))
	if count != 1 || strings.Join(deletes, ",") != "dns,npm" || len(records) != 2 {
		t.Fatal("lost service or failed to clean DNS", count, deletes)
	}
	check(db.QueryRow("SELECT count(*) FROM resource_bindings WHERE service_id=$1", appID).Scan(&count))
	if count != 1 {
		t.Fatal("stale DNS binding after partial failure")
	}
	denyProxyDelete = false
	remove(200)
	remove(404)
	check(db.QueryRow("SELECT count(*) FROM services WHERE id=$1", appID).Scan(&count))
	if count != 0 || strings.Join(deletes, ",") != "dns,npm,npm" || len(routes) != 2 || len(records) != 2 {
		t.Fatal("unexpected cleanup", deletes)
	}
	check(db.QueryRow("SELECT count(*) FROM providers WHERE healthy AND (snapshot::text LIKE '%app.example.org%')").Scan(&count))
	if count != 0 {
		t.Fatal("stale inventory after removal")
	}
	// Existing matching resources were not created by this service.
	routes = append(routes, object{"id": 99, "domain_names": []any{"external.example.org"}, "enabled": true, "forward_scheme": "http", "forward_host": "10.20.1.2", "forward_port": 8080, "certificate_id": 5, "allow_websocket_upgrade": true})
	records = append(records, object{"id": fmt.Sprintf("%032x", 99), "type": "A", "content": ip, "name": "external.example.org", "ttl": 300, "proxied": false})
	external := post("services", `{"name":"External","domain":"external.example.org",`+fields+`}`, 200)
	call(t, h, "DELETE", fmt.Sprintf("services/%.0f", external["id"]), "", token, 200)
	if len(deletes) != 3 || len(routes) != 3 || len(records) != 3 {
		t.Fatal("removed external resources")
	}

	t.Run("full chat creates a single Docker service owning both resources", func(t *testing.T) {
		dnsFailure = 0
		t.Setenv("PILOT_AI_MODE", "copilot")
		t.Setenv("PILOT_AI_ENABLED", "1")
		p := principal{user: 1, client: "chat", view: strings.Repeat("a", 32), allow: adminGrants()}
		p.allow["dns:plan"] = []string{"*"}
		p.allow["proxy:plan"] = []string{"*"}
		check(db.QueryRow("INSERT INTO conversations(owner_id,title) VALUES(1,'test') RETURNING id").Scan(&p.conversation))
		_, err := db.Exec("INSERT INTO sessions(token_hash,user_id,expires_at) VALUES($1,1,now()+interval '1 hour')", p.session[:])
		check(err)
		o := observer{api: api{db: db}, vault: v}
		args := json.RawMessage(`{"resource":"photos.example.org","name":"Photos","docker_env_id":1,"docker_container_id":"abc",` + fields + `}`)
		if _, err := o.read(ctx, p, "service_create", args); err != deniedRead {
			t.Fatal(err)
		}
		p.allow["console:session"] = []string{"*"}
		p.terminal = &consoleGrant{registry: &consoleRegistry{db: db}, view: p.view, user: 1, conversation: p.conversation, ctx: ctx, expires: time.Now().Add(time.Minute)}
		p.terminal.seen.Store(time.Now().UnixMilli())
		task := &chatTask{}
		n := len(writes)
		obs, err := o.read(context.WithValue(ctx, taskKey{}, task), p, "service_create", args)
		if err != nil || len(obs.Items) != 1 || obs.Items[0]["published"] != true || strings.Join(writes[n:], ",") != "npm,dns" || len(task.snapshot().Actions) != 2 {
			t.Fatal(err, obs, writes, task.snapshot())
		}
		var bindings int
		check(db.QueryRow("SELECT count(*) FROM services s JOIN resource_bindings b ON b.service_id=s.id WHERE s.domain='photos.example.org' AND s.docker_container_id='abc' AND b.created_by_service").Scan(&bindings))
		if bindings != 2 {
			t.Fatal(bindings)
		}
		obs, err = o.read(ctx, p, "service_create", args)
		if err != nil || obs.Items[0]["state"] != "blocked" || len(writes) != n+2 {
			t.Fatal("duplicate service", err, obs)
		}
	})

	// Resume a migration after the new upload has already been registered.
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	leaf := server.Certificate()
	replacement = object{"id": 6, "provider": "other", "domain_names": []string{"*.example.org"}, "expires_on": "2099-01-01 10:00:00", "meta": object{"certificate": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw}))}}
	_, err = db.Exec("INSERT INTO dns01_certificates VALUES($1,'*.example.org',6,$2,now()+interval '60 days',now()+interval '30 days')", panel, (catalog.Bundle{Leaf: leaf}).Fingerprint())
	check(err)
	routes = []object{}
	for i, name := range []string{"site.example.org", "deep.site.example.org", "custom.example.org"} {
		route := object{"id": i + 1, "enabled": true, "domain_names": []string{name}, "forward_scheme": "http", "forward_host": "web", "forward_port": 80, "certificate_id": 5, "meta": object{"nginx_online": true}}
		if i == 2 {
			route["advanced_config"] = "private"
		}
		routes = append(routes, route)
	}
	post("providers/npm/sync", "{}", 200)
	check(db.QueryRow("SELECT revision FROM providers WHERE kind='npm'").Scan(&revision))
	post("resources/certs/adopt", fmt.Sprintf(`{"revision":%q,"key":"5/*.example.org"}`, revision), 200)
	body := fmt.Sprintf(`{"revision":%q,"kind":"certs","action":"migrate","item":{"key":"5/*.example.org"}}`, revision)
	n := len(changes)
	migration := post("reconcile/resources/plan", body, 200)
	impact := migration["migration"].(map[string]any)
	if len(changes) != n || len(impact["routes"].([]any)) != 1 || len(impact["skipped"].([]any)) != 2 {
		t.Fatal(impact)
	}
	confirm := fmt.Sprintf(`{"id":%q}`, migration["id"])
	routes[0]["certificate_id"] = 7
	post("reconcile/resources/confirm", confirm, 409)
	routes[0]["certificate_id"] = 5
	post("reconcile/resources/confirm", confirm, 200)
	post("reconcile/resources/confirm", confirm, 409)
	if len(changes) != n+1 || len(changes[n]) != 1 || routes[0]["certificate_id"] != float64(6) || routes[1]["certificate_id"] != 5 || routes[2]["certificate_id"] != 5 {
		t.Fatal("wrong migration scope", changes)
	}
	state, err := panelAdapter(ctx, db, panel, "test-login").NPM(ctx)
	check(err)
	test := catalog.Publication{Domain: "new.example.org", Target: ip, Upstream: "http://web", TLS: true}
	check(test.Inspect(nil, state))
	if test.Certificate != 6 {
		t.Fatal("old certificate selected")
	}

	t.Run("split and shared DNS scopes", func(t *testing.T) {
		replacement = nil
		idOffset = 100
		routes = nil
		records = nil
		var setup int64
		check(db.QueryRow("SELECT revision FROM pilot_setup").Scan(&setup))
		post("setup/provider-check", fmt.Sprintf(`{"revision":%d,"kind":"technitium","url":%q,"zone":"example.org","token":"tech-test","scopes":{"domain":true,"acme":false}}`, setup, tech), 200)
		scope := func(domain bool) {
			var rev string
			check(db.QueryRow("SELECT p.revision,s.revision FROM providers p CROSS JOIN pilot_setup s WHERE kind='cloudflare'").Scan(&rev, &setup))
			body := fmt.Sprintf(`{"kind":"cloudflare","scopesOnly":true,"revision":%d,"providerRevision":%q,"scopes":{"domain":%t,"acme":true}}`, setup, rev, domain)
			post("setup/provider-check", body, 200)
			post("setup/provider-check", body, 409)
		}
		scope(false)
		acme, err := dnsTargets(ctx, db, "*.example.org", true)
		check(err)
		if len(acme) != 1 || acme[0].Provider != "cloudflare" {
			t.Fatal(acme)
		}
		publish := func(name, want string) {
			writes = nil
			result := post("services", `{"name":"`+name+`","domain":"`+name+`.example.org",`+fields+`}`, 200)
			if result["published"] != true || strings.Join(writes, ",") != want {
				t.Fatal(result, writes)
			}
			var count int
			check(db.QueryRow("SELECT count(*) FROM resource_bindings WHERE service_id=$1 AND created_by_service", int64(result["id"].(float64))).Scan(&count))
			if count != len(writes) {
				t.Fatal(count, writes)
			}
		}
		publish("private", "npm,tech")
		scope(true)
		publish("both", "npm,dns,tech")
		req := httptest.NewRequest("GET", "/api/resources/records", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var entries []struct{ Provider, Name string }
		check(json.Unmarshal(w.Body.Bytes(), &entries))
		if len(entries) != 3 || entries[0].Provider != "cloudflare" || entries[2].Provider != "technitium" || entries[0].Name != entries[1].Name && entries[0].Name != entries[2].Name {
			t.Fatal(entries)
		}
		staticPlan := func() object {
			var rev string
			check(db.QueryRow("SELECT revision FROM providers WHERE kind='technitium'").Scan(&rev))
			return post("reconcile/resources/plan", fmt.Sprintf(`{"revision":%q,"kind":"records","action":"create","item":{"record_type":"A","name":"manual.example.org","value":%q,"ttl":1}}`, rev, ip), 200)
		}
		writes = nil
		stale := staticPlan()
		scope(false)
		post("reconcile/resources/confirm", fmt.Sprintf(`{"id":%q}`, stale["id"]), 409)
		if len(writes) != 0 {
			t.Fatal("stale plan wrote records")
		}
		scope(true)
		plan := staticPlan()
		post("reconcile/resources/confirm", fmt.Sprintf(`{"id":%q}`, plan["id"]), 200)
		var bindings int
		check(db.QueryRow("SELECT count(*) FROM resource_bindings WHERE desired->>'name'='manual.example.org' AND service_id IS NULL").Scan(&bindings))
		if bindings != 2 {
			t.Fatal(bindings, writes)
		}
		dnsFailure = 403
		writes = nil
		partial := post("services", `{"name":"Partial","domain":"partial.example.org",`+fields+`}`, 200)
		if partial["published"] != false || strings.Join(writes, ",") != "npm,dns,tech" {
			t.Fatal(partial, writes)
		}
		dnsFailure = 0
		retryPath := fmt.Sprintf("services/%.0f/publish", partial["id"])
		retry := post(retryPath, "{}", 200)
		writes = nil
		post(retryPath, fmt.Sprintf(`{"plan":%q}`, retry["plan"]), 200)
		if strings.Join(writes, ",") != "dns" {
			t.Fatal("duplicate writes on retry", writes)
		}
	})
}
