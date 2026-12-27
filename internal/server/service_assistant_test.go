package server

import (
	"context"
	"encoding/json"
	"pilot/internal/testdb"
	"strings"
	"testing"
)

func TestPublishedServiceDiagnosis(t *testing.T) {
	db := testdb.Open(t)
	_, err := db.Exec(`INSERT INTO users(username,password_hash) VALUES('admin','unused'); INSERT INTO services(name,domain,upstream,tls,websocket) VALUES ('site','site.test','https://backend',true,false);
 INSERT INTO monitor_samples(service_id,sampled_at,status,health_revision,health)
 SELECT id,now()-n*interval '5 seconds','up',health_revision,
 jsonb_build_object('code','degraded','message','Applicazione · Certificato TLS non valido',
 'checks',jsonb_build_object(
 'public',jsonb_build_object('code','up','detail','HTTP 200','http',200,'ms',15,'at',now()-interval '10 seconds'),
 'origin',jsonb_build_object('code','error','detail','Certificato TLS non valido','at',now()-interval '10 seconds')))
 FROM services CROSS JOIN generate_series(0,1)n;`)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	o := observer{api: api{db: db}}
	p := principal{lang: "it", user: 1, client: "chat", allow: adminGrants()}
	args := json.RawMessage(`{"resource":"1"}`)
	obs, err := o.read(ctx, p, "service_diagnose", args)
	if err != nil || len(obs.Items) != 1 {
		t.Fatal(err, obs)
	}
	current := obs.Items[0]
	if current["status"] != "degraded" || current["http_probe"] != true || current["reason"] == nil || current["checks"].(object)["origin"].(object)["code"] != "error" {
		t.Fatal(current)
	}
	history, err := o.read(ctx, p, "service_history", args)
	if err != nil || len(history.Items) != 1 {
		t.Fatal(err, history)
	}
	h := history.Items[0]
	if h["samples"] != float64(2) || h["http_samples"] != float64(1) || h["failed_http"] != float64(0) || h["origin_errors"] != float64(1) || h["p95_ms"] != float64(15) {
		t.Fatal(h)
	}
	r, err := o.serviceQuestion(ctx, p, []string{"/diagnosi", "1"})
	if err != nil || !strings.Contains(r.Answer, "HTTP 200 in 15 ms") || !strings.Contains(r.Answer, "Certificato TLS non valido") {
		t.Fatal(r, err)
	}
}
