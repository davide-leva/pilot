package catalog

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (a Adapter) labCertificate(ctx context.Context, p Prepared) error {
	if !Lab || a.Endpoint != "http://npm:81" {
		return ErrUnsupported
	}
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		return ErrProvider
	}
	serial, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if e != nil {
		return ErrProvider
	}
	expiry := time.Now().AddDate(1, 0, 0)
	if old, e := time.Parse(time.RFC3339, p.Item.Expires); e == nil && !expiry.After(old) {
		expiry = old.AddDate(0, 1, 0)
	}
	tmpl := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: p.Item.Domain}, DNSNames: []string{p.Item.Domain}, NotBefore: time.Now().Add(-time.Minute), NotAfter: expiry, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, e := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if e != nil {
		return ErrProvider
	}
	private, e := x509.MarshalPKCS8PrivateKey(key)
	if e != nil {
		return ErrProvider
	}
	defer clear(private)
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	for name, block := range map[string]*pem.Block{"certificate": {Type: "CERTIFICATE", Bytes: der}, "certificate_key": {Type: "PRIVATE KEY", Bytes: private}} {
		part, e := writer.CreateFormFile(name, name+".pem")
		if e != nil || pem.Encode(part, block) != nil {
			return ErrProvider
		}
	}
	if writer.Close() != nil {
		return ErrProvider
	}
	defer clear(buf.Bytes())
	path := strings.TrimSuffix(p.path, "/renew")
	if p.Action == "create" {
		var created struct{ ID int }
		if a.request(ctx, "POST", p.path, p.body, &created) != nil || created.ID < 1 {
			return ErrProvider
		}
		path += "/" + strconv.Itoa(created.ID)
	}
	req, e := http.NewRequestWithContext(ctx, "POST", a.Endpoint+path+"/upload", &buf)
	if e != nil {
		return ErrProvider
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, e := client.Do(req)
	if e != nil {
		return ErrProvider
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return ErrProvider
	}
	return nil
}
