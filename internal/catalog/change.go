package catalog

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Raw fields, including opaque NPM directives, stay in memory only.
// Store the fingerprint and expose only the filtered comparison.
type Change struct {
	Comparison       Comparison `json:"comparison"`
	Fingerprint      [32]byte   `json:"-"`
	Certificate      int        `json:"certificate,omitempty"`
	path, method     string
	technitiumZone   string
	fields, previous map[string]any
	roots            *x509.CertPool
	network          *networkState
	guard            map[string]any
}

var proxyID = regexp.MustCompile("^[1-9][0-9]*$")
var ErrRestored = errors.New("verifica fallita, configurazione del proxy ripristinata")
var ErrUnsupported = errors.New("regola non supportata o in conflitto. Verifica dominio, certificato e configurazione del provider")

func (a Adapter) Read(ctx context.Context, kind, zone string) (Snapshot, error) {
	if kind == "records" {
		if isTechnitium(a.Endpoint) {
			return a.Technitium(ctx, zone)
		}
		return a.Cloudflare(ctx, zone)
	}
	return a.NPM(ctx)
}

func (a Adapter) Plan(ctx context.Context, zone string, rule Binding) (Change, error) {
	var c Change
	state, err := a.Read(ctx, rule.Kind, zone)
	if err != nil {
		return c, err
	}
	return a.plan(ctx, zone, rule, state, false)
}

