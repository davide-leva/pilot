package server

import (
	"context"
	"encoding/json"
	"net/netip"
	"strconv"
	"time"

	"pilot/internal/monitor"
	"pilot/internal/projects"
)

var chatChecks = []readTool{
	{"service_check", "services:read", "Esegue ora una verifica del servizio pubblicato per ID. public HTTP del dominio, origin HTTP del backend, dns risoluzione, proxy TCP, tls certificato. Nessun URL arbitrario.", "#/services", ""},
	{"port_lookup", "network:read", "Controlla una porta TCP o UDP su un host per ID. Confronta socket e mapping Docker. Non riserva la porta.", "#/network", ""},
	{"gitea_repositories", "projects:read", "Elenca repository Git accessibili o seleziona per ID numerico.", "#/deployment/repositories", ""},
	{"gitea_branches", "projects:read", "Rami e commit del repository Git per ID numerico.", "#/deployment/repositories", ""},
	{"pilot_validate", "projects:read", "Controlla .pilot sul ramo di un repository per ID Git. Riporta ambienti validi e non validi senza eseguire il deploy.", "#/deployment/repositories", ""},
}

func (o observer) readCheck(ctx context.Context, p principal, key string, args object, r *observation) error {
	id, err := strconv.ParseInt(key, 10, 64)
	if !(r.Tool == "gitea_repositories" && key == "") && (err != nil || id < 1 || strconv.FormatInt(id, 10) != key) {
		return badRead
	}
	switch r.Tool {
	case "service_check":
		kind, _ := args["check"].(string)
		result, err := monitor.CheckNow(ctx, o.db, id, kind)
		if err != nil {
			return missingRead
		}
		r.Items = append(r.Items, object{"resource": key, "check": kind, "result": result, "observed_at": time.Now().UTC()})
	case "port_lookup":
		if !p.allow.permits("docker:read", key) {
			return deniedRead
		}
		port, _ := args["port"].(float64)
		protocol, _ := args["protocol"].(string)
		if port < 1 || port > 65535 || port != float64(int(port)) || protocol != "tcp" && protocol != "udp" {
			return badRead
		}
		var raw []byte
		err = o.db.QueryRowContext(ctx, `SELECT json_build_object('resource',h.id::text,'observed_at',s.collected_at,'port',$2::int,'protocol',$3::text,
    'stale',NOT(`+fresh+` AND `+online+`),'listeners_available',s.metrics#>'{network,listeners_available}',
    'sockets',coalesce((SELECT json_agg(l) FROM jsonb_array_elements(nullif(s.metrics#>'{network,listeners}','null'))l WHERE l->>'port'=($2::int)::text AND lower(l->>'protocol')=$3),'[]'),
    'containers',coalesce((SELECT json_agg(json_build_object('name',c#>>'{names,0}','state',c->>'state','service',c#>>'{labels,com.docker.compose.service}','mapping',port,'observed_at',d.collected_at))
    FROM docker_environments d CROSS JOIN jsonb_array_elements(d.containers)c CROSS JOIN jsonb_array_elements(nullif(c->'ports','null'))port
    WHERE d.host_id=h.id AND d.local_id='local' AND d.available AND d.collected_at>now()-interval '60 seconds'
    AND port->>'public_port'=($2::int)::text AND port->>'type'=$3),'[]'))`+latest+` WHERE h.id=$1`, id, int(port), protocol).Scan(&raw)
		var item object
		if err != nil || json.Unmarshal(raw, &item) != nil {
			return missingRead
		}
		item["status"] = "unknown"
		if item["stale"] == false && dockerLoopbackOnly(item["containers"].([]any)) {
			item["proxy_warning"] = "Porta Docker pubblicata solo su loopback. Un proxy remoto non può raggiungerla sull’IP LAN."
		}
		if item["stale"] == false {
			if len(item["sockets"].([]any)) > 0 || len(item["containers"].([]any)) > 0 {
				item["status"] = "in_use"
			} else if item["listeners_available"] == true {
				item["status"] = "no_listener_observed"
			}
		}
		r.Items = append(r.Items, item)
	default:
		return o.readRepository(ctx, id, args, r)
	}
	return nil
}

