package monitor

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"pilot/internal/catalog"
)

// Part of the scheduler's target identity. Changing the zone or DNS server
// invalidates pending checks even when the service itself hasn't changed.
type probeDNS struct {
	zone, endpoint, server string
}

func (d probeDNS) inZone(host string) bool {
	name := strings.ToLower(strings.TrimSuffix(host, "."))
	return d.zone != "" && (name == d.zone || strings.HasSuffix(name, "."+d.zone))
}

func (d probeDNS) address(ctx context.Context) string {
	if d.server != "" {
		if ip, err := netip.ParseAddr(d.server); err == nil {
			return netip.AddrPortFrom(ip, 53).String()
		}
		if addr, err := netip.ParseAddrPort(d.server); err == nil && addr.Port() != 0 {
			return addr.String()
		}
		return ""
	}
	if d.endpoint == catalog.Cloudflare {
		// Discover the delegation, not the service address, through the local DNS.
		servers, err := net.DefaultResolver.LookupNS(ctx, d.zone+".")
		if err != nil {
			return ""
		}
		for _, ns := range servers {
			host := strings.ToLower(strings.TrimSuffix(ns.Host, "."))
			label, ok := strings.CutSuffix(host, ".ns.cloudflare.com")
			if ok && label != "" && !strings.ContainsAny(label, "./: ") {
				return net.JoinHostPort(host+".", "53")
			}
		}
	} else if d.endpoint != "" && d.endpoint == catalog.TechnitiumURL() {
		u, err := url.Parse(d.endpoint)
		if err == nil && u.Hostname() != "" {
			return net.JoinHostPort(u.Hostname(), "53")
		}
	}
	return ""
}

// Use a separate resolver per probe so concurrent checks don't share an
// in-flight lookup. Keep system resolution for Docker and other local names.
func (d probeDNS) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip}, nil
	}
	local := &net.Resolver{PreferGo: true}
	if !d.inZone(host) {
		return local.LookupNetIP(ctx, "ip", host)
	}
	name := strings.TrimSuffix(host, ".") + "."
	// A panel behind a reverse proxy may not expose DNS. Reserve time for
	// the system resolver and the actual HTTP request in that case.
	budget := time.Second
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)/3)
	}
	direct, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	if server := d.address(direct); server != "" {
		resolver := &net.Resolver{PreferGo: true, StrictErrors: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, server)
		}}
		ips, err := resolver.LookupNetIP(direct, "ip", name)
		var dnsErr *net.DNSError
		// Never replace a negative answer or unexpected address with a cached one.
		if err == nil || errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			return ips, err
		}
	}
	return local.LookupNetIP(ctx, "ip", name)
}
