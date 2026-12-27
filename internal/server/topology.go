package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
)

type mapDevice struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Address string `json:"address"`
	CIDR    string `json:"cidr"`
	Notes   string `json:"notes"`
}
type mapLink struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Label  string `json:"label"`
}
type mapPosition struct {
	X int `json:"x"`
	Y int `json:"y"`
}
type networkTopology struct {
	PVE       []topologyPVE          `json:"pve,omitempty"`
	Bindings  map[string]string      `json:"pve_bindings,omitempty"`
	GuestIDs  map[string]int32       `json:"guest_ids,omitempty"`
	HostKinds map[string]string      `json:"host_kinds,omitempty"`
	Revision  int64                  `json:"revision"`
	Devices   []mapDevice            `json:"devices"`
	Links     []mapLink              `json:"links"`
	Positions map[string]mapPosition `json:"positions"`
	Editable  bool                   `json:"editable,omitempty"`
}

var deviceID = regexp.MustCompile(`^device-[a-f0-9]{32}$`)

func validDeviceKind(kind string) bool {
	switch kind {
	case "switch", "router", "firewall", "ap", "nas", "server", "pc", "printer", "camera", "internet", "other", "vm", "pve", "lxc":
		return true
	}
	return false
}

func (m *networkTopology) validate(nodes, resources map[string]bool) bool {
	if len(m.GuestIDs) > 3000 {
		return false
	}
	if m.Devices == nil || m.Links == nil || m.Positions == nil || len(m.Devices) > 500 || len(m.Links) > 2000 || len(m.Positions) > 2500 || len(m.HostKinds) > 2500 {
		return false
	}
	// Only inventory hosts may carry an override. Manual devices have their own kind.
	for id, kind := range m.HostKinds {
		if !nodes[id] || id == "pilot-router" || !validDeviceKind(kind) {
			return false
		}
	}
	guestKinds := make(map[string]string, len(m.Devices))
	for i := range m.Devices {
		d := &m.Devices[i]
		d.Name = strings.TrimSpace(d.Name)
		if !deviceID.MatchString(d.ID) || nodes[d.ID] || d.Name == "" || len([]rune(d.Name)) > 80 || len([]rune(d.Notes)) > 500 || strings.ContainsAny(d.Name+d.Notes, "\x00") {
			return false
		}
		if !validDeviceKind(d.Kind) {
			return false
		}
		var ip netip.Addr
		if d.Address != "" {
			var err error
			ip, err = netip.ParseAddr(d.Address)
			if err != nil || ip.Zone() != "" {
				return false
			}
			d.Address = ip.String()
		}
		if d.CIDR != "" {
			prefix, err := netip.ParsePrefix(d.CIDR)
			if err != nil || ip.IsValid() && !prefix.Contains(ip) {
				return false
			}
			d.CIDR = prefix.Masked().String()
		}
		nodes[d.ID] = true
		guestKinds[d.ID] = d.Kind
	}
	for id, number := range m.GuestIDs {
		kind := m.HostKinds[id]
		if kind == "" {
			kind = guestKinds[id]
		}
		if number <= 0 || (kind != "vm" && kind != "lxc") {
			return false
		}
	}
	claimed := map[string]bool{}
	for host, target := range m.Bindings {
		if !nodes[host] || host == "pilot-router" {
			return false
		}
		if target == "none" {
			continue
		}
		if !resources[target] || claimed[target] {
			return false
		}
		claimed[target] = true
	}
	for id := range resources {
		nodes[id] = true
	}
	pairs := make(map[[2]string]bool)
	for _, link := range m.Links {
		a, b := link.Source, link.Target
		if a > b {
			a, b = b, a
		}
		pair := [2]string{a, b}
		if a == b || !nodes[a] || !nodes[b] || pairs[pair] || len([]rune(link.Label)) > 80 || strings.ContainsRune(link.Label, 0) {
			return false
		}
		pairs[pair] = true
	}
	for id, p := range m.Positions {
		if !nodes[id] || p.X < -100000 || p.X > 100000 || p.Y < -100000 || p.Y > 100000 {
			return false
		}
	}
	return true
}

func (a api) topology(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var raw, ids []byte
	var editable, router bool
	err := a.db.QueryRowContext(ctx, `SELECT network_topology,router IS NOT NULL,
 (SELECT username='admin' FROM users WHERE id=$1),
 (SELECT coalesce(json_agg(host_id::text),'[]') FROM agents) FROM pilot_setup`, ctx.Value(userKey{})).Scan(&raw, &router, &editable, &ids)
	if err != nil {
		unavailable(w)
		return
	}
	var hosts []string
	if json.Unmarshal(ids, &hosts) != nil {
		unavailable(w)
		return
	}
	nodes := map[string]bool{"pilot-router": router}
	for _, id := range hosts {
		nodes[id] = true
	}
	var inventory []topologyPVE
	resources := map[string]bool{}
	if editable {
		inventory, err = a.topologyPVE(ctx)
		if err != nil {
			unavailable(w)
			return
		}
		for _, item := range inventory {
			resources[item.ID] = item.Kind != "pvenet"
		}
	}
	var m networkTopology
	if r.Method == http.MethodPut {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
		dec.DisallowUnknownFields()
		if dec.Decode(&m) != nil || dec.Decode(new(any)) != io.EOF || !m.validate(nodes, resources) {
			fail(w, 400, "Controlla apparati, indirizzi e collegamenti della topologia.")
			return
		}
		m.PVE = nil // derived from inventory, never persist client-supplied nodes
		previous := m.Revision
		m.Revision++
		m.Editable = false
		raw, _ = json.Marshal(m)
		err = a.db.QueryRowContext(ctx, `UPDATE pilot_setup SET network_topology=$1 WHERE (network_topology->>'revision')::bigint=$2 RETURNING network_topology`, raw, previous).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 409, "Topologia cambiata. Annulla e aggiorna la mappa prima di riprovare.")
			return
		}
		if err != nil {
			unavailable(w)
			return
		}
	} else {
		if json.Unmarshal(raw, &m) != nil {
			unavailable(w)
			return
		}
		// Ignore references to agents or gateways that have since been removed.
		for id := range m.HostKinds {
			if !nodes[id] || id == "pilot-router" {
				delete(m.HostKinds, id)
			}
		}
		for _, d := range m.Devices {
			nodes[d.ID] = true
		}
		for id := range m.GuestIDs {
			if !nodes[id] {
				delete(m.GuestIDs, id)
			}
		}
		for host, target := range m.Bindings {
			if !editable || !nodes[host] || (target != "none" && !resources[target]) {
				delete(m.Bindings, host)
			}
		}
		for id := range resources {
			nodes[id] = true
		}
		links := m.Links[:0]
		for _, l := range m.Links {
			if nodes[l.Source] && nodes[l.Target] {
				links = append(links, l)
			}
		}
		m.Links = links
		for id := range m.Positions {
			if !nodes[id] {
				delete(m.Positions, id)
			}
		}
	}
	m.PVE = inventory
	m.Editable = editable
	json.NewEncoder(w).Encode(m)
}
