package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	pb "pilot/api/proto"
	"pilot/internal/agents"
	"pilot/internal/operations"
	"pilot/internal/projects"
	"pilot/internal/secrets"
	"reflect"
	"time"
)

type executor struct {
	api
	hub   *agents.Hub
	vault *secrets.Vault
}

func ConfigureDeployments(db *sql.DB, e *operations.Engine, h *agents.Hub, v *secrets.Vault) {
	x := executor{api{db: db}, h, v}
	e.Deploy = x.execute
	go x.checkServices(context.Background())
}
func (x executor) apply(ctx context.Context, id string, c projects.Connector, p releasePlan) error {
	return x.withReleaseEnvironment(ctx, x.vault, c, p.injectionPlan, func(env [][]byte) error {
		ctx, cancel := context.WithTimeout(ctx, 100*time.Second)
		defer cancel()
		return x.hub.Deploy(ctx, p.Agent, &pb.DeployCommand{Id: id, Stack: c.Stack, Service: c.Service, Image: p.Target, Port: int32(c.Port), Publish: int32(c.Publish), Environment: env, Expires: time.Now().Add(90 * time.Second).Unix()})
	})
}
func (x executor) execute(ctx context.Context, id string) error {
	var name string
	var data []byte
	err := x.db.QueryRowContext(ctx, `UPDATE deployments SET state='running',message='Verifica della destinazione' WHERE id=$1 AND state='queued' RETURNING project,plan`, id).Scan(&name, &data)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = x.db.ExecContext(ctx, "UPDATE deployments SET state='manual',finished_at=now(),message='Esecuzione interrotta. Verifica lo stack prima di riprovare.' WHERE id=$1 AND state='running'", id)
		return err
	}
	if err != nil {
		return err
	}
	state, message := "blocked", stalePlan.Error()
	var p releasePlan
	if c, err := x.project(ctx, name); err == nil && json.Unmarshal(data, &p) == nil {
		if fresh, err := x.review(ctx, c, p.injectionPlan); err == nil && reflect.DeepEqual(fresh, p) {
			state, message = "manual", "Compose non confermato. Controlla lo stato dello stack sull’host."
			if x.apply(ctx, id, c, p) == nil {
				if _, ok := x.reconcileRelease(ctx, c, p); ok {
					state, message = "healthy", "Compose ha confermato l’avvio del servizio."
					if c.Healthcheck {
						message = "Servizio raggiungibile via HTTPS. Verifica di salute superata."
					}
				} else {
					state, message = "manual", "Verifica del servizio o delle risorse non riuscita."
				}
			}
		}
	}
	_, err = x.db.ExecContext(ctx, "UPDATE deployments SET state=$2,message=$3,finished_at=now() WHERE id=$1", id, state, message)
	return err
}
