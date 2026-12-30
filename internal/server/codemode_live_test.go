package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	pb "pilot/api/proto"
	"pilot/internal/inventory"
	"pilot/internal/operations"
	"pilot/internal/secrets"
	instance "pilot/internal/settings"
	"pilot/internal/testdb"
)

// Opt-in only. Use the instance for model configuration and accounting, never as the agent's target.
func TestCodeModeLive(t *testing.T) {
	if os.Getenv("PILOT_LIVE_AB") != "1" {
		t.Skip("requires explicit live provider opt-in")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	base, err := sql.Open("pgx", "")
	must(err)
	defer base.Close()
	must(instance.Load(ctx, base))
	defer instance.Publish(nil)
	t.Setenv("PILOT_AI_MODE", "copilot")
	provider := instance.Get("PILOT_AI_PROVIDER")
	if provider != "openai" || instance.Get("PILOT_AI_ENABLED") != "1" {
		t.Fatal("requires configured OpenAI")
	}
	vault, err := secrets.Open(ctx, base, "/state/secrets.key")
	must(err)
	for i, scenario := range []struct {
		q, action, stack string
		host             int
	}{
		{"Verifica lo stato dell’host 1 e prepara un piano di nuova verifica inventario per questo host.", operations.CheckHost, "", 1},
		{"Individua l’host chiamato beta. Controlla che sia online e che lo stack Compose web sia in esecuzione, poi prepara il piano di riavvio di tutto lo stack web su quel solo host.", "docker.restart", "web", 2},
		{"Consulta lo stato di tutti gli host e dei relativi container Docker. Tra gli host online individua quello con più container in esecuzione. Solo in assenza di parità, su quell’host trova l’unico stack Compose completamente fermo e prepara il piano di avvio di tutto quello stack.", "docker.start", "worker", 3},
	} {
		modes := []string{"direct", "code"}
		if os.Getenv("PILOT_AB_REVERSE") == "1" {
			modes = []string{"code", "direct"}
		}
		for _, mode := range modes {
			t.Run(fmt.Sprintf("%d/%s", i+1, mode), func(t *testing.T) {
				must := func(err error) {
					t.Helper()
					if err != nil {
						t.Fatal(err)
					}
				}
				t.Setenv("PILOT_AI_CODE_MODE", map[string]string{"direct": "0", "code": "1"}[mode])
				db := testdb.Open(t)
				must(Bootstrap(ctx, db, "test-password"))
				engine, err := operations.New(ctx, db)
				must(err)
				o := observer{api: api{db: db}, engine: engine, vault: vault}
				p := principal{user: 1, lang: "it", client: "chat", allow: adminGrants()}
				for _, tool := range planTools {
					p.allow[tool.scope] = []string{"*"}
				}
				must(db.QueryRow("INSERT INTO conversations(owner_id,title) VALUES(1,'AB') RETURNING id").Scan(&p.conversation))
				_, err = db.Exec(`INSERT INTO hosts(hostname) VALUES('alpha'),('beta'),('gamma');
INSERT INTO agents(id,host_id,certificate_hash,version,last_seen,capabilities) SELECT hostname,id,hostname::bytea,'1',now(),'{inventory.v1,docker.control.v1}' FROM hosts`)
				must(err)
				for host := 1; host <= 3; host++ {
					var rows []inventory.Container
					for j := 0; j <= host; j++ {
						c := inventory.Container{ID: fmt.Sprintf("%064x", host*100+j), State: "running", Mode: "bridge", Detail: &inventory.Inspection{}}
						c.Labels.Project = "web"
						if j == host {
							c.Labels.Project = "worker"
							c.State = "exited"
						}
						c.Detail.Id = c.ID
						c.Detail.State.Status = c.State
						c.Detail.HostConfig.NetworkMode = c.Mode
						c.Detail.State.StartedAt = "original"
						rows = append(rows, c)
					}
					data, _ := json.Marshal(rows)
					must(inventory.Save(ctx, db, int64(host), &pb.Snapshot{CollectedUnixMs: time.Now().UnixMilli(), DockerEnvironments: []*pb.DockerEnvironment{{LocalId: "local", Available: true, ContainersJson: data}}}))
				}
				task := &chatTask{db: base, lang: "it"}
				run, cancel := context.WithTimeout(context.WithValue(ctx, taskKey{}, task), 2*time.Minute)
				// Keep the simulated agents online even during slow provider rounds.
				done := make(chan struct{})
				go func() {
					defer close(done)
					tick := time.NewTicker(5 * time.Second)
					defer tick.Stop()
					for {
						select {
						case <-run.Done():
							return
						case <-tick.C:
							_, _ = db.ExecContext(run, `UPDATE agents SET last_seen=now(); UPDATE host_samples SET received_at=now(),collected_at=now(); UPDATE docker_environments SET collected_at=now()`)
						}
					}
				}()
				defer func() { cancel(); <-done }()
				started := time.Now()
				reply, err := o.modelReply(run, p, scenario.q, nil, provider)
				elapsed := time.Since(started)
				s := task.status
				var names []string
				for _, source := range reply.Sources {
					names = append(names, source.Tool)
				}
				exposed := len(p.tools())
				if mode == "code" {
					exposed = len(codeTools())
				}
				t.Logf("%s tools=%d rounds=%d input=%d cached=%d output=%d total=%d ms=%d sources=%v", reply.Model, exposed, s.ModelRounds, s.InputTokens, s.CachedTokens, s.OutputTokens, s.Tokens, elapsed.Milliseconds(), names)
				must(err)
				if s.Tokens == 0 || reply.partial || len(names) == 0 || s.InputTokens+s.OutputTokens != s.Tokens {
					t.Fatal("incomplete")
				}
				var id, version string
				must(db.QueryRow(`SELECT id,version FROM operations WHERE state='planned' AND action=$1 AND host_id=$2 AND coalesce(baseline#>>'{docker,stack}','')=$3 AND conversation_id=$4 AND (SELECT count(*) FROM operations)=1`, scenario.action, scenario.host, scenario.stack, p.conversation).Scan(&id, &version))
				if reply.Sources[len(names)-1].Plan != id {
					t.Fatal("missing receipt")
				}
				_, err = engine.Decide(ctx, 1, id, version, false)
				must(err)
				var count int
				must(db.QueryRow("SELECT count(*) FROM river_job WHERE kind='pilot.operation'").Scan(&count))
				if count != 1 {
					t.Fatal(count)
				}
			})
		}
	}
}
