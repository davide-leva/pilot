package catalog

import (
	"context"
	"errors"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Publication grants only the two create operations for a service. Enabling
// this for an explicitly pinned panel does not enable generic provider writes.
func PublicationEnabled(endpoint string) bool {
	return endpoint != "" && ValidEndpoint(endpoint) && endpoint != Cloudflare &&
		((Writable(endpoint) && Writable(Cloudflare)) || os.Getenv("PILOT_SERVICE_PUBLISH_ORIGIN") == endpoint)
}

type Publication struct {
	Domain      string `json:"domain"`
	Upstream    string `json:"upstream"`
	TLS         bool   `json:"tls"`
	Websocket   bool   `json:"websocket"`
	Endpoint    string `json:"endpoint"`
	Target      string `json:"target"`
	Type        string `json:"type"`
	Certificate int    `json:"certificate"`
	RouteKey    string `json:"route_key"`
	RecordKey   string `json:"record_key"`
}

func (p *Publication) Inspect(dns, proxy Snapshot) error {
	p.RecordKey, p.RouteKey, p.Certificate = "", "", 0
	panel, err := url.Parse(p.Endpoint)
	if err != nil || panel.Hostname() == "" {
		return ErrUnsupported
	}
	p.Target = strings.ToLower(panel.Hostname())
	if ip, e := netip.ParseAddr(p.Target); e == nil {
		p.Type = "A"
		if ip.Is6() {
			p.Type = "AAAA"
		}
		if ip.IsLoopback() || ip.IsUnspecified() || ip.Zone() != "" {
			return errors.New("Configura un indirizzo del proxy raggiungibile dai client.")
		}
	} else {
		p.Type = "CNAME"
		if !hostname.MatchString(p.Target) || !strings.Contains(p.Target, ".") || p.Target == p.Domain {
			return errors.New("Il pannello deve avere un nome DNS raggiungibile e diverso dal servizio.")
		}
	}
	p.Upstream = ProxyOrigin(p.Upstream)
	u, _ := url.Parse(p.Upstream)
	if p.Upstream == "" || !hostname.MatchString(u.Hostname()) || u.Hostname() == p.Domain {
		return errors.New("Usa una destinazione HTTP o HTTPS senza percorso e diversa dal dominio del servizio.")
	}
	for _, d := range dns["records"] {
		if d.Name != p.Domain {
			continue
		}
		if d.RecordType != "A" && d.RecordType != "AAAA" && d.RecordType != "CNAME" && p.Type != "CNAME" {
			continue
		}
		if p.RecordKey != "" || d.RecordType != p.Type || d.Value != p.Target || d.Proxied {
			return errors.New("Record DNS in conflitto. Nessun record verrà sovrascritto.")
		}
		p.RecordKey = d.Key
	}
	for _, r := range proxy["redirects"] {
		if r.Domain == p.Domain {
			return errors.New("Esiste già un redirect per questo dominio.")
		}
	}
	for _, r := range proxy["routes"] {
		if r.Domain != p.Domain {
			continue
		}
		if p.RouteKey != "" || r.Custom || r.Enabled == nil || !*r.Enabled || r.Upstream != p.Upstream || r.Websocket != p.Websocket || r.TLS != p.TLS {
			return errors.New("Il proxy esistente ha una configurazione diversa. Nessuna sovrascrittura.")
		}
		p.RouteKey = r.Key
	}
	if p.TLS && p.RouteKey == "" {
		_, parent, _ := strings.Cut(p.Domain, ".")
		for _, name := range []string{p.Domain, "*." + parent} {
			for _, cert := range proxy["certs"] {
				expiry, e := time.Parse(time.RFC3339, cert.Expires)
				if cert.Domain != name || e != nil || !expiry.After(time.Now()) {
					continue
				}
				id, _, _ := strings.Cut(cert.Key, "/")
				n, e := strconv.Atoi(id)
				if e != nil || n <= 0 || p.Certificate != 0 && p.Certificate != n {
					return errors.New("Più certificati compatibili. Controlla NPM.")
				}
				p.Certificate = n
			}
			if p.Certificate != 0 {
				break
			}
		}
		if p.Certificate == 0 {
			return errors.New("Manca un certificato TLS valido per il dominio su NPM. Caricalo prima di pubblicare.")
		}
	}
	return nil
}

// Ensure creates at most one missing resource, then reads it back. Existing
// matches are returned unchanged and retain their original ownership.
func (a Adapter) Ensure(ctx context.Context, p Publication, zone string, s Snapshot) (Snapshot, Resource, error) {
	var empty Resource
	if !PublicationEnabled(p.Endpoint) {
		return nil, empty, ErrUnsupported
	}
	kind, key := "routes", p.RouteKey
	if a.Endpoint == Cloudflare {
		kind, key = "records", p.RecordKey
	} else if a.Endpoint != p.Endpoint {
		return nil, empty, ErrUnsupported
	}
	if key != "" {
		for _, r := range s[kind] {
			if r.Key == key {
				return s, r, nil
			}
		}
		return nil, empty, ErrUnsupported
	}
	if kind == "records" {
		if !ZoneID.MatchString(zone) {
			return nil, empty, ErrUnsupported
		}
		var reply struct {
			Success bool
			Result  struct{ ID string }
		}
		body := map[string]any{"name": p.Domain, "type": p.Type, "content": p.Target, "ttl": 300, "proxied": false}
		if a.request(ctx, "POST", "/zones/"+zone+"/dns_records", body, &reply) != nil || !reply.Success || reply.Result.ID == "" {
			return nil, empty, ErrProvider
		}
		key = reply.Result.ID
	} else {
		u, e := url.Parse(p.Upstream)
		if e != nil || u.Hostname() == "" || p.TLS != (p.Certificate > 0) {
			return nil, empty, ErrUnsupported
		}
		port, _ := strconv.Atoi(u.Port())
		body := map[string]any{"domain_names": []string{p.Domain}, "forward_scheme": u.Scheme, "forward_host": u.Hostname(), "forward_port": port, "certificate_id": p.Certificate, "ssl_forced": p.TLS, "allow_websocket_upgrade": p.Websocket, "block_exploits": true, "access_list_id": 0, "locations": []any{}}
		var reply struct{ ID int }
		if a.request(ctx, "POST", "/api/nginx/proxy-hosts", body, &reply) != nil || reply.ID <= 0 {
			return nil, empty, ErrProvider
		}
		key = strconv.Itoa(reply.ID) + "/" + p.Domain
	}
	// The listing may lag behind a successful POST. Repeat only reads.
	for _, delay := range []time.Duration{0, 500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second} {
		if delay > 0 {
			select {
			case <-ctx.Done():
				return nil, empty, ctx.Err()
			case <-time.After(delay):
			}
		}
		fresh, err := a.Read(ctx, kind, zone)
		if err != nil {
			return nil, empty, err
		}
		for _, r := range fresh[kind] {
			if r.Key != key {
				continue
			}
			if kind == "records" && r.Name == p.Domain && r.RecordType == p.Type && r.Value == p.Target && !r.Proxied ||
				kind == "routes" && r.Domain == p.Domain && r.Upstream == p.Upstream && r.TLS == p.TLS && r.Websocket == p.Websocket && r.Enabled != nil && *r.Enabled {
				return fresh, r, nil
			}
		}
	}
	return nil, empty, ErrProvider
}
