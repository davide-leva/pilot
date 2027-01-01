package catalog

import (
	"net/url"
	"os"
	"pilot/internal/settings"
	"strings"
)

func dnsEndpoint(endpoint string) bool { return endpoint == Cloudflare || isTechnitium(endpoint) }

// The destination is instance configuration, never a URL from a plan.
func Writable(endpoint string) bool {
	if os.Getenv("PILOT_PROVIDER_WRITES") != "1" {
		return false
	}
	return dnsEndpoint(endpoint) || (endpoint == strings.TrimRight(settings.Get("PILOT_NPM_URL"), "/") && ValidEndpoint(endpoint) && strings.HasPrefix(endpoint, "https://"))
}

// Static resources use only the configured provider. Service writes remain
// separately authorized by Writable.
func StaticWritable(endpoint string) bool {
	return dnsEndpoint(endpoint) || (ValidEndpoint(endpoint) && endpoint == strings.TrimRight(settings.Get("PILOT_NPM_URL"), "/"))
}

func proxyHost() string {
	u, e := url.Parse(settings.Get("PILOT_NPM_URL"))
	if e != nil {
		return ""
	}
	return u.Hostname()
}
