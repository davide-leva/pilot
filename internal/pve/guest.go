package pve

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

type Snapshot struct {
	Name   string `json:"name"`
	Time   int64  `json:"snaptime"`
	Parent string `json:"parent,omitempty"`
}
type Backup struct {
	Time    int64  `json:"ctime"`
	Size    int64  `json:"size"`
	Storage string `json:"storage"`
}
type Sample struct {
	Time   int64    `json:"time"`
	CPU    *float64 `json:"cpu"`
	Mem    *float64 `json:"mem"`
	MaxMem *float64 `json:"maxmem"`
}
type Settings struct {
	Cores   int    `json:"cores"`
	Memory  int    `json:"memory"`
	Onboot  bool   `json:"onboot"`
	Sockets int    `json:"sockets"`
	Order   string `json:"order"`
	Digest  string `json:"digest"`
	Startup string `json:"-"`
}
type Detail struct {
	Settings   *Settings       `json:"settings"`
	Snapshots  []Snapshot      `json:"snapshots"`
	Stores     []string        `json:"stores"`
	Backups    []Backup        `json:"backups"`
	Samples    []Sample        `json:"samples"`
	Partial    bool            `json:"partial"`
	Privileges map[string]bool `json:"privileges"`
}

func settings(ctx context.Context, c Config, vm Resource) *Settings {
	var raw map[string]any
	if get(ctx, c, guestPath(vm)+"/config", &raw) != nil {
		return nil
	}
	out := &Settings{Digest: str(raw, "digest"), Onboot: str(raw, "onboot") == "1", Startup: str(raw, "startup")}
	out.Cores, _ = strconv.Atoi(str(raw, "cores"))
	out.Memory, _ = strconv.Atoi(strings.TrimPrefix(strings.Split(str(raw, "memory"), ",")[0], "current="))
	out.Sockets, _ = strconv.Atoi(str(raw, "sockets"))
	for _, p := range strings.Split(out.Startup, ",") {
		if v, ok := strings.CutPrefix(p, "order="); ok {
			out.Order = v
		}
	}
	return out
}
func snapshots(ctx context.Context, c Config, vm Resource) []Snapshot {
	var rows []Snapshot
	if get(ctx, c, guestPath(vm)+"/snapshot", &rows) != nil {
		return nil
	}
	out := []Snapshot{}
	for _, s := range rows {
		if s.Name != "current" {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time > out[j].Time })
	return out
}

var storageName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

func stores(ctx context.Context, c Config, node string) []string {
	var rows []map[string]any
	if get(ctx, c, "/nodes/"+node+"/storage?content=backup&enabled=1", &rows) != nil {
		return nil
	}
	out := []string{}
	for _, r := range rows {
		if id := str(r, "storage"); storageName.MatchString(id) && str(r, "active") == "1" {
			out = append(out, id)
		}
	}
	return out
}
func permissions(ctx context.Context, c Config, id int) map[string]bool {
	path := fmt.Sprintf("/vms/%d", id)
	var raw map[string]map[string]json.RawMessage
	if get(ctx, c, "/access/permissions?path="+path, &raw) != nil {
		return nil
	}
	result := map[string]bool{}
	for k := range raw[path] {
		if strings.HasPrefix(k, "VM.") {
			result[k] = true
		}
	}
	return result
}
func Describe(ctx context.Context, c Config, vm Resource, window string) Detail {
	var d Detail
	if !guest(vm) {
		return d
	}
	switch window {
	case "hour", "day", "week", "month":
	default:
		window = "day"
	}
	var wg sync.WaitGroup
	wg.Add(5)
	go func() { defer wg.Done(); d.Settings = settings(ctx, c, vm) }()
	go func() { defer wg.Done(); d.Privileges = permissions(ctx, c, vm.VMID) }()
	go func() { defer wg.Done(); d.Snapshots = snapshots(ctx, c, vm) }()
	go func() {
		defer wg.Done()
		if get(ctx, c, guestPath(vm)+"/rrddata?timeframe="+window+"&cf=AVERAGE", &d.Samples) != nil {
			d.Samples = nil
		}
	}()
	go func() {
		defer wg.Done()
		d.Stores = stores(ctx, c, vm.Node)
		for _, store := range d.Stores {
			var entries []struct {
				Time   int64  `json:"ctime"`
				Size   int64  `json:"size"`
				VMID   int    `json:"vmid"`
				Format string `json:"format"`
				Vol    string `json:"volid"`
			}
			path := fmt.Sprintf("/nodes/%s/storage/%s/content?content=backup&vmid=%d", vm.Node, store, vm.VMID)
			if get(ctx, c, path, &entries) != nil {
				d.Partial = true
				continue
			}
			for _, b := range entries {
				if b.VMID != vm.VMID || b.Time <= 0 || strings.Contains(b.Vol, "vzdump-lxc-") && vm.Type != "lxc" || strings.Contains(b.Vol, "vzdump-qemu-") && vm.Type != "qemu" {
					continue
				}
				d.Backups = append(d.Backups, Backup{b.Time, b.Size, store})
			}
		}
		sort.Slice(d.Backups, func(i, j int) bool { return d.Backups[i].Time > d.Backups[j].Time })
	}()
	wg.Wait()
	return d
}

