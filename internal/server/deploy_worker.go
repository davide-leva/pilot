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
	h.BeforeDocker = x.startMaintenance
	go x.maintenanceWorker(context.Background())
	go x.checkServices(context.Background())
	go x.automatic(context.Background(), e)
}
func (x executor) apply(ctx context.Context, id string, c projects.Connector, p releasePlan) error {
	return x.withReleaseEnvironment(ctx, x.vault, c, p.injectionPlan, func(env [][]byte) error {
		ctx, cancel := context.WithTimeout(ctx, 100*time.Second)
		defer cancel()
		end, err := x.deployMaintenance(ctx, id, c, p.HostID)
		if err != nil {
			return err
		}
		defer end()
		c.Policy = c.WithPublishedPorts(p.PublishedPorts)
		cmd := &pb.DeployCommand{Id: id, Stack: c.Stack, Service: c.Service, Image: p.Target, Port: int32(c.Port), Publish: int32(c.Publish), Environment: env, Expires: time.Now().Add(90 * time.Second).Unix()}
		if c.Imported {
			if c.StackCompose(p.Digests) == "" || p.Digests == nil {
				return stalePlan
			}
			cmd.Service, cmd.Image = "", ""
			if len(c.Volumes) > 0 {
				cmd.VolumesJson, err = json.Marshal(c.Volumes)
				if err != nil {
					return stalePlan
				}
			}
			for name, s := range c.Services {
				pub, port := s.Binding()
				item := &pb.DeployService{Name: name, ContainerName: s.ContainerName, Image: s.Image + "@" + p.Digests[name], Port: int32(port), Publish: int32(pub)}
				if len(s.Volumes) > 0 {
					item.VolumesJson, err = json.Marshal(s.Volumes)
					if err != nil {
						return stalePlan
					}
				}
				for key := range s.Environment {
					item.Variables = append(item.Variables, key)
				}
				cmd.Services = append(cmd.Services, item)
			}
		}
		return x.hub.Deploy(ctx, p.Agent, cmd)
	})
}
func (x executor) progress(ctx context.Context, id, message string) error {
	_, err := x.db.ExecContext(ctx, `UPDATE deployments SET message=$2,events=events||jsonb_build_array(jsonb_build_object('at',now(),'message',$2::text)) WHERE id=$1 AND state='running'`, id, message)
	return err
}
func (x executor) execute(ctx context.Context, id string) error {
	var name string
	var automatic bool
	var data []byte
	err := x.db.QueryRowContext(ctx, `UPDATE deployments SET state='running',message='Checking the target' WHERE id=$1 AND state='queued' RETURNING project,plan,owner_id IS NULL`, id).Scan(&name, &data, &automatic)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = x.db.ExecContext(ctx, "UPDATE deployments SET state='manual',finished_at=now(),message='Execution interrupted. Check the stack before retrying.' WHERE id=$1 AND state='running'", id)
		return err
	}
	if err != nil {
		return err
	}
	state, message := "blocked", stalePlan.Error()
	var p releasePlan
	if c, err := x.project(ctx, name); err == nil && json.Unmarshal(data, &p) == nil {
		if automatic {
			newer, err := x.newer(ctx, c, p.injectionPlan)
			if err != nil {
				return x.finish(ctx, id, name, "blocked", stalePlan.Error())
			}
			if newer {
				return x.finish(ctx, id, name, "superseded", superseded)
			}
		}
		if fresh, err := x.review(ctx, c, p.injectionPlan); err == nil && reflect.DeepEqual(fresh, p) {
			state, message = "manual", "Compose unconfirmed. Check the stack on the host."
			if err := x.progress(ctx, id, "Sending Compose and authorized variables to the agent."); err != nil {
				return err
			}
			if x.apply(ctx, id, c, p) == nil {
				if err := x.progress(ctx, id, "Compose started. Checking resources and service health."); err != nil {
					return err
				}
				if resources, ok := x.reconcileRelease(ctx, c, p); ok {
					state, message = "healthy", "Compose confirmed service startup."
					if c.Healthcheck {
						message = "Service reachable over HTTPS. Health check passed."
					}
				} else {
					state, message = x.recoverRelease(ctx, id, c, p, resources)
				}
			}
		}
	}
	return x.finish(ctx, id, name, state, message)
}

func rollbackReason(c projects.Connector, p releasePlan, previous *releasePlan) string {
	switch {
	case p.Irreversible:
		return "The release declares an irreversible migration. Manual intervention required."
	case !c.Rollback:
		return "Automatic rollback is disabled."
	case previous == nil:
		return "No healthy release to restore."
	case !reflect.DeepEqual(previous.PublishedPorts, p.PublishedPorts) || previous.Agent != p.Agent || previous.HostID != p.HostID || previous.Target != p.Before || previous.Scope != p.Scope:
		return "The target has changed since the last healthy release."
	}
	return ""
}
func (x executor) recoverRelease(ctx context.Context, id string, c projects.Connector, p releasePlan, r releaseResources) (string, string) {
	var oldID string
	var raw []byte
	var old *releasePlan
	if x.db.QueryRowContext(ctx, "SELECT id,plan FROM deployments WHERE scope=$1 AND state='healthy' ORDER BY finished_at DESC LIMIT 1", p.Scope).Scan(&oldID, &raw) == nil {
		if json.Unmarshal(raw, &old) != nil {
			old = nil
		}
	}
	if reason := rollbackReason(c, p, old); reason != "" {
		return "manual", "Verification failed. " + reason
	}
	// Keep the original secret versions. A rotation must not silently change a
	// known-good release. Recheck the current authorization in apply.
	if x.progress(ctx, id, "Verification failed. Restoring the healthy release and checking again.") != nil {
		return "manual", "History unavailable. Check the target."
	}
	old.Revision = p.Revision
	view, err := x.projectView(ctx, c)
	if err != nil || view["observed_image"] != p.Target || x.apply(ctx, id+"-restore", c, *old) != nil {
		return "manual", "Verification failed. Compose rollback could not be confirmed."
	}
	for j := len(r.applied) - 1; j >= 0; j-- {
		i := r.applied[j]
		if !r.adapters[i].Restore(ctx, r.changes[i]) {
			return "manual", "Compose restored. Check provider resources."
		}
	}
	if !r.healthy(ctx, c.Domain, c.ProbePath()) {
		return "manual", "The previous release failed the health check."
	}
	if _, err = x.db.ExecContext(ctx, "UPDATE deployments SET restored_id=$2 WHERE id=$1", id, oldID); err != nil {
		return "manual", "Check rollback history."
	}
	return "rolled_back", "Verification failed. Pilot restored and verified the last healthy release."
}
func (x executor) finish(ctx context.Context, id, name, state, message string) error {
	tx, err := x.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "UPDATE deployments SET state=$2,message=$3,finished_at=now() WHERE id=$1", id, state, message); err != nil {
		return err
	}
	severity := "warning"
	if state == "healthy" {
		severity = "info"
	} else if state == "manual" {
		severity = "critical"
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO monitor_events(resource,message,severity,kind) VALUES($1,$2,$3,'deploy')`, name, "Deploy "+name+" · "+message, severity); err != nil {
		return err
	}
	return tx.Commit()
}
