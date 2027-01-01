package catalog

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"pilot/internal/settings"
)

func TechnitiumURL() string { return settings.Get("PILOT_TECHNITIUM_URL") }

func isTechnitium(endpoint string) bool {
	return endpoint != "" && endpoint != Cloudflare && endpoint == TechnitiumURL() && ValidEndpoint(endpoint)
}

func ValidDNSZone(endpoint, zone string) bool {
	return endpoint == Cloudflare && ZoneID.MatchString(zone) || isTechnitium(endpoint) && hostname.MatchString(zone) && strings.Contains(zone, ".")
}

type technitiumRecord struct {
	Name, Type, Comments string
	Disabled             bool
	TTL                  *int
	ExpiryTTL            int
	RData                json.RawMessage
}

type technitiumResponse struct {
	Status, ErrorMessage string
	Response             struct {
		Zone struct {
			Name, Type         string
			Disabled, Internal bool
		}
		Records []technitiumRecord
	}
}

func (a Adapter) technitiumRequest(ctx context.Context, action string, params url.Values) (technitiumResponse, error) {
	// Technitium 14 requires the token in the POST form. Version 15 also
	// accepts it there when a reverse proxy strips the Authorization header.
	params.Set("token", a.Token)
	var reply technitiumResponse
	err := a.request(ctx, "POST", "/api/zones/records/"+action, params, &reply)
	if err != nil {
		return reply, err
	}
	switch reply.Status {
	case "ok":
		return reply, nil
	case "invalid-token":
		return reply, ErrProviderDenied
	case "error":
		// Never relay the raw server error. It may echo request parameters.
		msg := strings.ToLower(reply.ErrorMessage)
		switch {
		case strings.HasPrefix(msg, "no such zone"):
			return reply, errors.New("Technitium non ha trovato la zona indicata.")
		case strings.HasPrefix(msg, "access was denied") || strings.Contains(msg, "access denied") || strings.Contains(msg, "permission") || strings.Contains(msg, "not authorized"):
			if action == "get" {
				return reply, errors.New("Technitium ha negato la lettura della zona. Verifica il permesso View.")
			}
			return reply, ErrProviderDenied
		case strings.Contains(msg, "'token' missing"):
			return reply, errors.New("Technitium non ha ricevuto il token. Verifica il reverse proxy.")
		default:
			return reply, errors.New("Technitium ha rifiutato la richiesta API. Controlla i log del server DNS.")
		}
	default:
		return reply, ErrProvider
	}
}

// Technitium addresses records by name, type and data. A random comment
// identifies Pilot creations even after edits or a delete/recreate cycle.
var pilotMarker = regexp.MustCompile("^pilot-[A-Z2-7]{26,}$")

func dnsName(s string) string { return strings.ToLower(strings.TrimSuffix(s, ".")) }

func (a Adapter) Technitium(ctx context.Context, zone string) (Snapshot, error) {
	if zone == "" || !hostname.MatchString(zone) {
		return nil, ErrUnsupported
	}
	reply, err := a.technitiumRequest(ctx, "get", url.Values{"domain": {zone}, "zone": {zone}, "listZone": {"true"}})
	if err != nil {
		return nil, err
	}
	z := reply.Response.Zone
	records := reply.Response.Records
	switch {
	case z.Name == "" || z.Type == "" || records == nil:
		return nil, errors.New("Technitium ha restituito un inventario incompleto.")
	case dnsName(z.Name) != zone:
		return nil, errors.New("Technitium ha restituito una zona diversa da quella richiesta.")
	case z.Disabled:
		return nil, errors.New("La zona Technitium è disabilitata.")
	case z.Internal || (z.Type != "Primary" && z.Type != "Forwarder"):
		return nil, errors.New("Pilot supporta le zone Technitium Primary e Forwarder non interne.")
	}
	counts := map[string]int{}
	for _, d := range records {
		counts[dnsName(d.Name)+"/"+d.Type]++
	}
	invalidRecord := errors.New("La zona Technitium è leggibile ma contiene un record incompleto o non valido.")
	rows := make([]Resource, 0, len(records))
	seen := map[string]bool{}
	for _, d := range records {
		name := dnsName(d.Name)
		if name != zone && !strings.HasSuffix(name, "."+zone) || d.Type == "" || d.TTL == nil || *d.TTL < 0 || len(d.RData) == 0 || d.RData[0] != '{' {
			return nil, invalidRecord
		}
		r := Resource{Name: name, RecordType: d.Type, TTL: *d.TTL, Custom: d.Disabled || d.ExpiryTTL != 0 || d.Comments != "" && !pilotMarker.MatchString(d.Comments)}
		if d.Disabled {
			disabled := false
			r.Enabled = &disabled
		}
		var data struct{ IPAddress, CName, Text, NameServer, Exchange, PtrName string }
		if json.Unmarshal(d.RData, &data) != nil {
			return nil, invalidRecord
		}
		group := name + "/" + d.Type
		identity := group
		switch d.Type {
		case "A", "AAAA":
			ip, e := netip.ParseAddr(data.IPAddress)
			if e != nil || ip.Zone() != "" || ip.Is4() != (d.Type == "A") {
				return nil, invalidRecord
			}
			r.Value = ip.String()
		case "CNAME":
			r.Value = dnsName(data.CName)
			if r.Value == "" {
				return nil, invalidRecord
			}
		default:
			// Never copy opaque records (e.g. forwarder credentials) into the catalog.
			r.Custom = true
			switch d.Type {
			case "TXT":
				r.Value = data.Text
			case "NS":
				r.Value = data.NameServer
			case "MX":
				r.Value = data.Exchange
			case "PTR":
				r.Value = data.PtrName
			}
			identity += string(d.RData)
		}
		if pilotMarker.MatchString(d.Comments) {
			r.Key = d.Comments
		} else if counts[group] > 1 {
			identity += "/" + r.Value
			r.Custom = true
		}
		if r.Key == "" {
			r.Key = fmt.Sprintf("tdns-%x", sha256.Sum256([]byte(identity)))
		}
		if seen[r.Key] {
			return nil, errors.New("Inventario Technitium ambiguo. Controlla i record duplicati e gli identificatori di Pilot nei commenti.")
		}
		seen[r.Key] = true
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Key < rows[j].Key })
	return Snapshot{"records": rows}, nil
}

