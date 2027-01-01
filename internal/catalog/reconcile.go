package catalog

import (
	"net"
	"net/url"
	"strconv"
	"strings"
)

type Binding struct {
	ServiceID int64    `json:"service_id,omitempty"`
	Kind      string   `json:"kind"`
	Service   string   `json:"service"`
	Desired   Resource `json:"desired"`
	Upstream  string   `json:"upstream"`
	TLS       bool     `json:"tls"`
	Websocket bool     `json:"websocket"`
}

type Difference struct {
	Field    string `json:"field"`
	Actual   string `json:"actual"`
	Expected string `json:"expected"`
}

type Comparison struct {
	ServiceID int64        `json:"service_id,omitempty"`
	Kind      string       `json:"kind"`
	Service   string       `json:"service"`
	Desired   Resource     `json:"desired"`
	Status    string       `json:"status"`
	Reason    string       `json:"reason,omitempty"`
	Changes   []Difference `json:"changes"`
}

// NPM stores the scheme, host and port separately. A path needs a location.
func ProxyOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || !ValidEndpoint(raw) || (u.Path != "" && u.Path != "/") || u.ForceQuery || u.RawFragment != "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return ""
	}
	return u.Scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), strconv.Itoa(n))
}

func Compare(snapshot Snapshot, bindings []Binding, ready bool) []Comparison {
	observed := map[string]Resource{}
	domains := map[string]int{}
	shared := map[string]int{}
	for kind, items := range snapshot {
		for _, item := range items {
			observed[kind+"/"+item.Key] = item
			if kind == "routes" || kind == "redirects" {
				domains[item.Domain]++
				if kind == "routes" {
					id, _, _ := strings.Cut(item.Key, "/")
					shared[id]++
				}
			}
		}
	}
	rows := make([]Comparison, 0, len(bindings))
	for _, b := range bindings {
		want := b.Desired
		if b.Kind == "routes" && b.Service != "" {
			want.Upstream = b.Upstream
			want.TLS = b.TLS
			want.Websocket = b.Websocket
		}
		row := Comparison{ServiceID: b.ServiceID, Kind: b.Kind, Service: b.Service, Desired: want, Status: "aligned", Changes: []Difference{}}
		got, exists := observed[b.Kind+"/"+want.Key]
		diff := func(field, actual, expected string) {
			if actual != expected {
				row.Changes = append(row.Changes, Difference{field, actual, expected})
				row.Status = "changed"
			}
		}
		conflict := func(reason string) { row.Status = "conflict"; row.Reason = reason }
		switch {
		case !ready:
			row.Status = "unknown"
		case !exists:
			row.Status = "missing"
			if b.Kind == "routes" && domains[want.Domain] > 0 {
				conflict("Il dominio appartiene a un altro proxy.")
			}
		case b.Kind == "records":
			diff("Nome", got.Name, want.Name)
			diff("Tipo", got.RecordType, want.RecordType)
			diff("Valore", got.Value, want.Value)
			diff("TTL", strconv.Itoa(got.TTL), strconv.Itoa(want.TTL))
			diff("Proxy", yes(got.Proxied), yes(want.Proxied))
			if got.Enabled != nil && !*got.Enabled {
				conflict("Record DNS disabilitato.")
			} else if got.Name != want.Name || got.RecordType != want.RecordType {
				conflict("Il record ha cambiato nome o tipo.")
			}
		case b.Kind == "locations" || b.Kind == "streams" || b.Kind == "redirects":
			diff("Destinazione", got.Upstream, want.Upstream)
			if b.Kind == "redirects" {
				diff("Codice HTTP", strconv.Itoa(got.Code), strconv.Itoa(want.Code))
				diff("Percorso e query", yes(got.Preserve), yes(want.Preserve))
				if domains[want.Domain] > 1 || redirectCycle(snapshot, want) {
					conflict("Redirect ciclico o dominio sovrapposto.")
				}
			}
			if b.Kind == "locations" {
				if domains[want.Domain] != 1 || overlaps(snapshot, want) {
					conflict("Percorsi sovrapposti o precedenza non verificabile.")
				}
			}
			if b.Kind == "streams" {
				diff("Ascolto", got.Listen, want.Listen)
				if got.Protocol != want.Protocol || streamCollision(snapshot, want) {
					conflict("Protocollo cambiato o porta occupata da un altro stream.")
				}
			}
			if got.Enabled == nil || !*got.Enabled {
				conflict("Regola disattivata.")
			}
		case b.Kind == "routes":
			id, _, _ := strings.Cut(want.Key, "/")
			target := ProxyOrigin(want.Upstream)
			if target == "" {
				target = want.Upstream
			}
			diff("Destinazione", ProxyOrigin(got.Upstream), target)
			diff("TLS", yes(got.TLS), yes(want.TLS))
			diff("WebSocket", yes(got.Websocket), yes(want.Websocket))
			if got.Enabled != nil && want.Enabled != nil {
				diff("Attivo", yes(*got.Enabled), yes(*want.Enabled))
			}
			switch {
			case domains[want.Domain] > 1:
				conflict("Più proxy dichiarano lo stesso dominio.")
			case ProxyOrigin(want.Upstream) == "":
				conflict("La destinazione richiede una regola di percorso.")
			case shared[id] > 1 && len(row.Changes) > 0:
				conflict("La modifica coinvolgerebbe altri domini dello stesso proxy.")
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func yes(v bool) string {
	if v {
		return "Sì"
	}
	return "No"
}
