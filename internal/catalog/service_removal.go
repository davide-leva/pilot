package catalog

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A removal can only address a previously bound ID. Never derive the ID
// from a name lookup, even when resuming an interrupted removal.
type ServiceRemoval struct {
	locations        []npmLocation
	adapter          Adapter
	kind, zone, path string
	item             Resource
}

func (a Adapter) PrepareServiceRemoval(ctx context.Context, panel, domain, zone, kind string, w Resource, paths ...ServicePath) (ServiceRemoval, error) {
	var zero ServiceRemoval
	if !PublicationEnabled(panel) || domain == "" {
		return zero, ErrUnsupported
	}
	m := ServiceRemoval{adapter: a, kind: kind, zone: zone, item: w}
	switch kind {
	case "records":
		if !ValidDNSZone(a.Endpoint, zone) || (a.Endpoint == Cloudflare && !ZoneID.MatchString(w.Key)) || (isTechnitium(a.Endpoint) && !pilotMarker.MatchString(w.Key)) || w.Name != domain || (w.RecordType != "A" && w.RecordType != "AAAA") || w.Proxied {
			return zero, ErrUnsupported
		}
		m.path = "/zones/" + zone + "/dns_records/" + w.Key
	case "routes":
		id, name, _ := strings.Cut(w.Key, "/")
		if a.Endpoint != panel || !proxyID.MatchString(id) || name != domain || w.Domain != domain || w.Custom || w.Enabled == nil || !*w.Enabled {
			return zero, ErrUnsupported
		}
		locations, e := (Publication{Domain: domain, Paths: paths}).locations()
		if e != nil {
			return zero, e
		}
		m.locations = locations
		m.path = "/api/nginx/proxy-hosts/" + id
	default:
		return zero, ErrUnsupported
	}
	exists, err := m.check(ctx)
	if err != nil {
		return zero, err
	}
	if !exists {
		// A missing detail endpoint alone does not establish absence.
		state, err := a.Read(ctx, kind, zone)
		if err != nil || m.present(state) {
			return zero, ErrProvider
		}
	}
	return m, nil
}

// Require the same configuration as the last successful publication or edit.
// In particular an NPM ID can cover several domains or extra locations.
func (m ServiceRemoval) check(ctx context.Context) (bool, error) {
	w := m.item
	if m.kind == "records" {
		if isTechnitium(m.adapter.Endpoint) {
			s, err := m.adapter.Technitium(ctx, m.zone)
			if err != nil {
				return false, err
			}
			for _, r := range s["records"] {
				if r.Key == w.Key {
					if r.Custom || r.Name != w.Name || r.Value != w.Value || r.TTL != w.TTL || r.RecordType != w.RecordType {
						return false, ErrUnsupported
					}
					return true, nil
				}
			}
			return false, nil
		}
		var reply dnsReceipt
		if err := m.adapter.get(ctx, m.path, &reply); err != nil {
			if errors.Is(err, errProviderNotFound) {
				return false, nil
			}
			return false, err
		}
		r := reply.Result.resource()
		if !reply.Success || reply.Result.Proxied == nil || r.Key != w.Key || r.Name != w.Name || r.RecordType != w.RecordType || r.Value != w.Value || r.TTL != w.TTL || r.Proxied != w.Proxied || (w.CreatedOn != "" && w.CreatedOn != r.CreatedOn) {
			return false, ErrUnsupported
		}
	} else {
		var h struct {
			ID          int
			Domains     []string `json:"domain_names"`
			Locations   []npmLocation
			Advanced    string `json:"advanced_config"`
			Access      int    `json:"access_list_id"`
			Scheme      string `json:"forward_scheme"`
			Host        string `json:"forward_host"`
			Port        int    `json:"forward_port"`
			Enabled     bool
			Certificate int  `json:"certificate_id"`
			Websocket   bool `json:"allow_websocket_upgrade"`
		}
		if err := m.adapter.get(ctx, m.path, &h); err != nil {
			if errors.Is(err, errProviderNotFound) {
				return false, nil
			}
			return false, err
		}
		origin := h.Scheme + "://" + net.JoinHostPort(strings.Trim(h.Host, "[]"), strconv.Itoa(h.Port))
		if fmt.Sprint(h.ID)+"/"+w.Domain != w.Key || len(h.Domains) != 1 || h.Domains[0] != w.Domain || !slices.Equal(h.Locations, m.locations) || (h.Advanced != "" && h.Advanced != onlineConfig) || h.Access != 0 ||
			!h.Enabled || (h.Certificate > 0) != w.TLS || h.Websocket != w.Websocket || origin != w.Upstream {
			return false, ErrUnsupported
		}
	}
	return true, nil
}

func (m ServiceRemoval) Remove(ctx context.Context) (Snapshot, error) {
	if m.path == "" {
		return nil, ErrUnsupported
	}
	exists, err := m.check(ctx)
	if err != nil {
		return nil, err
	}
	if exists {
		var reply any
		// A timeout can follow a successful deletion. Only retry reads.
		if m.kind == "records" && isTechnitium(m.adapter.Endpoint) {
			err = m.adapter.writeTechnitium(ctx, m.zone, "delete", m.item, "")
		} else {
			err = m.adapter.request(ctx, "DELETE", m.path, nil, &reply)
		}
		if errors.Is(err, ErrProviderDenied) {
			return nil, err
		}
	}
	for _, delay := range []time.Duration{0, 300 * time.Millisecond, time.Second, 2 * time.Second} {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
		}
		snapshot, e := m.adapter.Read(ctx, m.kind, m.zone)
		if e != nil {
			continue
		}
		if !m.present(snapshot) {
			if err != nil {
				if stillThere, e := m.check(ctx); e != nil || stillThere {
					continue
				}
			}
			return snapshot, nil
		}
	}
	return nil, ErrProvider
}

func (m ServiceRemoval) present(snapshot Snapshot) bool {
	for _, r := range snapshot[m.kind] {
		if r.Key == m.item.Key {
			return true
		}
	}
	return false
}
