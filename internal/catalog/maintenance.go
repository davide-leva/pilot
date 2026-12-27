package catalog

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

//go:embed maintenance.html
var maintenanceHTML string

//go:embed maintenance.conf
var maintenanceTemplate string

//go:embed maintenance-stream.conf
var streamTemplate string

//go:embed maintenance.js
var maintenanceJS string

//go:embed maintenance.css
var maintenanceCSS string

//go:embed maintenance-online.conf
var onlineTemplate string

func streamConfig(state string) string {
	return strings.NewReplacer("STATE", state, "SCRIPT", maintenanceJS, "STYLESHEET", maintenanceCSS).Replace(streamTemplate)
}

var onlineConfig = onlineTemplate + streamConfig("off")
var pageConfig = strings.Replace(maintenanceTemplate, "PAGE", strings.Replace(strings.TrimSpace(maintenanceHTML), "</main>", `</main><script src="/.pilot/maintenance.js" data-maintenance="$request_method"></script>`, 1), 1)

func maintenanceConfig(seconds int) string {
	return pageConfig + streamConfig("on:"+strconv.Itoa(seconds))
}

func pilotOnline(config string) bool {
	if config == onlineConfig {
		return true
	}
	if !strings.HasPrefix(config, onlineTemplate) {
		return false
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(config)))
	return digest == "8eac106217783cae8b8cb771359b62aab02576567c22cd856e8d4859d3bfdbc6" || digest == "35317f9631f6a586a71be416b6b7ca9c615367f262a23d5dafe13faab578ad1e" || digest == "0f43e9ffd0d112a494ffd6535d6854fcead0f5b10cc8519d4d342ca6ec4b46ef"
}

func pilotPage(config string) bool {
	// Retired pages used a different asset allowlist. Accept only the
	// exact generated configuration after normalizing the countdown.
	if strings.HasPrefix(config, "# Pilot maintenance v5\n") {
		_, tail, _ := strings.Cut(config, "data: on:")
		n, _, _ := strings.Cut(tail, `\n`)
		seconds, err := strconv.Atoi(n)
		if err != nil || seconds < 0 || seconds > 120 || strconv.Itoa(seconds) != n {
			return false
		}
		if config == maintenanceConfig(seconds) {
			return true
		}
		// Compare the retired popup with only its validated duration normalized.
		previous := strings.Replace(config, "data: on:"+n, "data: on:10", 1)
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte(previous)))
		return digest == "058a1e7ac59239481c1037e041e94dc425714bd6608b3b65eabacacdc97413fd" || digest == "cd44a4cef096593a5b2be8fc2e0cd18a1f49e2c81c2b270c4494800aacfdef63" || digest == "a477141aa18cc83985005c8ca3ac0591cdc8903d8007ba672b14d8862fca98a8"
	}
	// Only remove byte-identical retired pages, never an edited proxy block.
	switch fmt.Sprintf("%x", sha256.Sum256([]byte(config))) {
	case "0d5c6276d0029f70bd7e0cd1071ad9c0aed84abc58ef3f3c6c1d33f61ecf7795", // v1
		"ca4a0b4ca4ccb263c4e5187da64d7ffde2d65edac89fb5141514baf004a1dab5", // v4
		"1ee7410e894f538f1fec58661fee04da0c8542cee54dd8b89c545c09f9b24959", // v2
		"3fd9256ee55b721976f577c18a62ed4e665c5beb5e3e84c2317b7d7cd0d7e937": // v3
		return true
	}
	return false
}

func MaintenanceHTML() string { return maintenanceHTML }

// SetMaintenance changes only the advanced_config of one exclusive service
// route. A different administrator's configuration must never be replaced.
func (a Adapter) SetMaintenance(ctx context.Context, key, domain string, on bool, seconds int, paths ...ServicePath) error {
	locations, e := (Publication{Domain: domain, Paths: paths}).locations()
	if e != nil {
		return e
	}
	id, name, _ := strings.Cut(key, "/")
	if seconds < 0 || seconds > 120 || !PublicationEnabled(a.Endpoint) || !proxyID.MatchString(id) || domain == "" || name != domain {
		return ErrUnsupported
	}
	path := "/api/nginx/proxy-hosts/" + id
	read := func() (string, bool, error) {
		var h struct {
			ID        int
			Domains   []string `json:"domain_names"`
			Config    *string  `json:"advanced_config"`
			Locations []npmLocation
			Enabled   bool
			Meta      struct {
				Online bool `json:"nginx_online"`
			}
		}
		if err := a.get(ctx, path, &h); err != nil {
			return "", false, err
		}
		if strconv.Itoa(h.ID) != id || len(h.Domains) != 1 || h.Domains[0] != domain || h.Config == nil || !h.Enabled || !slices.Equal(h.Locations, locations) {
			return "", false, ErrUnsupported
		}
		return *h.Config, h.Meta.Online, nil
	}
	current, online, err := read()
	if err != nil {
		return err
	}
	desired := onlineConfig
	if on {
		desired = maintenanceConfig(seconds)
	}
	if current == desired && online {
		return nil
	}
	if !on && current != "" && !pilotOnline(current) && !pilotPage(current) && !strings.Contains(current, "@pilot_maintenance") {
		// The proxy has no Pilot page. Preserve any unrelated configuration.
		return nil
	}
	if current != "" && !pilotOnline(current) && !pilotPage(current) || !online {
		return ErrUnsupported
	}
	var out any
	write := func(config string) error {
		return a.request(ctx, "PUT", path, map[string]string{"advanced_config": config}, &out)
	}
	err = write(desired)
	after, healthy, checkErr := read()
	if checkErr == nil && after == desired && healthy {
		return nil
	}
	if checkErr == nil && after == desired && !healthy {
		_ = write("")
	}
	if err != nil {
		return err
	}
	return ErrProvider
}
