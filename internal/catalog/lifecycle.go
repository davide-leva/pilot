package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Mutation struct {
	Action string   `json:"action"`
	Kind   string   `json:"kind"`
	Item   Resource `json:"item"`
}
type Prepared struct {
	Mutation
	Migration    *CertificateMigration
	ParentKey    string
	Fingerprint  [32]byte
	path, method string
	body         map[string]any
}

func (a Adapter) Prepare(ctx context.Context, zone string, m Mutation) (Prepared, error) {
	var zero Prepared
	migrating := m.Kind == "certs" && m.Action == "migrate"
	if !StaticWritable(a.Endpoint) && !(m.Kind == "certs" && (m.Action == "create" || m.Action == "renew" || migrating) && PublicationEnabled(a.Endpoint)) {
		return zero, ErrUnsupported
	}
	s, e := a.Read(ctx, m.Kind, zone)
	if e != nil {
		return zero, e
	}
	p := Prepared{Mutation: m, method: "POST"}
	w := m.Item
	k := m.Kind
	creating := m.Action == "create"
	if creating != (w.Key == "") || !creating && !migrating && m.Action != "delete" && !(k == "certs" && m.Action == "renew") {
		return zero, ErrUnsupported
	}
	if !creating {
		found := false
		for _, r := range s[k] {
			if r.Key == w.Key {
				w = r
				found = true
			}
		}
		if !found || w.Custom {
			return zero, ErrUnsupported
		}
		p.method = "DELETE"
	}
	p.Item = w
	var guard any
	if k == "records" {
		if !ValidDNSZone(a.Endpoint, zone) || isTechnitium(a.Endpoint) && w.Proxied {
			return zero, ErrUnsupported
		}
		p.path = "/zones/" + zone + "/dns_records"
		if creating {
			ip, err := netip.ParseAddr(w.Value)
			if isTechnitium(a.Endpoint) {
				if w.TTL == 1 {
					w.TTL = 300
				}
				if err == nil {
					w.Value = ip.String()
				}
				p.Item = w
			}
			valid := w.RecordType == "A" && err == nil && ip.Is4() || w.RecordType == "AAAA" && err == nil && ip.Is6() && ip.Zone() == "" || w.RecordType == "CNAME" && hostname.MatchString(w.Value) && w.Value != w.Name
			if !valid || w.TTL != 1 && (w.Proxied || w.TTL < 60 || w.TTL > 86400) {
				return zero, ErrUnsupported
			}
			for _, r := range s[k] {
				if r.Name == w.Name && (r.RecordType == "CNAME" || w.RecordType == "CNAME" || r.RecordType == w.RecordType && r.Value == w.Value) {
					return zero, ErrUnsupported
				}
			}
			p.body = map[string]any{"name": w.Name, "content": w.Value, "type": w.RecordType, "proxied": w.Proxied, "ttl": w.TTL}
		} else {
			if !isTechnitium(a.Endpoint) && !ZoneID.MatchString(w.Key) {
				return zero, ErrUnsupported
			}
			p.path += "/" + w.Key
		}
	} else {
		collection := map[string]string{"certs": "certificates", "routes": "proxy-hosts", "locations": "proxy-hosts", "redirects": "redirection-hosts", "streams": "streams"}[k]
		if collection == "" || dnsEndpoint(a.Endpoint) {
			return zero, ErrUnsupported
		}
		p.path = "/api/nginx/" + collection
		if creating && (k == "routes" || k == "redirects" || k == "certs") {
			for _, kind := range []string{"routes", "redirects", "certs"} {
				if (kind == "certs") != (k == "certs") {
					continue
				}
				for _, r := range s[kind] {
					if r.Domain == w.Domain {
						return zero, ErrUnsupported
					}
				}
			}
		}
		var doc map[string]any
		if !creating || k == "locations" {
			id, _, _ := strings.Cut(w.Key, "/")
			if creating {
				for _, r := range s["routes"] {
					if r.Domain == w.Domain && !r.Custom && r.Enabled != nil && *r.Enabled {
						if id != "" {
							return zero, ErrUnsupported
						}
						p.ParentKey = r.Key
						id, _, _ = strings.Cut(r.Key, "/")
					}
				}
			}
			if !proxyID.MatchString(id) {
				return zero, ErrUnsupported
			}
			p.path += "/" + id
			if a.get(ctx, p.path, &doc) != nil {
				return zero, ErrProvider
			}
			guard = doc
			if k != "streams" {
				names, _ := doc["domain_names"].([]any)
				if len(names) != 1 || names[0] != w.Domain {
					return zero, ErrUnsupported
				}
			}
			if k == "routes" {
				if l, _ := doc["locations"].([]any); len(l) > 0 {
					return zero, ErrUnsupported
				}
			}
			if k == "certs" {
				if migrating {
					if doc["provider"] != "other" && doc["provider"] != "letsencrypt" {
						return zero, ErrUnsupported
					}
					p.Migration = planCertificateMigration(s, w)
					p.method = ""
				} else if m.Action == "renew" {
					if doc["provider"] != "other" {
						return zero, ErrUnsupported
					}
					p.method = "POST"
					p.path += "/renew"
				} else {
					for _, group := range []string{"proxy-hosts", "redirection-hosts", "dead-hosts", "streams"} {
						var refs []struct {
							Certificate int `json:"certificate_id"`
						}
						if a.get(ctx, "/api/nginx/"+group, &refs) != nil || refs == nil {
							return zero, ErrProvider
						}
						for _, r := range refs {
							if strconv.Itoa(r.Certificate) == id {
								return zero, ErrUnsupported
							}
						}
					}
				}
			}
		}
		if creating {
			b := map[string]any{}
			p.body = b
			switch k {
			case "certs":
				// Production DNS-01 runs in Pilot, only after confirmation.
				p.body = nil
			case "routes", "locations":
				origin := ProxyOrigin(w.Upstream)
				if origin == "" {
					return zero, ErrUnsupported
				}
				u, _ := url.Parse(origin)
				if !hostname.MatchString(u.Hostname()) {
					return zero, ErrUnsupported
				}
				p.Item.Upstream = origin
				port, _ := strconv.Atoi(u.Port())
				b["forward_scheme"] = u.Scheme
				b["forward_host"] = u.Hostname()
				b["forward_port"] = port
				if k == "routes" {
					b["allow_websocket_upgrade"] = w.Websocket
					b["block_exploits"] = true
					b["access_list_id"] = 0
					b["locations"] = []any{}
				}
			case "redirects":
				if RedirectTarget(w.Upstream) == "" || !RedirectCode(w.Code) {
					return zero, ErrUnsupported
				}
				p.Item.Upstream = RedirectTarget(w.Upstream)
				s[k] = append(s[k], w)
				if redirectCycle(s, w) {
					return zero, ErrUnsupported
				}
				u, _ := url.Parse(p.Item.Upstream)
				b["forward_scheme"] = u.Scheme
				b["forward_domain_name"] = u.Host
				b["forward_http_code"] = w.Code
				b["preserve_path"] = w.Preserve
			case "streams":
				if StreamTarget(w.Upstream) == "" || streamCollision(s, w) || w.Protocol != "tcp" && w.Protocol != "udp" {
					return zero, ErrUnsupported
				}
				h, port, _ := net.SplitHostPort(w.Upstream)
				if h == proxyHost() {
					return zero, ErrUnsupported
				}
				var info struct {
					Version struct{ Major, Minor, Revision int }
				}
				if a.get(ctx, "/api/", &info) != nil || info.Version.Major != 2 || info.Version.Minor != 17 || info.Version.Revision != 1 {
					return zero, ErrUnsupported
				}
				n, e := liveNetwork(ctx)
				if e != nil {
					return zero, e
				}
				if e = n.check(w, 0); e != nil {
					return zero, e
				}
				guard = []any{n.Identity, n.admin()}
				addr, _ := netip.ParseAddrPort(w.Listen)
				dest, _ := strconv.Atoi(port)
				p.body = map[string]any{"incoming_port": addr.Port(), "forwarding_host": h, "forwarding_port": dest, "tcp_forwarding": w.Protocol == "tcp", "udp_forwarding": w.Protocol == "udp"}
			}
			if k == "routes" || k == "redirects" {
				var c Change
				if w.TLS && a.certificate(ctx, &c, w.Domain, 0, map[string]any{}) != nil {
					return zero, ErrUnsupported
				}
				b["domain_names"] = []string{w.Domain}
				b["certificate_id"] = c.Certificate
			}
		}
		if k == "locations" {
			locs, ok := doc["locations"].([]any)
			if !ok || !prefix.MatchString(w.Path) || doc["advanced_config"] != "" {
				return zero, ErrUnsupported
			}
			next := []any{}
			for _, v := range locs {
				row, ok := v.(map[string]any)
				if !ok {
					return zero, ErrUnsupported
				}
				if row["path"] != w.Path {
					next = append(next, v)
				}
			}
			if creating {
				s[k] = append(s[k], w)
				if overlaps(s, w) {
					return zero, ErrUnsupported
				}
				p.body["path"] = w.Path
				p.body["advanced_config"] = ""
				next = append(next, p.body)
			} else if len(next) != len(locs)-1 {
				return zero, ErrUnsupported
			}
			p.method = "PUT"
			p.body = map[string]any{"locations": next}
		}
	}
	raw, _ := json.Marshal([]any{p.Mutation, s, guard, p.body, p.path})
	p.Fingerprint = sha256.Sum256(raw)
	return p, nil
}
func (p Prepared) matches(r Resource) bool {
	w := p.Item
	if p.Action != "create" {
		return r.Key == w.Key
	}
	switch p.Kind {
	case "records":
		return r.Name == w.Name && r.RecordType == w.RecordType && r.Value == w.Value && r.TTL == w.TTL && r.Proxied == w.Proxied
	case "certs":
		return r.Domain == w.Domain
	case "locations":
		return r.Domain == w.Domain && r.Path == w.Path && r.Upstream == w.Upstream
	case "routes":
		return r.Domain == w.Domain && r.Upstream == w.Upstream && r.TLS == w.TLS && r.Websocket == w.Websocket
	case "redirects":
		return r.Domain == w.Domain && r.Upstream == w.Upstream && r.Code == w.Code && r.Preserve == w.Preserve && r.TLS == w.TLS
	case "streams":
		return r.Listen == w.Listen && r.Protocol == w.Protocol && r.Upstream == w.Upstream
	}
	return false
}
func (a Adapter) Execute(ctx context.Context, zone string, p Prepared) (Snapshot, Resource, error) {
	var empty Resource
	if !StaticWritable(a.Endpoint) || p.path == "" || p.Kind == "certs" && p.Action != "delete" {
		return nil, empty, ErrUnsupported
	}
	var reply, payload any
	if p.body != nil {
		payload = p.body
	}
	var err error
	if p.Kind == "records" && isTechnitium(a.Endpoint) {
		if p.Action == "create" {
			return a.createTechnitium(ctx, zone, p.Item)
		}
		err = a.writeTechnitium(ctx, zone, "delete", p.Item, "")
	} else {
		err = a.request(ctx, p.method, p.path, payload, &reply)
	}
	if errors.Is(err, ErrProviderDenied) {
		return nil, empty, ErrProviderDenied
	}
	// A lost DELETE response can still be verified by the exact key.
	// Never infer ownership of a new resource after an ambiguous POST.
	if err != nil && p.Action != "delete" {
		return nil, empty, ErrProvider
	}
	var s Snapshot
	var found Resource
	for attempt := 0; ; attempt++ {
		if attempt > 0 {
			if attempt > 5 {
				return nil, empty, ErrProvider
			}
			select {
			case <-ctx.Done():
				return nil, empty, ctx.Err()
			case <-time.After(250 * time.Millisecond << (attempt - 1)):
			}
		}
		s, err = a.Read(ctx, p.Kind, zone)
		if err != nil {
			if ctx.Err() != nil {
				return nil, empty, ctx.Err()
			}
			continue
		}
		found = Resource{}
		for _, r := range s[p.Kind] {
			if p.matches(r) {
				if found.Key != "" {
					return nil, empty, ErrProvider
				}
				found = r
			}
		}
		if (found.Key == "") == (p.Action == "delete") {
			break
		}
	}
	if p.Kind == "certs" && p.Action != "delete" {
		expiry, _ := time.Parse(time.RFC3339, found.Expires)
		old, _ := time.Parse(time.RFC3339, p.Item.Expires)
		if !expiry.After(time.Now()) || !expiry.After(old) {
			return nil, empty, ErrProvider
		}
	}
	return s, found, nil
}
