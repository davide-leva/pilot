package catalog

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

func IngressKind(k string) bool {
	return k == "routes" || k == "locations" || k == "redirects" || k == "streams"
}

var hostname = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*$`)
var prefix = regexp.MustCompile(`^/[a-zA-Z0-9_/-]+$`)

func StreamTarget(raw string) string {
	h, p, e := net.SplitHostPort(raw)
	port, err := strconv.ParseUint(p, 10, 16)
	if e != nil || err != nil || port == 0 || !hostname.MatchString(h) {
		return ""
	}
	return net.JoinHostPort(strings.ToLower(h), strconv.Itoa(int(port)))
}
func RedirectTarget(raw string) string {
	u, e := url.Parse(raw)
	if e != nil || !ValidEndpoint(raw) || !hostname.MatchString(u.Host) || u.ForceQuery || u.Path != "" && u.Path != "/" {
		return ""
	}
	return u.Scheme + "://" + strings.ToLower(u.Host)
}
func RedirectCode(n int) bool { return n == 301 || n == 302 || n == 303 || n == 307 || n == 308 }

func (a Adapter) ingress(ctx context.Context, s Snapshot) error {
	var redirects []struct {
		ID       int
		Domains  []string `json:"domain_names"`
		Code     int      `json:"forward_http_code"`
		Scheme   string   `json:"forward_scheme"`
		Target   string   `json:"forward_domain_name"`
		Preserve bool     `json:"preserve_path"`
		Advanced string   `json:"advanced_config"`
		Cert     int      `json:"certificate_id"`
		Enabled  *bool
	}
	var streams []struct {
		ID       int
		Incoming int    `json:"incoming_port"`
		Host     string `json:"forwarding_host"`
		Port     int    `json:"forwarding_port"`
		TCP      bool   `json:"tcp_forwarding"`
		UDP      bool   `json:"udp_forwarding"`
		Cert     int    `json:"certificate_id"`
		Enabled  *bool
	}
	if a.get(ctx, "/api/nginx/redirection-hosts", &redirects) != nil || redirects == nil || a.get(ctx, "/api/nginx/streams", &streams) != nil || streams == nil {
		return ErrProvider
	}
	for _, r := range redirects {
		if r.ID < 1 || len(r.Domains) == 0 || r.Enabled == nil || r.Target == "" {
			return ErrProvider
		}
		for _, d := range r.Domains {
			d = strings.ToLower(d)
			s["redirects"] = append(s["redirects"], Resource{Key: strconv.Itoa(r.ID) + "/" + d, Domain: d, Upstream: r.Scheme + "://" + r.Target, Code: r.Code, Preserve: r.Preserve, Custom: r.Advanced != "", Enabled: r.Enabled, TLS: r.Cert > 0})
		}
	}
	for _, r := range streams {
		if r.ID < 1 || r.Enabled == nil || r.Port < 1 || r.Port > 65535 || r.Incoming < 1 || r.Incoming > 65535 || r.Host == "" || !r.TCP && !r.UDP {
			return ErrProvider
		}
		protocol := "tcp"
		if r.UDP {
			protocol = "udp"
			if r.TCP {
				protocol = "tcp+udp"
			}
		}
		s["streams"] = append(s["streams"], Resource{Key: strconv.Itoa(r.ID), Name: fmt.Sprintf("%s · NPM #%d", strings.ToUpper(protocol), r.ID), Listen: fmt.Sprintf("0.0.0.0:%d", r.Incoming), Protocol: protocol, Upstream: net.JoinHostPort(r.Host, strconv.Itoa(r.Port)), Enabled: r.Enabled, TLS: r.Cert > 0})
	}
	return nil
}
func redirectCycle(s Snapshot, w Resource) bool {
	edges := map[string]string{}
	for _, r := range s["redirects"] {
		if r.Key == w.Key {
			r = w
		}
		u, e := url.Parse(r.Upstream)
		if e != nil {
			return true
		}
		edges[r.Domain] = strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	}
	seen := map[string]bool{}
	for name := w.Domain; name != ""; name = edges[name] {
		if seen[name] {
			return true
		}
		seen[name] = true
	}
	return false
}
func overlaps(s Snapshot, w Resource) bool {
	count := 0
	for _, l := range s["locations"] {
		if l.Domain != w.Domain {
			continue
		}
		if !prefix.MatchString(l.Path) {
			return true
		}
		if strings.HasPrefix(l.Path, w.Path) || strings.HasPrefix(w.Path, l.Path) {
			count++
		}
	}
	return count != 1
}
func streamCollision(s Snapshot, w Resource) bool {
	addr, e := netip.ParseAddrPort(w.Listen)
	if e != nil || addr.Port() == 0 {
		return true
	}
	for _, r := range s["streams"] {
		other, err := netip.ParseAddrPort(r.Listen)
		if err != nil || r.Key != w.Key && addr.Port() == other.Port() && (strings.Contains(r.Protocol, w.Protocol) || strings.Contains(w.Protocol, r.Protocol)) {
			return true
		}
	}
	return false
}
