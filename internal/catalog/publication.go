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

	"pilot/internal/settings"
)

// Service publication covers creation and updates to a service's own NPM
// route. A pinned panel does not enable generic provider writes.
func PublicationEnabled(endpoint string) bool {
	if endpoint == "" || !ValidEndpoint(endpoint) || dnsEndpoint(endpoint) {
		return false
	}
	if pinned := os.Getenv("PILOT_SERVICE_PUBLISH_ORIGIN"); pinned != "" {
		return endpoint == pinned
	}
	_, err := ProxyIP(settings.Get("PILOT_PROXY_IP"))
	return Writable(endpoint) ||
		err == nil && endpoint == strings.TrimRight(settings.Get("PILOT_NPM_URL"), "/")
}

// ProxyIP is the client-facing address, independent of the management URL.
func ProxyIP(raw string) (string, error) {
	ip, err := netip.ParseAddr(strings.TrimSpace(raw))
	ip = ip.Unmap()
	if err != nil || !ip.IsGlobalUnicast() || ip.Zone() != "" {
		return "", errors.New("Inserisci l’IP del proxy in Impostazioni → Provider → Nginx Proxy Manager, senza protocollo o porta.")
	}
	return ip.String(), nil
}

type Publication struct {
	Paths       []ServicePath `json:"paths,omitempty"`
	Domain      string        `json:"domain"`
	Upstream    string        `json:"upstream"`
	TLS         bool          `json:"tls"`
	Websocket   bool          `json:"websocket"`
	Endpoint    string        `json:"endpoint"`
	Target      string        `json:"target"`
	Type        string        `json:"type"`
	Certificate int           `json:"certificate"`
	RouteKey    string        `json:"route_key"`
	RecordKey   string        `json:"record_key"`
}

func isIPv6Host(host string) bool {
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.Is6() && addr.Zone() == ""
}

