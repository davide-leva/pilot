package monitor

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"pilot/internal/catalog"
)

type HealthConfig struct {
	SkipOriginTLSVerify bool   `json:"skip_origin_tls_verify,omitempty"`
	Path                string `json:"path"`
	Codes               string `json:"codes"`
	Interval            int    `json:"interval"`
	PublicInterval      int    `json:"public_interval"`
	Timeout             int    `json:"timeout"`
	Failures            int    `json:"failures"`
}

var healthPath = regexp.MustCompile(`^/[a-zA-Z0-9._~/-]*$`)
var codeRange = regexp.MustCompile(`^[2-5][0-9]{2}(-[2-5][0-9]{2})?$`)

func (c HealthConfig) Valid() bool {
	if len(c.Path) > 256 || !healthPath.MatchString(c.Path) || strings.Contains(c.Path, "//") || strings.Contains(c.Path, "..") || len(c.Codes) > 100 || c.Interval%5 != 0 || c.PublicInterval%5 != 0 || c.Interval < 5 || c.Interval > 300 || c.PublicInterval < 5 || c.PublicInterval > 300 || c.Timeout < 1 || c.Timeout > 10 || c.Failures < 1 || c.Failures > 10 {
		return false
	}
	for _, part := range strings.Split(c.Codes, ",") {
		low, high, span := strings.Cut(strings.TrimSpace(part), "-")
		if !codeRange.MatchString(strings.TrimSpace(part)) || span && low > high {
			return false
		}
	}
	return true
}
func (c HealthConfig) accepts(status int) bool {
	code := strconv.Itoa(status)
	for _, part := range strings.Split(c.Codes, ",") {
		low, high, span := strings.Cut(strings.TrimSpace(part), "-")
		if code == low || span && code >= low && code <= high {
			return true
		}
	}
	return false
}

type Check struct {
	Code     string    `json:"code"`
	Detail   string    `json:"detail"`
	At       time.Time `json:"at"`
	MS       *int64    `json:"ms,omitempty"`
	HTTP     int       `json:"http,omitempty"`
	Failures int       `json:"failures,omitempty"`
}
type Health struct {
	Code    string           `json:"code"`
	Message string           `json:"message,omitempty"`
	MS      *int64           `json:"response_ms,omitempty"`
	Checks  map[string]Check `json:"checks,omitempty"`
}

type target struct {
	dns                            probeDNS
	Domain, Upstream, IP, Revision string
	TLS, Websocket, Published      bool
	Config                         HealthConfig
}

func allowedAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.Zone() == "" && ip.IsGlobalUnicast() && !ip.IsLoopback() && ip.String() != "fd00:ec2::254" && ip.String() != "168.63.129.16"
}