func dockerLoopbackOnly(mappings []any) bool {
	for _, raw := range mappings {
		entry, _ := raw.(object)
		port, _ := entry["mapping"].(object)
		ip, _ := port["ip"].(string)
		addr, err := netip.ParseAddr(ip)
		if err != nil || !addr.IsLoopback() {
			return false
		}
	}
	return len(mappings) > 0
}

func (o observer) readRepository(ctx context.Context, id int64, args object, r *observation) error {
	if o.vault == nil {
		return missingRead
	}
	step, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	origin, gitlab, token, err := o.gitReader(step, o.vault)
	defer clear(token)
	index := repositoryIndex{GitLab: gitlab, Origin: origin}
	if err != nil || index.fetch(step, string(token)) != nil {
		return missingRead
	}
	r.Partial = index.Partial
	for _, repo := range index.Items {
		if id != 0 && repo.ID != id {
			continue
		}
		key := strconv.FormatInt(repo.ID, 10)
		if r.Tool == "gitea_repositories" {
			r.Items = append(r.Items, object{"resource": key, "name": repo.Name, "default_branch": repo.Branch, "private": repo.Private})
			continue
		}
		c := projects.Connector{Policy: projects.Policy{GitLab: gitlab}, Origin: origin, Token: string(token), Repository: projects.Repository{ID: id, Name: repo.Name}}
		if !c.ValidSource() {
			return badRead
		}
		branches, e := c.Branches(step)
		if e != nil {
			return missingRead
		}
		for _, branch := range branches {
			if r.Tool == "gitea_branches" {
				r.Items = append(r.Items, object{"resource": key, "branch": branch.Name, "sha": branch.Commit.ID})
				continue
			}
			if branch.Name != args["branch"] {
				continue
			}
			envs, e := c.Environments(step, branch.Commit.ID)
			if e != nil || len(envs) == 0 {
				r.Items = append(r.Items, object{"resource": key, "branch": branch.Name, "issue": ".pilot assente, vuota o non leggibile"})
				return nil
			}
			for _, env := range envs {
				if len(r.Items) >= 30 || step.Err() != nil {
					r.Partial = true
					break
				}
				cfg, e := c.Import(step, branch, env)
				row := object{"resource": key, "branch": branch.Name, "environment": env, "sha": branch.Commit.ID, "valid": e == nil}
				if e == nil {
					row["host"] = cfg.Host
					row["stack"] = cfg.Stack
					row["workflow"] = cfg.Workflow
					row["services"] = len(cfg.Services)
				}
				r.Items = append(r.Items, row)
			}
			return nil
		}
		break
	}
	return nil
}

func chatTool(list []readTool, name string) bool {
	for _, t := range list {
		if t.name == name {
			return true
		}
	}
	return false
}

func extraSchema(t readTool, props object, required []string) []string {
	add := func(name string, schema object) { props[name] = schema; required = append(required, name) }
	if chatTool(chatInventory, t.name) || t.name == "gitea_repositories" || t.name == "gitea_branches" {
		add("offset", object{"type": "integer", "minimum": 0, "maximum": 10000, "description": "0 inizialmente, poi numero di elementi già letti"})
	}
	switch t.name {
	case "port_lookup":
		add("port", object{"type": "integer", "minimum": 1, "maximum": 65535})
		add("protocol", object{"type": "string", "enum": []string{"tcp", "udp"}})
	case "service_check":
		add("check", object{"type": "string", "enum": []string{"public", "origin", "dns", "tls", "proxy"}})
	case "pilot_validate":
		add("branch", object{"type": "string"})
	}
	return required
}
