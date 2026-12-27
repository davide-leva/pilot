package pve

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Only allowlisted network fields leave this package. Configs can contain passwords.
type Interface struct {
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Ports   []string `json:"ports,omitempty"`
	Bridge  string   `json:"bridge,omitempty"`
	VLAN    string   `json:"vlan,omitempty"`
	Trunks  string   `json:"trunks,omitempty"`
	Address string   `json:"address,omitempty"`
	MAC     string   `json:"mac,omitempty"`
	Zone    string   `json:"zone,omitempty"`
	Down    bool     `json:"down,omitempty"`
}

func get(ctx context.Context, c Config, path string, out any) error {
	data, err := request(ctx, c, "GET", path)
	if err != nil {
		return err
	}
	var envelope struct{ Data json.RawMessage }
	if json.Unmarshal(data, &envelope) != nil || len(envelope.Data) == 0 || string(envelope.Data) == "null" {
		return fmt.Errorf("Risposta PVE incompleta")
	}
	return json.Unmarshal(envelope.Data, out)
}
func guestPath(vm Resource) string { return fmt.Sprintf("/nodes/%s/%s/%d", vm.Node, vm.Type, vm.VMID) }
func guest(r Resource) bool {
	return (r.Type == "qemu" || r.Type == "lxc") && r.Template == 0 && r.VMID > 0 && nodeName.MatchString(r.Node)
}
func str(m map[string]any, key string) string {
	switch x := m[key].(type) {
	case string:
		return x
	case float64, bool:
		return fmt.Sprint(x)
	}
	return ""
}

var nicKey = regexp.MustCompile(`^net[0-9]+$`)

func guestNICs(cfg map[string]any) []Interface {
	var nics []Interface
	for k := range cfg {
		if !nicKey.MatchString(k) {
			continue
		}
		nic := Interface{Name: k, Kind: "nic"}
		for _, part := range strings.Split(str(cfg, k), ",") {
			key, val, _ := strings.Cut(part, "=")
			switch key {
			case "bridge":
				nic.Bridge = val
			case "tag":
				nic.VLAN = val
			case "trunks":
				nic.Trunks = val
			case "ip", "ip6":
				nic.Address = strings.TrimSpace(nic.Address + " " + val)
			case "link_down":
				nic.Down = val == "1"
			case "virtio", "e1000", "e1000e", "vmxnet3", "rtl8139", "hwaddr":
				nic.MAC = val
			}
		}
		nics = append(nics, nic)
	}
	sort.Slice(nics, func(i, j int) bool { return nics[i].Name < nics[j].Name })
	return nics
}
func nodeNICs(rows []map[string]any) []Interface {
	var out []Interface
	for _, m := range rows {
		name, kind := str(m, "iface"), str(m, "type")
		if name == "" || name == "lo" {
			continue
		}
		n := Interface{Name: name, Kind: kind, Address: strings.TrimSpace(str(m, "cidr") + " " + str(m, "cidr6")), Bridge: str(m, "ovs_bridge"), VLAN: str(m, "vlan-id"), Trunks: str(m, "bridge_vids"), Down: str(m, "active") == "0"}
		for _, field := range []string{"bridge_ports", "slaves", "ovs_ports", "ovs_bonds", "vlan-raw-device"} {
			for _, port := range strings.Fields(strings.ReplaceAll(str(m, field), ",", " ")) {
				if port != "none" {
					n.Ports = append(n.Ports, port)
				}
			}
		}
		if kind == "vlan" {
			if base, tag, ok := strings.Cut(name, "."); ok {
				if len(n.Ports) == 0 {
					n.Ports = []string{base}
				}
				if n.VLAN == "" {
					n.VLAN = tag
				}
			}
		}
		out = append(out, n)
	}
	return out
}

func Inventory(ctx context.Context, c Config) ([]Resource, error) {
	rows, err := Read(ctx, c)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	var vnets []map[string]any
	wg.Add(1)
	go func() { defer wg.Done(); _ = get(ctx, c, "/cluster/sdn/vnets", &vnets) }()
	for i := range rows {
		r := &rows[i]
		if !nodeName.MatchString(r.Node) || r.Type != "node" && !guest(*r) {
			continue
		}
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if r.Type == "node" {
				var nets []map[string]any
				r.NetworkPartial = get(ctx, c, "/nodes/"+r.Node+"/network", &nets) != nil
				r.Interfaces = nodeNICs(nets)
			} else {
				var cfg map[string]any
				r.NetworkPartial = get(ctx, c, guestPath(*r)+"/config?current=1", &cfg) != nil
				r.Interfaces = guestNICs(cfg)
			}
		}()
	}
	wg.Wait()
	for i := range rows {
		if rows[i].Type != "node" {
			continue
		}
		for _, net := range vnets {
			if name := str(net, "vnet"); name != "" {
				rows[i].Interfaces = append(rows[i].Interfaces, Interface{Name: name, Kind: "vnet", Zone: str(net, "zone"), VLAN: str(net, "tag")})
			}
		}
		break
	}
	return rows, nil
}
