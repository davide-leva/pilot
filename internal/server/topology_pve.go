package server

import (
	"context"
	"encoding/json"
	"strconv"

	"pilot/internal/pve"
)

// Only expose the fields used by the map. A migration changes the parent,
// never the identity of a guest within its source.
type topologyPVE struct {
	Interface *pve.Interface    `json:"interface,omitempty"`
	Links     map[string]string `json:"links,omitempty"`
	Partial   bool              `json:"network_partial,omitempty"`
	ID        string            `json:"id"`
	Source    string            `json:"source"`
	Origin    string            `json:"origin"`
	Kind      string            `json:"kind"`
	Name      string            `json:"name"`
	Node      string            `json:"node"`
	Parent    string            `json:"parent,omitempty"`
	VMID      int               `json:"vmid,omitempty"`
	Status    string            `json:"status"`
	Stale     bool              `json:"stale"`
}

func (a api) topologyPVE(ctx context.Context) ([]topologyPVE, error) {
	rows, err := a.db.QueryContext(ctx, `SELECT id,name,resources,failure<>'' OR checked_at<now()-interval '15 minutes' FROM pve_sources ORDER BY name,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []topologyPVE
	for rows.Next() {
		var source, name string
		var raw []byte
		var stale bool
		if err := rows.Scan(&source, &name, &raw, &stale); err != nil {
			return nil, err
		}
		var resources []pve.Resource
		if err := json.Unmarshal(raw, &resources); err != nil {
			return nil, err
		}
		start := len(items)
		for _, r := range resources {
			if r.Template != 0 {
				continue
			}
			prefix := "pve-" + source + "-"
			parent := prefix + "node-" + r.Node
			item := topologyPVE{Source: source, Origin: name, Node: r.Node, Status: r.Status, Stale: stale, Partial: r.NetworkPartial}
			switch r.Type {
			case "node":
				item.ID, item.Name, item.Kind = parent, r.Node, "pve"
			case "qemu", "lxc":
				item.ID = prefix + "guest-" + strconv.Itoa(r.VMID)
				item.Parent, item.VMID, item.Name = parent, r.VMID, r.Name
				item.Kind = "vm"
				if r.Type == "lxc" {
					item.Kind = "lxc"
				}
			default:
				continue
			}
			items = append(items, item)
		}
		items = append(items, networkItems(items[start:], resources)...)
	}
	return items, rows.Err()
}

// Resolve layer-2 relationships within a node. Only SDN VNet IDs span nodes.
func networkItems(base []topologyPVE, resources []pve.Resource) []topologyPVE {
	if len(base) == 0 {
		return nil
	}
	first := base[0]
	prefix := "pve-" + first.Source + "-"
	vnets := map[string]bool{}
	for _, r := range resources {
		for _, n := range r.Interfaces {
			if n.Kind == "vnet" {
				vnets[n.Name] = true
			}
		}
	}
	networks := map[string]*topologyPVE{}
	var order []string
	ensure := func(node string, n pve.Interface) *topologyPVE {
		if vnets[n.Name] {
			node = "SDN"
		}
		id := prefix + "net-" + strconv.Itoa(len(node)) + "-" + node + "-" + n.Name
		if networks[id] == nil {
			networks[id] = &topologyPVE{Source: first.Source, Origin: first.Origin, ID: id, Node: node, Kind: "pvenet", Name: n.Name, Stale: first.Stale, Links: map[string]string{}, Interface: &n}
			order = append(order, id)
		}
		x := networks[id]
		if n.Kind != "port" && n.Kind != "bridge-ref" {
			x.Interface = &n
		}
		if n.Kind == "vnet" {
			x.Interface = &n
		}
		return x
	}
	for _, r := range resources {
		if r.Template != 0 {
			continue
		}
		for _, n := range r.Interfaces {
			if r.Type == "node" {
				x := ensure(r.Node, n)
				if n.Kind == "vnet" {
					continue
				}
				if n.Bridge != "" {
					x.Links[ensure(r.Node, pve.Interface{Name: n.Bridge, Kind: "bridge-ref"}).ID] = "Bridge"
				}
				for _, port := range n.Ports {
					x.Links[ensure(r.Node, pve.Interface{Name: port, Kind: "port"}).ID] = "Porta"
				}
				if n.Bridge == "" && n.Kind != "eth" && n.Kind != "unknown" {
					x.Links[prefix+"node-"+r.Node] = "Interfaccia"
				}
				continue
			}
			if n.Bridge == "" {
				continue
			}
			bridge := ensure(r.Node, pve.Interface{Name: n.Bridge, Kind: "bridge-ref"})
			target := bridge
			label := n.Name
			if n.VLAN != "" {
				target = ensure(r.Node, pve.Interface{Name: n.Bridge + " · VLAN " + n.VLAN, Kind: "segment", VLAN: n.VLAN})
				target.Links[bridge.ID] = "VLAN " + n.VLAN
				label += " · VLAN " + n.VLAN
			}
			if n.Trunks != "" {
				label += " · trunk " + n.Trunks
			}
			if n.Address != "" {
				label += " · " + n.Address
			}
			if n.MAC != "" {
				label += " · " + n.MAC
			}
			if n.Down {
				label += " · scollegata"
			}
			guest := prefix + "guest-" + strconv.Itoa(r.VMID)
			if previous := target.Links[guest]; previous != "" {
				label = previous + " / " + label
			}
			target.Links[guest] = label
		}
	}
	out := make([]topologyPVE, 0, len(order))
	for _, id := range order {
		out = append(out, *networks[id])
	}
	return out
}