func (p *Publication) Inspect(dns, proxy Snapshot) error {
	p.RecordKey, p.RouteKey, p.Certificate = "", "", 0
	target, err := ProxyIP(p.Target)
	if err != nil {
		return err
	}
	if _, err := p.locations(); err != nil {
		return err
	}
	p.Target = target
	p.Type = "A"
	if strings.Contains(target, ":") {
		p.Type = "AAAA"
	}
	p.Upstream = ProxyOrigin(p.Upstream)
	u, _ := url.Parse(p.Upstream)
	if p.Upstream == "" || !hostname.MatchString(u.Hostname()) && !isIPv6Host(u.Hostname()) || u.Hostname() == p.Domain {
		return errors.New("Usa una destinazione HTTP o HTTPS senza percorso e diversa dal dominio del servizio.")
	}
	for _, d := range dns["records"] {
		if d.Name != p.Domain {
			continue
		}
		if d.RecordType != "A" && d.RecordType != "AAAA" && d.RecordType != "CNAME" {
			continue
		}
		actual, _ := ProxyIP(d.Value)
		if d.Custom || p.RecordKey != "" || d.RecordType != p.Type || actual != p.Target || d.Proxied {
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
		if !p.matchesPaths(proxy, r.Key) || p.RouteKey != "" || r.Custom || r.Enabled == nil || !*r.Enabled || r.Upstream != p.Upstream || r.Websocket != p.Websocket || r.TLS != p.TLS {
			return errors.New("Il proxy esistente ha una configurazione diversa. Nessuna sovrascrittura.")
		}
		p.RouteKey = r.Key
		if p.TLS {
			if !validAssignment(proxy, p.Domain, r.CertificateID) {
				return errors.New("Il certificato assegnato al proxy non è valido per il dominio.")
			}
			p.Certificate = r.CertificateID
		}
	}
	if p.TLS && p.RouteKey == "" {
		p.Certificate, err = publicationCertificate(proxy, p.Domain)
		return err
	}
	return nil
}

func coversDomain(name, domain string) bool {
	_, parent, _ := strings.Cut(domain, ".")
	return name == domain || strings.Contains(parent, ".") && name == "*."+parent
}

func assignedLeaf(proxy Snapshot, domain string, id int) (Resource, bool) {
	for _, cert := range proxy["certs"] {
		if id < 1 || !coversDomain(cert.Domain, domain) || cert.Key != strconv.Itoa(id)+"/"+cert.Domain {
			continue
		}
		if expiry, e := time.Parse(time.RFC3339, cert.Expires); e == nil && expiry.After(time.Now()) {
			return cert, true
		}
	}
	return Resource{}, false
}

func validAssignment(proxy Snapshot, domain string, id int) bool {
	_, ok := assignedLeaf(proxy, domain, id)
	return ok
}

func publicationCertificate(proxy Snapshot, domain string) (int, error) {
	certificate := 0
	_, parent, _ := strings.Cut(domain, ".")
	for _, name := range []string{domain, "*." + parent} {
		for _, cert := range proxy["certs"] {
			expiry, e := time.Parse(time.RFC3339, cert.Expires)
			if cert.superseded || cert.Domain != name || name != domain && !strings.Contains(parent, ".") || e != nil || !expiry.After(time.Now()) {
				continue
			}
			id, _, _ := strings.Cut(cert.Key, "/")
			n, e := strconv.Atoi(id)
			if e != nil || n <= 0 || certificate != 0 && certificate != n {
				return 0, errors.New("Più certificati compatibili. Controlla NPM.")
			}
			certificate = n
		}
		if certificate != 0 {
			break
		}
	}
	if certificate == 0 {
		return 0, ErrCertificateMissing
	}
	return certificate, nil
}

type dnsReceipt struct {
	Success bool
	Result  dnsRecord
}

// Ensure creates at most one missing resource and verifies its fields. Existing
// matches are returned unchanged and retain their original ownership.
func (a Adapter) Ensure(ctx context.Context, p Publication, zone string, s Snapshot) (Snapshot, Resource, error) {
	var empty Resource
	if !PublicationEnabled(p.Endpoint) {
		return nil, empty, ErrUnsupported
	}
	kind, key := "routes", p.RouteKey
	if dnsEndpoint(a.Endpoint) {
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
		if isTechnitium(a.Endpoint) {
			return a.createTechnitium(ctx, zone, Resource{Name: p.Domain, RecordType: p.Type, Value: p.Target, TTL: 300})
		}
		if !ZoneID.MatchString(zone) {
			return nil, empty, ErrUnsupported
		}
		var reply dnsReceipt
		body := map[string]any{"name": p.Domain, "type": p.Type, "content": p.Target, "ttl": 300, "proxied": false}
		if err := a.request(ctx, "POST", "/zones/"+zone+"/dns_records", body, &reply); err != nil {
			return nil, empty, err
		}
		if !reply.Success || reply.Result.ID == "" {
			return nil, empty, ErrProvider
		}
		key = reply.Result.ID
		// Cloudflare returns the created record. Its paginated listing may still
		// reflect the previous state or have inconsistent page counts.
		if (reply.Result.Proxied == nil || reply.Result.TTL == 0 || reply.Result.Content == "" || reply.Result.Name == "" || reply.Result.Type == "") && ZoneID.MatchString(key) {
			// A partial receipt can be checked directly even when the zone
			// listing is lagging. Never construct a URL from an unchecked ID.
			var detail dnsReceipt
			if a.get(ctx, "/zones/"+zone+"/dns_records/"+key, &detail) == nil && detail.Success && detail.Result.ID == key {
				reply = detail
			}
		}
		record := reply.Result.resource()
		if reply.Result.Proxied != nil && record.TTL == 300 && p.matchesDNS(record) {
			for _, r := range s[kind] {
				if r.Key == key {
					return nil, empty, ErrProvider
				}
			}
			rows := s[kind]
			return Snapshot{kind: append(rows[:len(rows):len(rows)], record)}, record, nil
		}
	} else {
		u, e := url.Parse(p.Upstream)
		if e != nil || u.Hostname() == "" || p.TLS != (p.Certificate > 0) {
			return nil, empty, ErrUnsupported
		}
		locations, e := p.locations()
		if e != nil {
			return nil, empty, e
		}
		port, _ := strconv.Atoi(u.Port())
		body := map[string]any{"advanced_config": onlineConfig, "domain_names": []string{p.Domain}, "forward_scheme": u.Scheme, "forward_host": u.Hostname(), "forward_port": port, "certificate_id": p.Certificate, "ssl_forced": p.TLS, "allow_websocket_upgrade": p.Websocket, "block_exploits": true, "access_list_id": 0, "locations": locations}
		var reply struct{ ID int }
		if err := a.request(ctx, "POST", "/api/nginx/proxy-hosts", body, &reply); err != nil {
			return nil, empty, err
		}
		if reply.ID <= 0 {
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
			if ctx.Err() != nil {
				return nil, empty, ctx.Err()
			}
			continue
		}
		for _, r := range fresh[kind] {
			if r.Key != key {
				continue
			}
			if kind == "records" && p.matchesDNS(r) && r.TTL == 300 ||
				kind == "routes" && p.matchesPaths(fresh, key) && r.Domain == p.Domain && r.Upstream == p.Upstream && r.TLS == p.TLS && r.CertificateID == p.Certificate && (!p.TLS || validAssignment(fresh, p.Domain, r.CertificateID)) && r.Websocket == p.Websocket && r.Enabled != nil && *r.Enabled {
				return fresh, r, nil
			}
		}
	}
	return nil, empty, ErrProvider
}

func (p Publication) matchesDNS(r Resource) bool {
	actual, err := ProxyIP(r.Value)
	return err == nil && r.Name == p.Domain && r.RecordType == p.Type && actual == p.Target && !r.Proxied
}

// UpdateServiceRoute accepts only an existing, exclusive proxy bound to the
// service by the caller. Never take ownership of a route by domain alone.
func (a Adapter) UpdateServiceRoute(ctx context.Context, rule Binding) (Snapshot, Resource, error) {
	var empty Resource
	previous := rule.Desired
	origin := ProxyOrigin(rule.Upstream)
	u, err := url.Parse(origin)
	if !PublicationEnabled(a.Endpoint) || rule.Kind != "routes" || rule.Service == "" || previous.Key == "" ||
		err != nil || origin == "" || (!hostname.MatchString(u.Hostname()) && !isIPv6Host(u.Hostname())) || u.Hostname() == previous.Domain {
		return nil, empty, ErrUnsupported
	}
	rule.Upstream = origin
	state, err := a.NPM(ctx)
	if err != nil {
		return nil, empty, err
	}
	// Check both the provider identity and the last settings applied by Pilot.
	// Re-saving a service is safe even if a previous PUT already reached NPM.
	find := func(s Snapshot) (Resource, bool) {
		var found Resource
		for _, r := range s["routes"] {
			if r.Domain != previous.Domain {
				continue
			}
			if found.Key != "" || r.Key != previous.Key || r.Custom || r.Enabled == nil || !*r.Enabled {
				return empty, false
			}
			found = r
		}
		return found, found.Key != ""
	}
	live, ok := find(state)
	if !ok {
		return nil, empty, ErrUnsupported
	}
	if rule.TLS && live.TLS && !validAssignment(state, previous.Domain, live.CertificateID) {
		return nil, empty, errors.New("Il certificato assegnato al proxy non è valido per il dominio.")
	}
	if Compare(state, []Binding{rule}, true)[0].Status == "aligned" {
		return state, live, nil
	}
	if live.Upstream != previous.Upstream || live.TLS != previous.TLS || live.Websocket != previous.Websocket {
		return nil, empty, errors.New("Il proxy è stato modificato fuori da Pilot. Controlla la configurazione in NPM prima di salvare.")
	}
	change, err := a.plan(ctx, "", rule, state, true)
	if err != nil {
		return nil, empty, err
	}
	if change.method != "PUT" || len(change.fields) == 0 {
		return nil, empty, ErrUnsupported
	}
	// As on creation, verify the proxy configuration, independently of
	// whether the application implements HEAD or currently accepts traffic.
	err = a.apply(ctx, change, func() bool {
		var readErr error
		state, readErr = a.NPM(ctx)
		if readErr != nil {
			return false
		}
		live, ok = find(state)
		return ok && (!rule.TLS || validAssignment(state, previous.Domain, live.CertificateID)) && Compare(state, []Binding{rule}, true)[0].Status == "aligned"
	})
	if err != nil {
		return nil, empty, err
	}
	return state, live, nil
}
