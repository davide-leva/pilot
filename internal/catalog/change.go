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
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Change only retains the approved fields. The complete provider document
// contributes to the fingerprint but is never stored in Pilot or sent to the UI.
type Change struct {
	Comparison       Comparison `json:"comparison"`
	Fingerprint      [32]byte   `json:"-"`
	Certificate      int        `json:"certificate,omitempty"`
	path, method     string
	fields, previous map[string]any
	roots            *x509.CertPool
}

var proxyID = regexp.MustCompile("^[1-9][0-9]*$")
var ErrRestored = errors.New("verifica fallita, configurazione del proxy ripristinata")
var ErrUnsupported = errors.New("regola non supportata o in conflitto. Verifica dominio, certificato e configurazione del provider")

func (a Adapter) Read(ctx context.Context, kind, zone string) (Snapshot, error) {
	if kind == "records" {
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
		c.fields["content"] = want.Value
	case "routes":
		id, _, _ := strings.Cut(want.Key, "/")
		if !proxyID.MatchString(id) {
			return c, ErrUnsupported
		}
		c.method = "PUT"
		c.path = "/api/nginx/proxy-hosts/" + id
		if a.get(ctx, c.path, &document) != nil {
			return c, ErrProvider
		}
		domains, _ := document["domain_names"].([]any)
		meta, _ := document["meta"].(map[string]any)
		if len(domains) != 1 || domains[0] != want.Domain || document["enabled"] != true || meta["nginx_online"] != true || document["advanced_config"] != "" {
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
		current, ok := document["certificate_id"].(float64)
		if !ok {
			return c, ErrUnsupported
		}
		if want.TLS {
			var certs []struct {
				ID      int
				Domains []string `json:"domain_names"`
				Meta    struct{ Certificate string }
			}
			if a.get(ctx, "/api/nginx/certificates", &certs) != nil {
				return c, ErrProvider
			}
			for _, cert := range certs {
				if cert.ID <= 0 || (current != 0 && current != float64(cert.ID)) || len(cert.Domains) != 1 || cert.Domains[0] != want.Domain {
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
				if _, e = leaf.Verify(x509.VerifyOptions{DNSName: want.Domain, Roots: roots}); e != nil {
					continue
				}
				if c.Certificate != 0 {
					return c, ErrUnsupported
				}
				c.Certificate = cert.ID
				c.roots = roots
				document["pilot_cert_hash"] = sha256.Sum256([]byte(cert.Meta.Certificate))
			}
			if c.Certificate == 0 {
				return c, errors.New("serve un certificato locale univoco per il dominio")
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
		c.previous = map[string]any{}
		for field := range c.fields {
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
	if !Lab || (a.Endpoint != Cloudflare && a.Endpoint != "http://npm:81") || len(c.fields) == 0 {
		return ErrUnsupported
	}
	var result struct{ Success bool }
	if a.request(ctx, c.method, c.path, c.fields, &result) != nil || (c.method == "PATCH" && !result.Success) {
		return ErrProvider
	}
	if c.method != "PUT" {
		return nil
	}
	if a.proxyMatches(ctx, c, c.fields, true) && c.probe(ctx) == nil {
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
	if !reflect.DeepEqual(doc["domain_names"], []any{c.Comparison.Desired.Domain}) || doc["advanced_config"] != "" || doc["enabled"] != true {
		return false
	}
	for k, v := range fields {
		if doc[k] != v {
			return false
		}
	}
	return true
}

func (c Change) probe(ctx context.Context) error {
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
		req, err := http.NewRequestWithContext(ctx, "HEAD", scheme+"://npm/", nil)
		if err != nil {
			return ErrProvider
		}
		req.Host = c.Comparison.Desired.Domain
		res, err := client.Do(req)
		if err == nil {
			res.Body.Close()
			if res.StatusCode >= 200 && res.StatusCode < 500 {
				return nil
			}
		}
	}
	return ErrProvider
}
