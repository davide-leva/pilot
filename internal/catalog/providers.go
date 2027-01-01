// Package catalog contains read-only provider adapters. Never retain raw responses:
// certificate metadata and advanced configurations can contain credentials.
package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var ZoneID = regexp.MustCompile("^[a-fA-F0-9]{32}$")
var ErrProvider = errors.New("inventario del provider non verificabile")
var errProviderNotFound = fmt.Errorf("%w: risorsa assente", ErrProvider)
var ErrProviderDenied = fmt.Errorf("%w: accesso negato", ErrProvider)

type Resource struct {
	superseded bool
	Path       string `json:"path,omitempty"`
	Custom     bool   `json:"custom,omitempty"`
	Code       int    `json:"code,omitempty"`
	Preserve   bool   `json:"preserve,omitempty"`
	Protocol   string `json:"protocol,omitempty"`
	Listen     string `json:"listen,omitempty"`

	Key           string `json:"key"`
	Name          string `json:"name,omitempty"`
	Domain        string `json:"domain,omitempty"`
	RecordType    string `json:"record_type,omitempty"`
	Value         string `json:"value,omitempty"`
	TTL           int    `json:"ttl,omitempty"`
	Proxied       bool   `json:"proxied,omitempty"`
	Upstream      string `json:"upstream,omitempty"`
	Enabled       *bool  `json:"enabled,omitempty"`
	TLS           bool   `json:"tls"`
	Websocket     bool   `json:"websocket"`
	Expires       string `json:"expires_at,omitempty"`
	CertificateID int    `json:"certificate_id,omitempty"`
	CreatedOn     string `json:"created_on,omitempty"`
}
type Snapshot map[string][]Resource

type Adapter struct {
	Replacements map[string]Replacement
	Endpoint     string
	Token        string
	Client       *http.Client
}

func (a Adapter) get(ctx context.Context, path string, out any) error {
	return a.request(ctx, "GET", path, nil, out)
}
func (a Adapter) request(ctx context.Context, method, path string, payload any, out any) error {
	var body io.Reader
	if form, ok := payload.(url.Values); ok {
		body = strings.NewReader(form.Encode())
	} else if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return ErrProvider
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.Endpoint+path, body)
	if err != nil || a.Token == "" {
		return ErrProvider
	}
	if _, ok := payload.(url.Values); ok {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	} else if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	client := http.Client{Timeout: 10 * time.Second}
	if a.Client != nil {
		client = *a.Client
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return ErrProvider
	}
	defer res.Body.Close()
	if method == "DELETE" && res.StatusCode == 204 {
		return nil
	}
	if res.StatusCode == http.StatusNotFound {
		return errProviderNotFound
	}
	if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusUnauthorized {
		return ErrProviderDenied
	}
	if res.StatusCode != 200 && !(method == "POST" && res.StatusCode == 201) {
		return ErrProvider
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil || len(data) >= 8<<20 || json.Unmarshal(data, out) != nil {
		return ErrProvider
	}
	return nil
}

type dnsRecord struct {
	ID, Type, Name, Content string
	TTL                     int
	Proxied                 *bool
	CreatedOn               string `json:"created_on"`
}

func (d dnsRecord) resource() Resource {
	return Resource{Key: d.ID, Name: strings.ToLower(d.Name), RecordType: d.Type, Value: d.Content, TTL: d.TTL, Proxied: d.Proxied != nil && *d.Proxied, CreatedOn: d.CreatedOn}
}

