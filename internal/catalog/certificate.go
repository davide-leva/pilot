package catalog

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"mime/multipart"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const certPath = "/api/nginx/certificates"

var ErrCertificateMissing = errors.New("Nessun certificato valido per il dominio")
var errInstall = errors.New("Certificato DNS-01 emesso, installazione non confermata da NPM. Controlla i permessi di gestione certificati e il pannello.")

func (a Adapter) MatchesLeaf(ctx context.Context, id int, domain, fingerprint string) bool {
	var doc struct {
		ID       int
		Provider string
		Domains  []string `json:"domain_names"`
		Meta     struct{ Certificate string }
	}
	if id < 1 || a.get(ctx, certPath+"/"+strconv.Itoa(id), &doc) != nil || doc.ID != id || doc.Provider != "other" || len(doc.Domains) != 1 || doc.Domains[0] != domain {
		return false
	}
	block, _ := pem.Decode([]byte(doc.Meta.Certificate))
	if block == nil {
		return false
	}
	cert, e := x509.ParseCertificate(block.Bytes)
	return e == nil && (Bundle{Leaf: cert}).Fingerprint() == fingerprint
}

// The upload response can echo the private key. Never decode or log its body.
func (a Adapter) uploadBundle(ctx context.Context, id int, b Bundle) error {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for name, value := range map[string][]byte{"certificate": pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: b.Leaf.Raw}), "certificate_key": b.Key, "intermediate_certificate": b.Chain} {
		part, e := writer.CreateFormFile(name, name+".pem")
		if e != nil {
			return errInstall
		}
		if _, e = part.Write(value); e != nil {
			return errInstall
		}
	}
	if writer.Close() != nil {
		return errInstall
	}
	defer clear(body.Bytes())
	req, e := http.NewRequestWithContext(ctx, "POST", a.Endpoint+certPath+"/"+strconv.Itoa(id)+"/upload", &body)
	if e != nil {
		return errInstall
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	client := http.Client{Timeout: 20 * time.Second}
	if a.Client != nil {
		client = *a.Client
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, e := client.Do(req)
	if e != nil {
		return errInstall
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return errInstall
	}
	return nil
}

func (a Adapter) InstallDNS01(ctx context.Context, domain string, b Bundle, id int, previous string) (int, error) {
	if Lab || a.Endpoint == Cloudflare || (!PublicationEnabled(a.Endpoint) && !StaticWritable(a.Endpoint)) || a.Token == "" || b.Leaf == nil || len(b.Leaf.DNSNames) != 1 || b.Leaf.DNSNames[0] != domain || !b.Leaf.NotAfter.After(time.Now()) {
		return 0, ErrUnsupported
	}
	creating := id == 0
	if creating {
		var row struct{ ID int }
		if a.request(ctx, "POST", certPath, map[string]string{"provider": "other", "nice_name": "Pilot DNS-01 · " + domain}, &row) != nil || row.ID < 1 {
			return 0, errInstall
		}
		id = row.ID
	} else if !a.MatchesLeaf(ctx, id, domain, previous) {
		return 0, ErrUnsupported
	}
	err := a.uploadBundle(ctx, id, b)
	if !a.MatchesLeaf(ctx, id, domain, b.Fingerprint()) {
		// Only discard an empty placeholder created by this request.
		if creating {
			var doc struct {
				ID       int
				Provider string
				Name     string   `json:"nice_name"`
				Domains  []string `json:"domain_names"`
				Meta     struct{ Certificate string }
			}
			path := certPath + "/" + strconv.Itoa(id)
			if a.get(ctx, path, &doc) == nil && doc.ID == id && doc.Provider == "other" && doc.Name == "Pilot DNS-01 · "+domain && len(doc.Domains) == 0 && doc.Meta.Certificate == "" {
				var out any
				_ = a.request(ctx, "DELETE", path, nil, &out)
			}
		}
		return 0, errInstall
	}
	if err != nil {
		return 0, err
	}
	return id, nil
}

// Reapplying one managed host reloads nginx after replacing a custom PEM.
func (a Adapter) ReloadCertificate(ctx context.Context, key string, cert int) error {
	return a.setRouteCertificate(ctx, key, cert, cert)
}

func (a Adapter) setRouteCertificate(ctx context.Context, key string, old, cert int) error {
	id, domain, _ := strings.Cut(key, "/")
	if !proxyID.MatchString(id) || cert < 1 || old < 1 || (!PublicationEnabled(a.Endpoint) && !StaticWritable(a.Endpoint)) {
		return ErrUnsupported
	}
	path := "/api/nginx/proxy-hosts/" + id
	var h struct {
		ID       int
		Domains  []string `json:"domain_names"`
		Cert     int      `json:"certificate_id"`
		Advanced string   `json:"advanced_config"`
		Enabled  bool
		Meta     struct {
			Online bool `json:"nginx_online"`
		}
	}
	if a.get(ctx, path, &h) != nil || strconv.Itoa(h.ID) != id || len(h.Domains) != 1 || h.Domains[0] != domain || h.Cert != old || !h.Enabled || old != cert && h.Advanced != "" && h.Advanced != onlineConfig {
		return ErrUnsupported
	}
	var result struct{}
	if a.request(ctx, "PUT", path, map[string]int{"certificate_id": cert}, &result) != nil {
		return ErrProvider
	}
	h.Meta.Online = false
	h.ID = 0
	h.Domains = nil
	h.Cert = 0
	h.Enabled = false
	if a.get(ctx, path, &h) != nil || strconv.Itoa(h.ID) != id || len(h.Domains) != 1 || h.Domains[0] != domain || !h.Enabled || !h.Meta.Online || h.Cert != cert {
		return ErrProvider
	}
	return nil
}

// AssignedCertificate follows a managed route without claiming ownership of a
// shared certificate. Both the saved route and the live panel must agree.
func (a Adapter) AssignedCertificate(ctx context.Context, route Resource) (Resource, error) {
	state, err := a.NPM(ctx)
	if err != nil {
		return Resource{}, err
	}
	for _, r := range state["routes"] {
		if r.Key == route.Key && r.Domain == route.Domain && r.CertificateID == route.CertificateID {
			if cert, ok := assignedLeaf(state, r.Domain, r.CertificateID); ok {
				return cert, nil
			}
		}
	}
	return Resource{}, ErrUnsupported
}

// A migration changes the TLS reference only. Other hosts, including aliases
// on a shared NPM object, must keep their original certificate.
type CertificateMigration struct {
	Routes  []string `json:"routes"`
	Skipped []string `json:"skipped"`
}

func planCertificateMigration(s Snapshot, source Resource) *CertificateMigration {
	m := &CertificateMigration{Routes: []string{}, Skipped: []string{}}
	counts := map[string]int{}
	for _, r := range s["routes"] {
		id, _, _ := strings.Cut(r.Key, "/")
		counts[id]++
	}
	for _, r := range s["routes"] {
		if strconv.Itoa(r.CertificateID)+"/"+source.Domain != source.Key {
			continue
		}
		id, _, _ := strings.Cut(r.Key, "/")
		if counts[id] != 1 || !coversDomain(source.Domain, r.Domain) || r.Enabled == nil || !*r.Enabled || r.Custom {
			m.Skipped = append(m.Skipped, r.Key)
		} else {
			m.Routes = append(m.Routes, r.Key)
		}
	}
	return m
}

func (a Adapter) MigrateCertificate(ctx context.Context, p Prepared, state Snapshot, replacement int) error {
	if Lab || p.Kind != "certs" || p.Action != "migrate" || p.Migration == nil || replacement <= 0 {
		return ErrUnsupported
	}
	id, _, _ := strings.Cut(p.Item.Key, "/")
	old, err := strconv.Atoi(id)
	if err != nil || old <= 0 || old == replacement {
		return ErrUnsupported
	}
	live := planCertificateMigration(state, p.Item)
	if !slices.Equal(live.Routes, p.Migration.Routes) || !slices.Equal(live.Skipped, p.Migration.Skipped) {
		return ErrUnsupported
	}
	for _, key := range live.Routes {
		_, domain, _ := strings.Cut(key, "/")
		if !validAssignment(state, domain, replacement) {
			return ErrUnsupported
		}
	}
	for _, key := range live.Routes {
		if err := a.setRouteCertificate(ctx, key, old, replacement); err != nil {
			return errors.New("Migrazione interrotta sul proxy " + key + ". Verifica NPM e riprendi dal certificato originale. I proxy già aggiornati mantengono il nuovo certificato.")
		}
	}
	return nil
}

type Replacement struct {
	Domain      string
	ID          int
	Fingerprint string
}

func (a Adapter) markReplacements(ctx context.Context, s Snapshot) {
	for i, cert := range s["certs"] {
		dst, ok := a.Replacements[cert.Key]
		if ok && dst.Domain == cert.Domain && validAssignment(s, dst.Domain, dst.ID) && a.MatchesLeaf(ctx, dst.ID, dst.Domain, dst.Fingerprint) {
			s["certs"][i].superseded = true
		}
	}
}
