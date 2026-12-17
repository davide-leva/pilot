package catalog

import (
	"net/url"
	"os"
	"strings"
)

// The destination is instance configuration, never a URL from a plan.
func Writable(endpoint string) bool {
	if Lab {
		return endpoint == Cloudflare || endpoint == "http://npm:81"
	}
	if os.Getenv("PILOT_PROVIDER_WRITES") != "1" {
		return false
	}
	return endpoint == Cloudflare || (endpoint == strings.TrimRight(os.Getenv("PILOT_NPM_URL"), "/") && ValidEndpoint(endpoint) && strings.HasPrefix(endpoint, "https://"))
}
func proxyHost() string {
	if Lab {
		return "npm"
	}
	u, e := url.Parse(os.Getenv("PILOT_NPM_URL"))
	if e != nil {
		return ""
	}
	return u.Hostname()
}
