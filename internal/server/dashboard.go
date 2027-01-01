package server

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// An empty list follows the application's default dashboard.
func (a api) dashboardCards(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := ctx.Value(userKey{}).(int64)
	var raw []byte
	var err error
	if r.Method == http.MethodPut {
		var cards []string
		if !bodyJSON(w, r, &cards) || cards == nil {
			fail(w, 400, "Elenco delle card non valido")
			return
		}
		if !validCards(w, cards) {
			return
		}
		value, _ := json.Marshal(cards)
		err = a.db.QueryRowContext(ctx, "UPDATE users SET dashboard_cards=$1 WHERE id=$2 RETURNING dashboard_cards", value, user).Scan(&raw)
	} else {
		err = a.db.QueryRowContext(ctx, "SELECT dashboard_cards FROM users WHERE id=$1", user).Scan(&raw)
	}
	if err != nil {
		unavailable(w)
		return
	}
	w.Write(raw)
}

// Dragging a panel also pins its neighbors. Use the same panel list for
// card selection, resizing and column assignments.
func isColumnPanel(id string) bool {
	switch id {
	case "pveNodes", "pveGuests", "pveStorage", "providers", "activity", "catalog", "agents", "resources", "issues", "maintenanceList", "router",
		"cpuHistory", "ramHistory", "diskHistory", "downHistory", "healthSummary", "latency", "https", "expiry", "hostReachability", "distribution", "freeDisk", "inventory":
		return true
	}
	return false
}

func cardMinWidth(id string) int {
	if isColumnPanel(id) {
		return 1
	}
	switch id {
	case "services", "hosts", "dns", "certs", "containers", "proxy", "cpu", "memory", "disk", "offline", "maintenance":
		return 1
	case "hostStatus", "uptime":
		return 2
	default:
		return 0
	}
}

var dashboardSeparator = regexp.MustCompile(`^separator-(metrics|panels)-[1-9][0-9]*$`)

func validCards(w http.ResponseWriter, cards []string) bool {
	seen := map[string]bool{}
	for _, id := range cards {
		if cardMinWidth(id) == 0 && !dashboardSeparator.MatchString(id) {
			fail(w, 400, "Card non riconosciuta")
			return false
		}
		if seen[id] {
			fail(w, 400, "Card duplicata")
			return false
		}
		seen[id] = true
	}
	return true
}

type dashboardLayout struct {
	Columns  map[string]int               `json:"columns"`
	Widths   map[string]int               `json:"widths"`
	Cards    []string                     `json:"cards"`
	Settings map[string][]json.RawMessage `json:"settings"`
}

// Services, Docker environments and history nodes have numeric IDs.
// Other cards use opaque keys from their own inventory, never display labels.
func validSettings(settings map[string][]json.RawMessage) bool {
	for card, ids := range settings {
		if cardMinWidth(card) == 0 || ids == nil {
			return false
		}
		seen := make(map[string]bool, len(ids))
		for _, raw := range ids {
			var key string
			switch card {
			case "pveNodes", "pveGuests", "pveStorage", "agents", "providers", "activity", "inventory", "router", "dns", "proxy", "certs", "expiry":
				if json.Unmarshal(raw, &key) != nil || strings.TrimSpace(key) == "" || len(key) > 1024 || strings.ContainsRune(key, 0) {
					return false
				}
				switch card {
				case "providers":
					if key != "npm" && key != "cloudflare" && key != "technitium" {
						return false
					}
				case "activity":
					if key != "catalog" && key != "operation" && key != "secret" {
						return false
					}
				case "inventory":
					switch key {
					case "records", "routes", "redirects", "streams", "locations", "certs":
					default:
						return false
					}
				}
			default:
				var id int64
				if json.Unmarshal(raw, &id) != nil || id <= 0 {
					return false
				}
				key = string(raw)
			}
			if seen[key] {
				return false
			}
			seen[key] = true
		}
	}
	return true
}

// Older clients omit widths, so preserve their existing preferences.
func (a api) dashboardLayout(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := ctx.Value(userKey{}).(int64)
	var raw []byte
	var err error
	const layout = "json_build_object('cards', dashboard_cards, 'settings', dashboard_settings, 'widths', dashboard_widths, 'columns', dashboard_columns)"
	if r.Method == http.MethodPut {
		var in dashboardLayout
		// A filtered DNS or certificate inventory can exceed the usual 8 KiB form limit.
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF || in.Cards == nil || in.Settings == nil || !validSettings(in.Settings) {
			fail(w, 400, "Impostazioni delle card non valide")
			return
		}
		if !validCards(w, in.Cards) {
			return
		}
		for id, width := range in.Widths {
			if minWidth := cardMinWidth(id); minWidth == 0 || width < minWidth || width > 4 {
				fail(w, 400, "Larghezza della card non valida")
				return
			}
		}
		for id, column := range in.Columns {
			if !isColumnPanel(id) || column < 1 || column > 4 {
				fail(w, 400, "Colonna non valida")
				return
			}
		}
		var columns, widths []byte
		if in.Columns != nil {
			columns, _ = json.Marshal(in.Columns)
		}
		if in.Widths != nil {
			widths, _ = json.Marshal(in.Widths)
		}
		cards, _ := json.Marshal(in.Cards)
		settings, _ := json.Marshal(in.Settings)
		err = a.db.QueryRowContext(ctx, "UPDATE users SET dashboard_cards=$1, dashboard_settings=$2, dashboard_widths=COALESCE($3::jsonb, dashboard_widths), dashboard_columns=COALESCE($4::jsonb, dashboard_columns) WHERE id=$5 RETURNING "+layout, cards, settings, widths, columns, user).Scan(&raw)
	} else {
		err = a.db.QueryRowContext(ctx, "SELECT "+layout+" FROM users WHERE id=$1", user).Scan(&raw)
	}
	if err != nil {
		unavailable(w)
		return
	}
	w.Write(raw)
}
