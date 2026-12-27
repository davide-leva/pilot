package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"pilot/internal/catalog"
	"time"

	"pilot/internal/projects"
	"pilot/internal/secrets"
)

// The preview deliberately reads metadata only. In particular it cannot
// decrypt any of the application's variables, even on a verified release.
func (a api) projectView(ctx context.Context, c projects.Connector) (map[string]any, error) {
	builds, err := a.builds(ctx, c)
	if err != nil {
		return nil, err
	}
	blockers := []string{}
	versions := map[string]int64{}
	grants, err := settings(ctx, a.db, c)
	if err != nil {
		return nil, err
	}
	choices, err := sources(ctx, a.db, c)
	if err != nil {
		return nil, err
	}
	pins, err := projectPins(ctx, a.db, c, choices)
	if err != nil {
		return nil, err
	}
	for variable, pin := range pins {
		if pin.Version == 0 {
			blockers = append(blockers, "Missing secret for "+variable+".")
		}
		versions[variable] = pin.Version
	}
	var hosts, instances int
	var fresh, conflict, listeners bool
	var image string
	services := c.Services
	if len(services) == 0 {
		services = map[string]projects.ServiceSpec{c.Service: {}}
	}
	observed := map[string]string{}
	for name, spec := range services {
		publish := c.Publish
		if c.Imported {
			publish, _ = spec.Binding()
		}
		err = a.db.QueryRowContext(ctx, `WITH target AS (
 SELECT d.containers, d.available AND d.collected_at>now()-interval '30 seconds' AND a.last_seen>now()-interval '30 seconds' AS fresh,
 (SELECT metrics->'network' FROM host_samples WHERE host_id=h.id AND collected_at>now()-interval '30 seconds' ORDER BY collected_at DESC LIMIT 1) net
 FROM hosts h JOIN agents a ON a.host_id=h.id LEFT JOIN docker_environments d ON d.host_id=h.id AND d.local_id='local'
 WHERE h.hostname=$1
 ), items AS (
 SELECT x, coalesce(x->'labels'->>'com.docker.compose.project'=$2 AND x->'labels'->>'com.docker.compose.service'=$3,false) AS owned
 FROM target CROSS JOIN LATERAL jsonb_array_elements(nullif(containers,'null')) x
 )
 SELECT count(*),coalesce(bool_and(fresh),false),
 (SELECT count(*) FROM items WHERE owned),
 coalesce((SELECT x->>'image' FROM items WHERE owned LIMIT 1),''),
 coalesce(bool_and((net->>'listeners_available')::boolean),false),
 EXISTS(SELECT 1 FROM items CROSS JOIN LATERAL jsonb_array_elements(nullif(x->'ports','null')) p WHERE NOT owned AND p->>'type'='tcp' AND p->>'public_port'=$4)
 OR (EXISTS(SELECT 1 FROM target CROSS JOIN LATERAL jsonb_array_elements(nullif(net->'listeners','null')) l WHERE l->>'port'=$4 AND l->>'protocol'='tcp')
 AND NOT EXISTS(SELECT 1 FROM items CROSS JOIN LATERAL jsonb_array_elements(nullif(x->'ports','null')) p WHERE owned AND p->>'type'='tcp' AND p->>'public_port'=$4))
 FROM target`, c.Host, c.Stack, name, fmt.Sprint(publish)).Scan(&hosts, &fresh, &instances, &image, &listeners, &conflict)
		if err != nil {
			return nil, err
		}
		if hosts != 1 || !fresh {
			image = ""
			blockers = append(blockers, "The Docker inventory on the host is unavailable or outdated.")
		} else {
			if instances > 1 {
				image = ""
				blockers = append(blockers, "Multiple containers match the Compose service.")
			}
			if publish != 0 {
				if !listeners {
					blockers = append(blockers, "Pilot cannot check listening ports.")
				} else if conflict {
					blockers = append(blockers, "The requested TCP port is already in use.")
				}
			}
		}
		observed[name] = image
	}
	if c.Imported && hosts == 1 {
		var supported bool
		if err = a.db.QueryRowContext(ctx, `SELECT coalesce($2=ANY(a.capabilities),false) FROM hosts h JOIN agents a ON a.host_id=h.id WHERE h.hostname=$1`, c.Host, c.DeployCapability()).Scan(&supported); err != nil {
			return nil, err
		}
		if !supported {
			blockers = append(blockers, "Update and reconnect pilot-agent with Docker Compose on "+c.Host+".")
		}
	}
	if len(services) > 1 {
		raw, _ := json.Marshal(observed)
		image = string(raw)
	}
	if c.Domain != "" {
		var healthy, occupied bool
		err = a.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM providers WHERE kind=$1 AND healthy AND checked_at>now()-interval '15 minutes'),
 EXISTS(SELECT 1 FROM providers CROSS JOIN LATERAL jsonb_array_elements(snapshot->'routes') r WHERE kind=$1 AND r->>'domain'=$2 AND NOT EXISTS(SELECT FROM resource_bindings b JOIN services s ON b.service_id=s.id WHERE b.kind='routes' AND b.resource=r->>'key' AND s.domain=$2))`, c.Provider, c.Domain).Scan(&healthy, &occupied)
		if err != nil {
			return nil, err
		}
		if !releaseProvidersWritable() {
			blockers = append(blockers, "Enable writes and configure HTTPS providers before deploying a domain.")
		} else if !healthy && !c.InsecureLab {
			blockers = append(blockers, "Refresh the proxy inventory before deployment.")
		}
		if occupied {
			blockers = append(blockers, "The domain already has a proxy rule. Check resource ownership.")
		}
	}
	var history json.RawMessage
	err = a.db.QueryRowContext(ctx, `SELECT coalesce(json_agg(t),'[]') FROM (
 SELECT d.id,d.state,d.message,d.events,d.confirmed_at,d.finished_at,d.owner_id IS NULL AS automatic,d.plan->'run_id' AS run_id,d.plan->'attempt' AS attempt,d.plan->>'sha' AS sha,d.plan->>'digest' AS digest,old.plan->'run_id' AS restored
 FROM deployments d LEFT JOIN deployments old ON d.restored_id=old.id WHERE (d.scope=$1 OR ($2 AND d.project=$3 AND d.stack=$4 AND d.host_id IN (SELECT id FROM hosts WHERE hostname=$5))) AND d.state<>'planned' ORDER BY d.confirmed_at DESC LIMIT 50)t`, scopeOf(c), c.Imported, c.Name, c.Stack, c.Host).Scan(&history)
	if err != nil {
		return nil, err
	}
	return map[string]any{"deployments": history, "files": c.Files(), "settings": grants, "choices": choices, "pins": pins, "origin": c.Origin, "repo": c.Repository.Name, "repo_id": c.Repository.ID, "policy": c.Policy, "versions": versions, "builds": builds, "blockers": blockers, "observed_image": image, "inventory_known": hosts == 1 && fresh && instances <= 1}, nil
}

func (a api) projectList(v *secrets.Vault) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		configs, err := a.configurations(r.Context())
		if err != nil {
			fail(w, 503, err.Error())
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		views := make([]map[string]any, 0, len(configs))
		if catalog.Lab {
			c, e := a.studio(ctx)
			if e == nil {
				view, e := a.projectView(ctx, c)
				if e != nil {
					unavailable(w)
					return
				}
				var sha string
				var received time.Time
				if a.db.QueryRowContext(ctx, "SELECT sha,received_at FROM lab_pushes WHERE repo_id=$1 ORDER BY received_at DESC LIMIT 1", c.Repository.ID).Scan(&sha, &received) == nil {
					view["sha"] = sha
					view["received_at"] = received
					if c.Commit(ctx, sha) {
						view["issue"] = c.Inspect(ctx, sha)
					} else {
						view["issue"] = "Gitea non conferma il commit."
					}
				}
				view["origin"] = "http://127.0.0.1:8191"
				views = append(views, view)
			} else if e != sql.ErrNoRows {
				unavailable(w)
				return
			}
		}
		for _, p := range configs {
			c, authErr := a.configuredProject(ctx, v, p)
			view, err := a.projectView(ctx, c)
			if err != nil {
				unavailable(w)
				return
			}
			var sha string
			var received time.Time
			err = a.db.QueryRowContext(ctx, `SELECT sha,received_at FROM project_pushes WHERE project=$1 AND origin=$2 AND repo_id=$3 AND branch=$4 ORDER BY received_at DESC LIMIT 1`, c.Name, c.Origin, c.Repository.ID, c.Branch).Scan(&sha, &received)
			if err != nil && err != sql.ErrNoRows {
				unavailable(w)
				return
			}
			if sha != "" {
				view["sha"] = sha
				view["received_at"] = received
			}
			var hook bool
			if p.Imported {
				state, err := a.hookState(ctx, c)
				if err != nil {
					unavailable(w)
					return
				}
				view["webhook"] = state
				hook = state.Registered
			} else if err = a.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM secrets WHERE ref=$1)", "secret://git-"+p.Name+"/hook").Scan(&hook); err != nil {
				unavailable(w)
				return
			}
			switch {
			case authErr != nil || !hook:
				view["webhook_incomplete"] = true
				view["issue"] = "Ricezione automatica delle build inattiva. Completa le credenziali del webhook in Secrets."
				if p.Imported {
					delete(view, "issue")
					if authErr != nil {
						view["issue"] = "Verifica il provider Gitea usato per importare questo repository."
					}
				}
			case sha != "":
				if !c.Commit(ctx, sha) {
					view["issue"] = "Gitea non conferma il repository e il commit."
				} else {
					if c.Imported && view["settings"].(projectSettings).Automatic {
						view["issue"] = c.InspectUpdate(ctx, sha)
					} else {
						view["issue"] = c.Inspect(ctx, sha)
					}
				}
			}
			views = append(views, view)
		}
		json.NewEncoder(w).Encode(views)
	}
}