func (a Adapter) plan(ctx context.Context, zone string, rule Binding, state Snapshot, serviceEdit bool) (Change, error) {
	var c Change
	c.Comparison = Compare(state, []Binding{rule}, true)[0]
	if c.Comparison.Status == "aligned" {
		return c, nil
	}
	if c.Comparison.Status != "changed" {
		return c, ErrUnsupported
	}
	want := c.Comparison.Desired
	var document map[string]any
	c.fields = map[string]any{}
	switch rule.Kind {
	case "records":
		if isTechnitium(a.Endpoint) {
			for _, r := range state["records"] {
				if r.Key != want.Key {
					continue
				}
				if r.Custom || r.TTL != want.TTL || want.Proxied || r.Value == want.Value {
					return c, ErrUnsupported
				}
				c.technitiumZone = zone
				c.previous = map[string]any{"content": r.Value}
				document = c.previous
				c.fields["content"] = want.Value
			}
			if c.previous == nil {
				return c, ErrUnsupported
			}
			break
		}
		if !ZoneID.MatchString(want.Key) || (want.RecordType != "A" && want.RecordType != "AAAA" && want.RecordType != "CNAME") {
			return c, ErrUnsupported
		}
		c.method = "PATCH"
		c.path = "/zones/" + zone + "/dns_records/" + want.Key
		var response struct {
			Success bool
			Result  map[string]any
		}
		if a.get(ctx, c.path, &response) != nil || !response.Success {
			return c, ErrProvider
		}
		document = response.Result
		if document["id"] != want.Key || document["name"] != want.Name || document["type"] != want.RecordType {
			return c, ErrUnsupported
		}
		for _, item := range state["records"] {
			if item.Key == want.Key && (item.Value != document["content"] || item.TTL != want.TTL || item.Proxied != want.Proxied) {
				return c, ErrUnsupported
			}
		}
		c.previous = map[string]any{"content": document["content"]}
		c.fields["content"] = want.Value
	case "routes", "locations", "redirects", "streams":
		id, _, _ := strings.Cut(want.Key, "/")
		if !proxyID.MatchString(id) {
			return c, ErrUnsupported
		}
		c.method = "PUT"
		resource := "proxy-hosts"
		if rule.Kind == "redirects" {
			resource = "redirection-hosts"
		}
		if rule.Kind == "streams" {
			resource = "streams"
		}
		c.path = "/api/nginx/" + resource + "/" + id
		if a.get(ctx, c.path, &document) != nil {
			return c, ErrProvider
		}
		domains, _ := document["domain_names"].([]any)
		meta, _ := document["meta"].(map[string]any)
		if document["enabled"] != true || meta["nginx_online"] != true {
			return c, ErrUnsupported
		}
		c.guard = map[string]any{}
		for _, k := range []string{"domain_names", "advanced_config", "locations", "forward_scheme", "forward_host", "forward_port", "certificate_id", "ssl_forced", "hsts_enabled", "http2_support", "allow_websocket_upgrade", "preserve_path", "forward_domain_name", "forward_http_code", "tcp_forwarding", "udp_forwarding", "incoming_port", "forwarding_host", "forwarding_port"} {
			c.guard[k] = document[k]
		}
		if rule.Kind == "streams" {
			if e := a.streamPlan(ctx, &c, document); e != nil {
				return c, e
			}
		} else if len(domains) != 1 || domains[0] != want.Domain {
			return c, ErrUnsupported
		}
		if rule.Kind == "locations" {
			if err := c.locationFields(document); err != nil {
				return c, err
			}
		} else if rule.Kind == "redirects" {
			if RedirectTarget(want.Upstream) == "" || !RedirectCode(want.Code) || document["ssl_forced"] == true {
				return c, ErrUnsupported
			}
			u, _ := url.Parse(want.Upstream)
			c.fields = map[string]any{"forward_domain_name": u.Host, "forward_scheme": u.Scheme, "forward_http_code": float64(want.Code), "preserve_path": want.Preserve}
		} else if rule.Kind == "routes" {
			if document["advanced_config"] != "" && document["advanced_config"] != onlineConfig {
				return c, ErrUnsupported
			}
			// Reject drift between the list and the single-object read.
			for _, item := range state["routes"] {
				if item.Key != want.Key {
					continue
				}
				old, _ := url.Parse(item.Upstream)
				cert, ok := document["certificate_id"].(float64)
				if !ok || (cert > 0) != item.TLS || old == nil || old.Hostname() != document["forward_host"] || old.Scheme != document["forward_scheme"] || old.Port() != fmt.Sprint(document["forward_port"]) || item.Websocket != document["allow_websocket_upgrade"] || want.Enabled == nil || !*want.Enabled {
					return c, ErrUnsupported
				}
			}
			origin := ProxyOrigin(want.Upstream)
			if origin == "" {
				return c, ErrUnsupported
			}
			u, _ := url.Parse(origin)
			port, _ := strconv.Atoi(u.Port())
			for k, v := range map[string]any{"forward_host": u.Hostname(), "forward_port": float64(port), "forward_scheme": u.Scheme, "allow_websocket_upgrade": want.Websocket} {
				if document[k] != v {
					c.fields[k] = v
				}
			}
		}
		if rule.Kind == "routes" || rule.Kind == "locations" {
			current, ok := document["certificate_id"].(float64)
			if !ok {
				return c, ErrUnsupported
			}
			if rule.Kind == "locations" {
				want.TLS = current > 0
			}
			if serviceEdit {
				// Only change TLS on an explicit toggle. Preserve the active
				// certificate (including a wildcard) during destination edits.
				if want.TLS != (current > 0) {
					if document["hsts_enabled"] == true || document["http2_support"] == true {
						return c, ErrUnsupported
					}
					cert := 0
					if want.TLS {
						var err error
						cert, err = publicationCertificate(state, want.Domain)
						if err != nil {
							return c, err
						}
					}
					c.fields["certificate_id"] = float64(cert)
					c.fields["ssl_forced"] = want.TLS
				}
			} else if want.TLS {
				if err := a.certificate(ctx, &c, want.Domain, current, document); err != nil {
					return c, err
				}
				if current == 0 {
					c.fields["certificate_id"] = float64(c.Certificate)
				}
			} else if !want.TLS && current != 0 {
				if document["ssl_forced"] == true || document["hsts_enabled"] == true || document["http2_support"] == true {
					return c, ErrUnsupported
				}
				c.fields["certificate_id"] = float64(0)
			}
		}
		c.previous = map[string]any{}
		for field := range c.fields {
			if reflect.DeepEqual(c.fields[field], document[field]) {
				delete(c.fields, field)
				continue
			}
			delete(c.guard, field)
			c.previous[field] = document[field]
		}
		if len(c.fields) == 0 {
			return c, ErrUnsupported
		}
	default:
		return c, ErrUnsupported
	}
	data, err := json.Marshal([]any{rule, c.Comparison, document, c.fields, zone})
	if err != nil {
		return c, ErrProvider
	}
	c.Fingerprint = sha256.Sum256(data)
	return c, nil
}

func (a Adapter) Apply(ctx context.Context, c Change) error {
	if len(c.fields) == 0 || !Writable(a.Endpoint) && (c.Comparison.Service != "" || !StaticWritable(a.Endpoint)) {
		return ErrUnsupported
	}
	if c.technitiumZone != "" {
		return a.updateTechnitium(ctx, c, false)
	}
	return a.apply(ctx, c, func() bool { return c.probe(ctx) == nil })
}