type Options struct {
	SnapshotName string    `json:"snapshot_name,omitempty"`
	SnapshotTime int64     `json:"snapshot_time,omitempty"`
	Storage      string    `json:"storage,omitempty"`
	Config       *Settings `json:"config,omitempty"`
}

var snapName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,39}$`)

func Run(ctx context.Context, c Config, vm Resource, action string, opt Options) (string, string) {
	if !Allowed(vm, action) {
		return "blocked", "Incompatible guest state"
	}
	path := guestPath(vm)
	values := url.Values{}
	method := "POST"
	switch action {
	case "start", "shutdown", "reboot":
		path += "/status/" + action
	case "snapshot", "delete-snapshot", "rollback":
		if !snapName.MatchString(opt.SnapshotName) || opt.SnapshotName == "current" {
			return "blocked", "Invalid snapshot name"
		}
		path += "/snapshot"
		if action == "snapshot" {
			values.Set("snapname", opt.SnapshotName)
		} else {
			found := false
			for _, s := range snapshots(ctx, c, vm) {
				if s.Name == opt.SnapshotName && s.Time > 0 && s.Time == opt.SnapshotTime {
					found = true
				}
			}
			if !found {
				return "blocked", "Snapshot changed. Refresh data"
			}
			path += "/" + opt.SnapshotName
			if action == "rollback" {
				path += "/rollback"
			} else {
				method = "DELETE"
			}
		}
	case "backup":
		found := false
		for _, s := range stores(ctx, c, vm.Node) {
			if s == opt.Storage {
				found = true
			}
		}
		if !found {
			return "blocked", "Backup storage unavailable"
		}
		path = "/nodes/" + vm.Node + "/vzdump"
		values.Set("vmid", strconv.Itoa(vm.VMID))
		values.Set("storage", opt.Storage)
		values.Set("mode", "snapshot")
	case "configure":
		next := opt.Config
		old := settings(ctx, c, vm)
		if next == nil || old == nil || old.Digest == "" || old.Digest != next.Digest {
			return "blocked", "Configuration changed. Reopen details"
		}
		if next.Cores != old.Cores {
			if next.Cores < 1 || next.Cores > 8192 {
				return "blocked", "Invalid core count"
			}
			values.Set("cores", strconv.Itoa(next.Cores))
		}
		if next.Memory != old.Memory {
			if next.Memory < 16 || next.Memory > 1<<30 {
				return "blocked", "Invalid RAM"
			}
			values.Set("memory", strconv.Itoa(next.Memory))
		}
		if next.Onboot != old.Onboot {
			values.Set("onboot", map[bool]string{true: "1", false: "0"}[next.Onboot])
		}
		if next.Order != old.Order {
			var parts []string
			if next.Order != "" {
				n, err := strconv.ParseUint(next.Order, 10, 16)
				if err != nil {
					return "blocked", "Invalid order"
				}
				parts = append(parts, fmt.Sprintf("order=%d", n))
			}
			for _, p := range strings.Split(old.Startup, ",") {
				if p != "" && !strings.HasPrefix(p, "order=") {
					parts = append(parts, p)
				}
			}
			if len(parts) == 0 {
				values.Set("delete", "startup")
			} else {
				values.Set("startup", strings.Join(parts, ","))
			}
		}
		if len(values) == 0 {
			return "blocked", "No changes made"
		}
		values.Set("digest", old.Digest)
		path += "/config"
		method = "PUT"
	default:
		return "blocked", "Command unavailable"
	}
	body, err := formRequest(ctx, c, method, path, values)
	if err != nil {
		return "manual", err.Error() + ". Check Proxmox before retrying"
	}
	if action == "configure" {
		var result struct{ Data json.RawMessage }
		if json.Unmarshal(body, &result) == nil && string(result.Data) == "null" {
			return "completed", "Configuration saved. Some changes require a restart"
		}
	}
	return waitTask(ctx, c, vm, body)
}

func CheckAction(ctx context.Context, c Config, vm Resource, action string, opt Options) error {
	priv := permissions(ctx, c, vm.VMID)
	needed := []string{"VM.PowerMgmt"}
	switch action {
	case "snapshot", "delete-snapshot":
		needed = []string{"VM.Snapshot"}
	case "rollback":
		needed = []string{"VM.Snapshot.Rollback"}
	case "maintenance":
		needed = append(needed, "VM.Snapshot")
	case "backup":
		needed = []string{"VM.Backup"}
	case "configure":
		old := settings(ctx, c, vm)
		next := opt.Config
		if next == nil || old == nil || old.Digest == "" || old.Digest != next.Digest {
			return fmt.Errorf("Reload the configuration")
		}
		needed = nil
		if next.Cores != old.Cores {
			needed = append(needed, "VM.Config.CPU")
		}
		if next.Memory != old.Memory {
			needed = append(needed, "VM.Config.Memory")
		}
		if next.Order != old.Order || next.Onboot != old.Onboot {
			needed = append(needed, "VM.Config.Options")
		}
	}
	for _, p := range needed {
		if !priv[p] {
			return fmt.Errorf("Permission %s unavailable for this guest", p)
		}
	}
	return nil
}