// Resolve once, reject mixed answers and pin the socket to the checked IP.
// Never follow a redirect or forward any Pilot cookies or credentials.
func (d probeDNS) resolve(ctx context.Context, host, expected string) (string, Check) {
	ips, err := d.lookup(ctx, host)
	if err != nil || len(ips) == 0 {
		return "", Check{Code: "down", Detail: "Nome non risolto"}
	}
	for _, ip := range ips {
		if !allowedAddress(ip) {
			return "", Check{Code: "unknown", Detail: "Indirizzo non consentito"}
		}
		if expected != "" && ip.Unmap().String() != expected {
			return "", Check{Code: "down", Detail: "DNS diverso dall’IP del proxy atteso (" + expected + ")"}
		}
	}
	return ips[0].Unmap().String(), Check{Code: "up", Detail: ips[0].Unmap().String()}
}
func failed(err error) Check {
	var cert *tls.CertificateVerificationError
	var timeout net.Error
	switch {
	case errors.As(err, &cert):
		var hostname x509.HostnameError
		var authority x509.UnknownAuthorityError
		var invalid x509.CertificateInvalidError
		detail := "Certificato TLS non valido o non attendibile"
		switch {
		case errors.As(cert.Err, &hostname):
			detail = "Certificato TLS non valido per il nome o IP della destinazione"
			// Verify trust independently. Never accept this connection or retry without TLS.
			if len(cert.UnverifiedCertificates) > 0 {
				chain := cert.UnverifiedCertificates
				pool := x509.NewCertPool()
				for _, intermediate := range chain[1:] {
					pool.AddCert(intermediate)
				}
				if _, err := chain[0].Verify(x509.VerifyOptions{Intermediates: pool}); errors.As(err, &authority) {
					detail += " · Autorità emittente non riconosciuta"
				}
			}
		case errors.As(cert.Err, &authority):
			detail = "Certificato TLS · Autorità emittente non riconosciuta"
		case errors.As(cert.Err, &invalid) && invalid.Reason == x509.Expired:
			detail = "Certificato TLS scaduto o non ancora valido"
		}
		return Check{Code: "error", Detail: detail}
	case errors.As(err, &timeout) && timeout.Timeout():
		return Check{Code: "down", Detail: "Tempo di risposta superato"}
	default:
		return Check{Code: "down", Detail: "Connessione non riuscita"}
	}
}
func (t target) httpCheck(ctx context.Context, kind, origin, expected string) Check {
	u, e := url.Parse(origin)
	if e != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" {
		return Check{Code: "unknown", Detail: "Origine non verificabile"}
	}
	ip, result := t.dns.resolve(ctx, u.Hostname(), expected)
	if ip == "" {
		return result
	}
	return t.get(ctx, kind, u, ip)
}
func (t target) get(ctx context.Context, kind string, u *url.URL, ip string) Check {
	u.Path = t.Config.Path
	transport := &http.Transport{DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 32768, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(ip, port))
	}}
	// This transport is private to one probe. Never relax the public or TLS checks.
	if kind == "origin" && u.Scheme == "https" && t.Config.SkipOriginTLSVerify {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return Check{Code: "unknown", Detail: "Percorso non valido"}
	}
	req.Header.Set("User-Agent", "Pilot-Health/1")
	res, err := client.Do(req)
	if err != nil {
		return failed(err)
	}
	res.Body.Close()
	code := "up"
	if !t.Config.accepts(res.StatusCode) {
		code = "error"
	}
	return Check{Code: code, HTTP: res.StatusCode, Detail: fmt.Sprintf("HTTP %d", res.StatusCode)}
}
func (t target) run(ctx context.Context, kind string) Check {
	switch kind {
	case "dns":
		_, result := t.dns.resolve(ctx, t.Domain, t.IP)
		return result
	case "origin":
		return t.httpCheck(ctx, kind, t.Upstream, "")
	case "public":
		scheme := "http"
		if t.TLS {
			scheme = "https"
		}
		return t.httpCheck(ctx, kind, scheme+"://"+t.Domain, t.IP)
	case "proxy", "tls":
		port := "80"
		if t.TLS {
			port = "443"
		}
		addr := net.JoinHostPort(t.IP, port)
		if kind == "proxy" {
			conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
			if err != nil {
				return failed(err)
			}
			conn.Close()
			return Check{Code: "up", Detail: "Porta " + port + " raggiungibile"}
		}
		d := tls.Dialer{Config: &tls.Config{ServerName: t.Domain, MinVersion: tls.VersionTLS12}}
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err != nil {
			return failed(err)
		}
		defer conn.Close()
		leaf := conn.(*tls.Conn).ConnectionState().PeerCertificates[0]
		return certificateCheck(leaf, time.Now())
	}
	return Check{Code: "unknown"}
}
func certificateCheck(leaf *x509.Certificate, now time.Time) Check {
	code := "up"
	if leaf.NotAfter.Sub(now) <= 30*24*time.Hour {
		code = "degraded"
	}
	return Check{Code: code, Detail: "Scadenza " + leaf.NotAfter.UTC().Format("02/01/2006")}
}

func (t Service) periods() map[string]int {
	periods := map[string]int{}
	if t.Published {
		periods["dns"] = 60
		periods["proxy"] = 30
		periods["public"] = t.Config.PublicInterval
		if t.TLS {
			periods["tls"] = 300
		}
	}
	if t.OriginAllowed {
		periods["origin"] = t.Config.Interval
	}
	return periods
}

// Only a published destination approved through a Pilot route binding may
// receive automatic upstream traffic. Inventory imported in isolation is inert.
func (s *Service) configure(proxyIP string, bound bool, current bool, route catalog.Resource) {
	s.IP = proxyIP
	ip, err := netip.ParseAddr(proxyIP)
	s.Published = bound && err == nil && allowedAddress(ip) && s.Config.Valid()
	if !s.Published {
		return
	}
	s.OriginAllowed = current && route.Enabled != nil && *route.Enabled && route.Domain == s.Domain && catalog.ProxyOrigin(route.Upstream) != "" && catalog.ProxyOrigin(route.Upstream) == catalog.ProxyOrigin(s.Upstream)
	s.Route = Check{Code: "unknown", Detail: "Inventario NPM non aggiornato"}
	if current {
		s.Route = Check{Code: "up", Detail: "Configurazione NPM coerente"}
		if !s.OriginAllowed || route.TLS != s.TLS || route.Websocket != s.Websocket {
			s.Route = Check{Code: "error", Detail: "Proxy assente, disabilitato o configurazione diversa"}
		}
	}
}

// CheckNow reuses only destinations already eligible for scheduled checks.
// It neither records a sample nor changes the consecutive failure counter.
func CheckNow(ctx context.Context, db *sql.DB, id int64, kind string) (Check, error) {
	_, services, err := collect(ctx, db, time.Now())
	if err != nil {
		return Check{}, err
	}
	for _, s := range services {
		if s.ID != id {
			continue
		}
		if s.Maintenance {
			return Check{Code: "maintenance", Detail: "Servizio in manutenzione"}, nil
		}
		if _, allowed := s.periods()[kind]; !allowed || !s.Published {
			return Check{Code: "unknown", Detail: "Verifica non abilitata per questa destinazione"}, nil
		}
		step, cancel := context.WithTimeout(ctx, time.Duration(s.Config.Timeout)*time.Second)
		defer cancel()
		start := time.Now()
		result := s.target.run(step, kind)
		ms := time.Since(start).Milliseconds()
		result.At = start
		result.MS = &ms
		return result, nil
	}
	return Check{}, sql.ErrNoRows
}