func (a Adapter) apply(ctx context.Context, c Change, verify func() bool) error {
	var result struct{ Success bool }
	if c.method == "PUT" && !a.proxyMatches(ctx, c, c.previous, true) {
		return ErrUnsupported
	}
	// A lost PUT response can still mean the change reached NPM. Read it back.
	writeErr := a.request(ctx, c.method, c.path, c.fields, &result)
	if c.method != "PUT" {
		if writeErr != nil || !result.Success {
			return ErrProvider
		}
		return nil
	}
	if writeErr == nil && a.proxyMatches(ctx, c, c.fields, true) && verify() {
		return nil
	}
	// Revert only our own fields, and only while they still hold the values we wrote.
	if a.proxyMatches(ctx, c, c.fields, false) && a.request(ctx, "PUT", c.path, c.previous, &result) == nil && a.proxyMatches(ctx, c, c.previous, true) {
		return ErrRestored
	}
	return ErrProvider
}

func (a Adapter) proxyMatches(ctx context.Context, c Change, fields map[string]any, online bool) bool {
	var doc map[string]any
	if a.get(ctx, c.path, &doc) != nil {
		return false
	}
	meta, _ := doc["meta"].(map[string]any)
	if online && meta["nginx_online"] != true {
		return false
	}
	for k, v := range c.guard {
		if !reflect.DeepEqual(doc[k], v) {
			return false
		}
	}
	if doc["enabled"] != true {
		return false
	}
	for k, v := range fields {
		if !reflect.DeepEqual(doc[k], v) {
			return false
		}
	}
	return true
}

func (c Change) probe(ctx context.Context) error {
	w := c.Comparison.Desired
	if c.Comparison.Kind == "streams" {
		return c.probeStream(ctx)
	}
	path := "/"
	if c.Comparison.Kind == "locations" {
		path = w.Path
	}
	if c.Comparison.Kind == "redirects" {
		path = "/pilot/check?one=1&two=a%20b"
	}
	transport := &http.Transport{DisableKeepAlives: true}
	scheme := "http"
	if c.roots != nil {
		scheme = "https"
		transport.TLSClientConfig = &tls.Config{ServerName: c.Comparison.Desired.Domain, RootCAs: c.roots, MinVersion: tls.VersionTLS12}
	}
	// No provider token, ambient proxy or redirects on the data plane.
	client := http.Client{Transport: transport, Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for i := 0; i < 5; i++ {
		// Let nginx retire workers with the previous configuration.
		select {
		case <-ctx.Done():
			return ErrProvider
		case <-time.After(300 * time.Millisecond):
		}
		req, err := http.NewRequestWithContext(ctx, "HEAD", scheme+"://"+net.JoinHostPort(proxyHost(), map[string]string{"http": "80", "https": "443"}[scheme])+path, nil)
		if err != nil {
			return ErrProvider
		}
		req.Host = c.Comparison.Desired.Domain
		res, err := client.Do(req)
		if err == nil {
			res.Body.Close()
			if c.Comparison.Kind == "redirects" {
				expected := w.Upstream
				if w.Preserve {
					expected += path
				}
				if res.StatusCode == w.Code && res.Header.Get("Location") == expected {
					return nil
				}
				continue
			}
			if c.Comparison.Kind == "locations" {
				if res.StatusCode < 200 || res.StatusCode >= 300 {
					continue
				}
			}
			if res.StatusCode >= 200 && res.StatusCode < 500 {
				return nil
			}
		}
	}
	return ErrProvider
}

// NPM replaces the entire locations array. Keep opaque directives in memory,
// copy only the selected entry and compare the entire array after the PUT.
func (c *Change) locationFields(doc map[string]any) error {
	w := c.Comparison.Desired
	locs, ok := doc["locations"].([]any)
	if !ok || !prefix.MatchString(w.Path) || ProxyOrigin(w.Upstream) == "" {
		return ErrUnsupported
	}
	u, _ := url.Parse(w.Upstream)
	if !hostname.MatchString(u.Hostname()) {
		return ErrUnsupported
	}
	p, _ := strconv.Atoi(u.Port())
	next := append([]any(nil), locs...)
	found := false
	for i, l := range locs {
		m, ok := l.(map[string]any)
		if !ok {
			return ErrUnsupported
		}
		if m["path"] != w.Path {
			continue
		}
		if found {
			return ErrUnsupported
		}
		found = true
		edited := map[string]any{}
		for k, v := range m {
			edited[k] = v
		}
		edited["forward_scheme"] = u.Scheme
		edited["forward_host"] = u.Hostname()
		edited["forward_port"] = float64(p)
		next[i] = edited
	}
	if !found {
		return ErrUnsupported
	}
	c.fields["locations"] = next
	return nil
}

func (a Adapter) certificate(ctx context.Context, c *Change, domain string, current float64, document map[string]any) error {
	var certs []struct {
		Provider string
		Expires  string `json:"expires_on"`
		ID       int
		Domains  []string `json:"domain_names"`
		Meta     struct{ Certificate string }
	}
	if a.get(ctx, "/api/nginx/certificates", &certs) != nil {
		return ErrProvider
	}
	state := Snapshot{}
	for _, cert := range certs {
		if current != 0 && current != float64(cert.ID) {
			continue
		}
		for _, name := range cert.Domains {
			state["certs"] = append(state["certs"], certificateResource(cert.ID, name, cert.Expires))
		}
	}
	if current == 0 {
		a.markReplacements(ctx, state)
	}
	id, err := publicationCertificate(state, domain)
	if err != nil {
		return err
	}
	current = float64(id)
	for _, cert := range certs {
		if cert.ID <= 0 || (current != 0 && current != float64(cert.ID)) {
			continue
		}
		if cert.Provider == "letsencrypt" {
			if c.Certificate != 0 {
				return ErrUnsupported
			}
			roots, e := x509.SystemCertPool()
			if e != nil {
				return ErrUnsupported
			}
			c.Certificate = cert.ID
			c.roots = roots
			document["pilot_cert_expiry"] = cert.Expires
			continue
		}
		roots := x509.NewCertPool()
		block, _ := pem.Decode([]byte(cert.Meta.Certificate))
		if block == nil {
			continue
		}
		leaf, e := x509.ParseCertificate(block.Bytes)
		if e != nil {
			continue
		}
		roots.AddCert(leaf)
		if _, e = leaf.Verify(x509.VerifyOptions{DNSName: domain, Roots: roots}); e != nil {
			continue
		}
		if c.Certificate != 0 {
			return ErrUnsupported
		}
		c.Certificate = cert.ID
		c.roots = roots
		document["pilot_cert_hash"] = sha256.Sum256([]byte(cert.Meta.Certificate))
	}
	if c.Certificate == 0 {
		return errors.New("serve un certificato locale univoco per il dominio")
	}

	return nil
}

// ReleaseHealth checks the certificate and always connects to the configured
// proxy. Neither the repository nor the service chooses the network address.
func (a Adapter) ReleaseHealth(ctx context.Context, domain, path string) bool {
	if !Writable(a.Endpoint) || dnsEndpoint(a.Endpoint) {
		return false
	}
	var c Change
	if a.certificate(ctx, &c, domain, 0, map[string]any{}) != nil {
		return false
	}
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{ServerName: domain, RootCAs: c.roots, MinVersion: tls.VersionTLS12}}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://"+net.JoinHostPort(proxyHost(), "443")+path, nil)
	if err != nil {
		return false
	}
	req.Host = domain
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode >= 200 && res.StatusCode < 300
}

