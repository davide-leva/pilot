package catalog

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/acme"
)

var (
	errOrder   = errors.New("Let’s Encrypt non ha completato l’ordine DNS-01. Controlla il dominio, i record CAA e i limiti di emissione.")
	errTXT     = errors.New("Cloudflare non ha confermato il TXT DNS-01. Controlla la zona e il permesso DNS Edit.")
	errCleanup = errors.New("Pulizia TXT DNS-01 non confermata. Controlla _acme-challenge nella zona Cloudflare.")
)

type Bundle struct {
	Leaf       *x509.Certificate
	Chain, Key []byte
}

func (b Bundle) Fingerprint() string { return fmt.Sprintf("%x", sha256.Sum256(b.Leaf.Raw)) }

type dnsOrder struct {
	client *acme.Client
	dns    Adapter
	zone   string
	lookup func(context.Context, string) ([]string, error)
	roots  *x509.CertPool
}

func (a Adapter) IssueDNS01(ctx context.Context, account *ecdsa.PrivateKey, zone, domain string) (Bundle, error) {
	if Lab || a.Endpoint != Cloudflare || !ZoneID.MatchString(zone) || account == nil {
		return Bundle{}, ErrUnsupported
	}
	order := dnsOrder{client: &acme.Client{Key: account, DirectoryURL: acme.LetsEncryptURL}, dns: a, zone: zone, lookup: net.DefaultResolver.LookupTXT}
	return order.issue(ctx, domain)
}

func (o dnsOrder) issue(ctx context.Context, domain string) (Bundle, error) {
	var empty Bundle
	c := o.client
	if _, err := c.Register(ctx, &acme.Account{}, acme.AcceptTOS); err != nil && !errors.Is(err, acme.ErrAccountAlreadyExists) {
		return empty, errOrder
	}
	order, err := c.AuthorizeOrder(ctx, acme.DomainIDs(domain))
	if err != nil {
		return empty, errOrder
	}
	for _, u := range order.AuthzURLs {
		auth, e := c.GetAuthorization(ctx, u)
		if e != nil || auth.Identifier.Type != "dns" || auth.Identifier.Value != strings.TrimPrefix(domain, "*.") || auth.Wildcard != strings.HasPrefix(domain, "*.") {
			return empty, errOrder
		}
		if auth.Status == acme.StatusValid {
			continue
		}
		var challenge *acme.Challenge
		for _, ch := range auth.Challenges {
			if ch.Type == "dns-01" {
				challenge = ch
				break
			}
		}
		if challenge == nil {
			return empty, errOrder
		}
		if e = o.prove(ctx, auth.Identifier.Value, u, challenge); e != nil {
			return empty, e
		}
	}
	ready, err := c.WaitOrder(ctx, order.URI)
	if err != nil || ready.Status != acme.StatusReady {
		return empty, errOrder
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return empty, errOrder
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: domain}, DNSNames: []string{domain}}, key)
	if err != nil {
		return empty, errOrder
	}
	ders, _, err := c.CreateOrderCert(ctx, ready.FinalizeURL, csr, true)
	if err != nil || len(ders) < 2 {
		return empty, errOrder
	}
	leaf, err := x509.ParseCertificate(ders[0])
	if err != nil || !key.PublicKey.Equal(leaf.PublicKey) || !slices.Equal(leaf.DNSNames, []string{domain}) {
		return empty, errOrder
	}
	pool := x509.NewCertPool()
	var chain []byte
	for _, der := range ders[1:] {
		ca, e := x509.ParseCertificate(der)
		if e != nil {
			return empty, errOrder
		}
		pool.AddCert(ca)
		chain = append(chain, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
	}
	if _, err = leaf.Verify(x509.VerifyOptions{Roots: o.roots, Intermediates: pool, DNSName: strings.Replace(domain, "*.", "pilot.", 1)}); err != nil {
		return empty, errOrder
	}
	raw, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return empty, errOrder
	}
	defer clear(raw)
	return Bundle{Leaf: leaf, Chain: chain, Key: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw})}, nil
}

func (o dnsOrder) prove(ctx context.Context, domain, url string, ch *acme.Challenge) (err error) {
	value, e := o.client.DNS01ChallengeRecord(ch.Token)
	if e != nil {
		return errOrder
	}
	name := "_acme-challenge." + domain
	path := "/zones/" + o.zone + "/dns_records"
	var reply dnsReceipt
	if e = o.dns.request(ctx, "POST", path, map[string]any{"name": name, "type": "TXT", "content": value, "ttl": 60}, &reply); e != nil || !reply.Success || !ZoneID.MatchString(reply.Result.ID) {
		return errTXT
	}
	// Only delete the record ID returned by this creation, including on cancellation.
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var deleted dnsReceipt
		for i := 0; i < 2; i++ {
			e := o.dns.request(cleanup, "DELETE", path+"/"+reply.Result.ID, nil, &deleted)
			if errors.Is(e, errProviderNotFound) || e == nil && deleted.Success && deleted.Result.ID == reply.Result.ID {
				return
			}
		}
		err = errCleanup
	}()
	if reply.Result.Name != name || reply.Result.Type != "TXT" || strings.Trim(reply.Result.Content, `"`) != value {
		return errTXT
	}
	wait, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	for {
		values, e := o.lookup(wait, name+".")
		if e == nil && slices.Contains(values, value) {
			break
		}
		select {
		case <-wait.Done():
			return errors.New("Il TXT DNS-01 non è diventato visibile entro due minuti. Controlla la propagazione DNS.")
		case <-time.After(3 * time.Second):
		}
	}
	if _, e = o.client.Accept(ctx, ch); e != nil {
		return errOrder
	}
	if _, e = o.client.WaitAuthorization(ctx, url); e != nil {
		return errOrder
	}
	return nil
}
