package catalog

import (
	"net/url"
	"os"
	"pilot/internal/settings"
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
	return endpoint == Cloudflare || (endpoint == strings.TrimRight(settings.Get("PILOT_NPM_URL"), "/") && ValidEndpoint(endpoint) && strings.HasPrefix(endpoint, "https://"))
}

// StaticWritable grants only the administrator's resource workflow.
// An HTTP management endpoint must be pinned explicitly by the operator.
func StaticWritable(endpoint string) bool {
	if Writable(endpoint) {
		return true
	}
	if Lab || os.Getenv("PILOT_STATIC_WRITES") != "1" {
		return false
	}
	return endpoint == Cloudflare || (ValidEndpoint(endpoint) && endpoint == strings.TrimRight(settings.Get("PILOT_NPM_URL"), "/") && (strings.HasPrefix(endpoint, "https://") || endpoint == os.Getenv("PILOT_STATIC_NPM_ORIGIN")))
}

func proxyHost() string {
	if Lab {
		return "npm"
	}
	u, e := url.Parse(settings.Get("PILOT_NPM_URL"))
	if e != nil {
		return ""
	}
	return u.Hostname()
}