func (a Adapter) ValidCertificate(ctx context.Context, domain, key string) bool {
	var c Change
	prefix, name, _ := strings.Cut(key, "/")
	id, err := strconv.Atoi(prefix)
	if err != nil || id < 1 {
		return false
	}
	if !coversDomain(name, domain) {
		return false
	}
	return a.certificate(ctx, &c, domain, float64(id), map[string]any{}) == nil && id == c.Certificate
}

// Restore only fields we wrote and only while they still match that write.
func (a Adapter) Restore(ctx context.Context, c Change) bool {
	if !Writable(a.Endpoint) || len(c.previous) == 0 {
		return false
	}
	var result struct{ Success bool }
	if c.technitiumZone != "" {
		return a.updateTechnitium(ctx, c, true) == nil
	}
	if c.method == "PUT" && !dnsEndpoint(a.Endpoint) {
		return a.proxyMatches(ctx, c, c.fields, true) && a.request(ctx, "PUT", c.path, c.previous, &result) == nil && a.proxyMatches(ctx, c, c.previous, true)
	}
	if c.method != "PATCH" || a.Endpoint != Cloudflare {
		return false
	}
	matches := func(value any) bool {
		var response struct {
			Success bool
			Result  map[string]any
		}
		want := c.Comparison.Desired
		return a.get(ctx, c.path, &response) == nil && response.Success && response.Result["id"] == want.Key && response.Result["name"] == want.Name && response.Result["type"] == want.RecordType && response.Result["content"] == value
	}
	return matches(c.fields["content"]) && a.request(ctx, "PATCH", c.path, c.previous, &result) == nil && result.Success && matches(c.previous["content"])
}