func (a Adapter) writeTechnitium(ctx context.Context, zone, action string, r Resource, previous string) error {
	if !isTechnitium(a.Endpoint) || r.Proxied || (r.Name != zone && !strings.HasSuffix(r.Name, "."+zone)) {
		return ErrUnsupported
	}
	form := url.Values{"zone": {zone}, "domain": {r.Name}, "type": {r.RecordType}}
	if action != "delete" {
		form.Set("ttl", strconv.Itoa(r.TTL))
		if pilotMarker.MatchString(r.Key) {
			form.Set("comments", r.Key)
		}
	}
	if action == "add" {
		form.Set("overwrite", "false")
	}
	switch r.RecordType {
	case "A", "AAAA":
		form.Set("ipAddress", r.Value)
		if action == "update" {
			form.Set("ipAddress", previous)
			form.Set("newIpAddress", r.Value)
		}
	case "CNAME":
		form.Set("cname", r.Value)
	case "TXT":
		form.Set("text", r.Value)
	default:
		return ErrUnsupported
	}
	_, err := a.technitiumRequest(ctx, action, form)
	return err
}

func (a Adapter) createTechnitium(ctx context.Context, zone string, r Resource) (Snapshot, Resource, error) {
	r.Key = "pilot-" + rand.Text()
	if err := a.writeTechnitium(ctx, zone, "add", r, ""); err != nil {
		return nil, Resource{}, err
	}
	s, err := a.Technitium(ctx, zone)
	if err != nil {
		return nil, Resource{}, err
	}
	for _, live := range s["records"] {
		if live.Key == r.Key && live.Name == r.Name && live.RecordType == r.RecordType && live.Value == r.Value && live.TTL == r.TTL && !live.Custom {
			return s, live, nil
		}
	}
	return nil, Resource{}, ErrProvider
}

func (a Adapter) updateTechnitium(ctx context.Context, c Change, restore bool) error {
	r := c.Comparison.Desired
	previous := c.previous["content"].(string)
	if restore {
		r.Value, previous = previous, r.Value
	}
	matches := func(value string) bool {
		s, err := a.Technitium(ctx, c.technitiumZone)
		if err != nil {
			return false
		}
		found := false
		for _, live := range s["records"] {
			if live.Key == r.Key {
				found = !live.Custom && live.Name == r.Name && live.RecordType == r.RecordType && live.Value == value && live.TTL == r.TTL
			} else if live.Name == r.Name && live.RecordType == r.RecordType && live.Value == r.Value {
				return false
			}
		}
		return found
	}
	if !matches(previous) {
		return ErrUnsupported
	}
	if err := a.writeTechnitium(ctx, c.technitiumZone, "update", r, previous); err != nil {
		return err
	}
	if !matches(r.Value) {
		return ErrProvider
	}
	return nil
}
