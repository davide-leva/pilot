package inventory

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/netip"
	"time"

	pb "pilot/api/proto"
)

type object = map[string]any

func capacity(c *pb.Capacity) object {
	if c == nil || c.Total == 0 {
		return nil
	}
	return object{"used": c.Used, "total": c.Total, "used_percent": float64(c.Used) * 100 / float64(c.Total)}
}
func metrics(s *pb.Snapshot) (string, object) {
	ports := []object{}
	counters := []object{}
	address := ""
	best := 0
	for _, p := range s.Interfaces {
		ports = append(ports, object{"name": p.Name, "category": p.Category, "technology": p.Technology, "routes": append([]string{}, p.Routes...), "physical": p.Physical, "addrs": append([]string{}, p.Addresses...), "mtu": p.Mtu, "hardware_addr": p.HardwareAddr, "link_up": p.LinkUp})
		counters = append(counters, object{"name": p.Name, "bytes_recv": p.Received, "bytes_sent": p.Sent})
		for _, raw := range p.Addresses {
			prefix, err := netip.ParsePrefix(raw)
			if err != nil || !prefix.Addr().IsGlobalUnicast() {
				continue
			}
			score := 1
			if p.Physical {
				score += 4
			}
			if p.LinkUp {
				score += 8
			}
			if prefix.Addr().Is4() {
				score += 2
			}
			if score > best {
				best = score
				address = prefix.Addr().String()
			}
		}
	}
	files := []object{}
	if root := capacity(s.Root); root != nil {
		root["mountpoint"] = "/"
		root["fstype"] = s.Root.Filesystem
		files = append(files, root)
	}
	return address, object{
		"identity": object{"arch": s.Arch, "platform": s.Platform, "platform_version": s.PlatformVersion, "kernel_version": s.Kernel, "uptime_seconds": s.Uptime},
		"cpu":      object{"usage_percent": s.CpuPercent, "logical_count": s.LogicalCount},
		"memory":   capacity(s.Memory), "disk": object{"filesystems": files},
		"network": object{"interfaces": ports, "io": counters, "listeners": s.Listeners, "listeners_available": s.ListenersAvailable},
	}
}

func Save(ctx context.Context, db *sql.DB, id int64, s *pb.Snapshot) error {
	at := time.UnixMilli(s.CollectedUnixMs)
	if at.After(time.Now().Add(time.Minute)) || at.Before(time.Now().Add(-2*time.Hour)) {
		return errors.New("invalid sample time")
	}
	addr, m := metrics(s)
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO host_samples(host_id,collected_at,address,metrics) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, id, at, addr, data)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM host_samples WHERE host_id=$1 AND collected_at<now()-interval '2 hours'`, id)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO host_interfaces(host_id,local_id) SELECT $1,p->>'name' FROM jsonb_array_elements($2::jsonb->'network'->'interfaces') p ON CONFLICT DO NOTHING`, id, data)
	if err != nil {
		return err
	}
	for _, env := range s.DockerEnvironments {
		if env.LocalId != "local" {
			continue
		}
		var rows []Container
		valid := env.Available && json.Unmarshal(env.ContainersJson, &rows) == nil && rows != nil
		for _, row := range rows {
			if !fullID.MatchString(row.ID) || row.Detail != nil && row.Detail.Id != row.ID {
				valid = false
			}
		}
		var saved any
		if valid {
			saved, err = json.Marshal(rows)
			if err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO docker_environments(host_id,local_id,available,containers,collected_at)
 VALUES($1,$2,$3,$4,CASE WHEN $3 THEN $5::timestamptz END)
 ON CONFLICT(host_id,local_id) DO UPDATE SET available=excluded.available,
 containers=coalesce(excluded.containers,docker_environments.containers),
 collected_at=coalesce(excluded.collected_at,docker_environments.collected_at)
 WHERE docker_environments.collected_at IS NULL OR docker_environments.collected_at <= $5`, id, env.LocalId, valid, saved, at)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