func (a Adapter) Cloudflare(ctx context.Context, zone string) (Snapshot, error) {
	if !ZoneID.MatchString(zone) {
		return nil, ErrProvider
	}
	rows := []Resource{}
	seen := map[string]bool{}
	for page := 1; page <= 100; page++ {
		var response struct {
			Success bool
			Result  []dnsRecord
			Info    struct {
				Page       int
				TotalPages int `json:"total_pages"`
				Total      int `json:"total_count"`
			} `json:"result_info"`
		}
		path := fmt.Sprintf("/zones/%s/dns_records?page=%d&per_page=100", zone, page)
		if a.get(ctx, path, &response) != nil || !response.Success || response.Result == nil || response.Info.Page != page {
			return nil, ErrProvider
		}
		for _, item := range response.Result {
			if item.ID == "" || seen[item.ID] || item.Type == "" || item.Name == "" {
				return nil, ErrProvider
			}
			seen[item.ID] = true
			rows = append(rows, item.resource())
		}
		if page >= response.Info.TotalPages {
			if len(rows) != response.Info.Total {
				return nil, ErrProvider
			}
			return Snapshot{"records": rows}, nil
		}
	}
	return nil, ErrProvider
}
func (a Adapter) NPM(ctx context.Context) (Snapshot, error) {
	var hosts []struct {
		Locations   []npmLocation
		Advanced    string `json:"advanced_config"`
		ID          int
		Domains     []string `json:"domain_names"`
		Scheme      string   `json:"forward_scheme"`
		Host        string   `json:"forward_host"`
		Port        int      `json:"forward_port"`
		Enabled     *bool
		Certificate int  `json:"certificate_id"`
		Websocket   bool `json:"allow_websocket_upgrade"`
	}
	var certs []struct {
		ID      int
		Domains []string `json:"domain_names"`
		Expires string   `json:"expires_on"`
	}
	if a.get(ctx, "/api/nginx/proxy-hosts", &hosts) != nil || hosts == nil || a.get(ctx, "/api/nginx/certificates", &certs) != nil || certs == nil {
		return nil, ErrProvider
	}
	s := Snapshot{"routes": {}, "certs": {}, "locations": {}, "redirects": {}, "streams": {}}
	for _, h := range hosts {
		if h.ID <= 0 || len(h.Domains) == 0 || h.Host == "" || h.Port < 1 || h.Port > 65535 || h.Enabled == nil || h.Scheme != "http" && h.Scheme != "https" {
			return nil, ErrProvider
		}
		for _, domain := range h.Domains {
			domain = strings.ToLower(domain)
			if domain == "" {
				return nil, ErrProvider
			}
			for _, l := range h.Locations {
				if l.Path == "" || l.Port < 1 || l.Port > 65535 || l.Host == "" {
					return nil, ErrProvider
				}
				s["locations"] = append(s["locations"], Resource{Key: strconv.Itoa(h.ID) + "/" + domain + l.Path, Domain: domain, Path: l.Path, Upstream: fmt.Sprintf("%s://%s:%d", l.Scheme, l.Host, l.Port), TLS: h.Certificate > 0, Websocket: h.Websocket, Enabled: h.Enabled, Custom: l.Advanced != "" || (h.Advanced != "" && h.Advanced != onlineConfig) || l.ForwardPath != ""})
			}
			addr := net.JoinHostPort(strings.Trim(h.Host, "[]"), strconv.Itoa(h.Port))
			s["routes"] = append(s["routes"], Resource{CertificateID: h.Certificate, Custom: h.Advanced != "" && h.Advanced != onlineConfig, Key: strconv.Itoa(h.ID) + "/" + domain, Domain: domain, Upstream: h.Scheme + "://" + addr, TLS: h.Certificate > 0, Websocket: h.Websocket, Enabled: h.Enabled})
		}
	}
	for _, c := range certs {
		if c.ID <= 0 || len(c.Domains) == 0 {
			return nil, ErrProvider
		}
		for _, domain := range c.Domains {
			domain = strings.ToLower(domain)
			if domain == "" {
				return nil, ErrProvider
			}
			s["certs"] = append(s["certs"], certificateResource(c.ID, domain, c.Expires))
		}
	}
	a.markReplacements(ctx, s)
	return s, a.ingress(ctx, s)
}

func ValidEndpoint(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && (u.Scheme == "http" || u.Scheme == "https")
}

// ResolveZone accepts only a unique, exact match across all accessible accounts.
func (a Adapter) ResolveZone(ctx context.Context, name string) (string, error) {
	var response struct {
		Success bool
		Result  []struct{ ID, Name string }
		Info    struct {
			Pages int `json:"total_pages"`
			Total int `json:"total_count"`
		} `json:"result_info"`
	}
	if a.get(ctx, "/zones?name="+url.QueryEscape(name), &response) != nil || !response.Success {
		return "", errors.New("Impossibile leggere le zone Cloudflare. Verifica la connessione e il permesso Zone Read del token.")
	}
	if len(response.Result) == 0 {
		return "", errors.New("Zona Cloudflare non trovata. Verifica il nome e l’accesso del token alla zona.")
	}
	if len(response.Result) != 1 || response.Info.Pages > 1 || response.Info.Total > 1 {
		return "", errors.New("Più zone corrispondenti. Limita il token alla zona desiderata.")
	}
	zone := response.Result[0]
	if !strings.EqualFold(zone.Name, name) || !ZoneID.MatchString(zone.ID) {
		return "", ErrProvider
	}
	return zone.ID, nil
}

// ZoneName is only needed for connections created before name-based lookup.
func (a Adapter) ZoneName(ctx context.Context, id string) string {
	var response struct {
		Success bool
		Result  struct{ ID, Name string }
	}
	if !ZoneID.MatchString(id) || a.get(ctx, "/zones/"+id, &response) != nil || !response.Success || !strings.EqualFold(response.Result.ID, id) {
		return ""
	}
	return strings.ToLower(response.Result.Name)
}

// NPMLogin exchanges the password for a bearer token without forwarding
// credentials across redirects.
func NPMLogin(ctx context.Context, client *http.Client, endpoint, email, password string) (string, error) {
	body, _ := json.Marshal(map[string]string{"identity": email, "secret": password})
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint+"/api/tokens", bytes.NewReader(body))
	if err != nil {
		return "", ErrProvider
	}
	req.Header.Set("Content-Type", "application/json")
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := c.Do(req)
	if err != nil {
		return "", errors.New("Nginx Proxy Manager non raggiungibile")
	}
	defer res.Body.Close()
	var reply struct{ Token string }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&reply) != nil || reply.Token == "" {
		return "", errors.New("Accesso a Nginx Proxy Manager non riuscito. Controlla URL, email e password.")
	}
	return reply.Token, nil
}

func certificateResource(id int, name, expires string) Resource {
	domain := strings.ToLower(name)
	if ts, err := time.Parse("2006-01-02 15:04:05", expires); err == nil {
		expires = ts.Format(time.RFC3339)
	}
	return Resource{Key: strconv.Itoa(id) + "/" + domain, Domain: domain, Expires: expires}
}

func (a Adapter) RenewNPM(ctx context.Context) (string, time.Time, error) {
	var reply struct {
		Token   string
		Expires time.Time
	}
	if err := a.get(ctx, "/api/tokens", &reply); err != nil {
		return "", time.Time{}, err
	}
	if reply.Token == "" || !reply.Expires.After(time.Now()) {
		return "", time.Time{}, ErrProvider
	}
	return reply.Token, reply.Expires, nil
}
