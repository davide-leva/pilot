// Package pve reads Proxmox inventory and runs explicitly authorized VM actions.
package pve

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Name     string `json:"name"`
	Endpoint string `json:"endpoint"`
	TokenID  string `json:"token_id"`
	Token    string `json:"token"`
	CA       string `json:"ca_pem"`
}

var tokenID = regexp.MustCompile(`^[a-zA-Z0-9._-]+@[a-zA-Z0-9._-]+![a-zA-Z0-9._-]+$`)
var tokenValue = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,256}$`)

func (c *Config) Validate() error {
	c.Name = strings.TrimSpace(c.Name)
	c.TokenID = strings.TrimSpace(c.TokenID)
	c.Token = strings.TrimSpace(c.Token)
	u, err := url.Parse(strings.TrimSpace(c.Endpoint))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || strings.HasSuffix(u.Host, ":") {
		return errors.New("Inserisci un indirizzo HTTPS senza percorso, ad esempio https://pve.example.org:8006")
	}
	if p := u.Port(); p != "" {
		n, e := strconv.ParseUint(p, 10, 16)
		if e != nil || n == 0 {
			return errors.New("Porta PVE non valida")
		}
	}
	c.Endpoint = "https://" + strings.ToLower(u.Host)
	if c.Name == "" || len(c.Name) > 100 || !tokenID.MatchString(c.TokenID) || !tokenValue.MatchString(c.Token) {
		return errors.New("Verifica nome, ID del token e valore del token PVE")
	}
	// Only the public certificate is returned to the edit form.
	c.CA = strings.TrimSpace(c.CA)
	if c.CA != "" {
		block, trailing := pem.Decode([]byte(c.CA))
		if block == nil || block.Type != "CERTIFICATE" || len(trailing) != 0 || !strings.HasPrefix(c.CA, "-----BEGIN CERTIFICATE-----") {
			return errors.New("Inserisci solo il certificato pubblico della CA in formato PEM")
		}
		c.CA = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: block.Bytes}))
	}
	return nil
}

// Allowlist fields instead of persisting arbitrary API payloads.
type Resource struct {
	Interfaces     []Interface `json:"interfaces,omitempty"`
	NetworkPartial bool        `json:"network_partial,omitempty"`
	// Missing samples (e.g. offline nodes) differ from actual zero use.
	CPU      *float64 `json:"cpu,omitempty"`
	MaxCPU   *float64 `json:"maxcpu,omitempty"`
	Mem      *float64 `json:"mem,omitempty"`
	MaxMem   *float64 `json:"maxmem,omitempty"`
	Disk     *float64 `json:"disk,omitempty"`
	MaxDisk  *float64 `json:"maxdisk,omitempty"`
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Node     string   `json:"node"`
	Name     string   `json:"name,omitempty"`
	VMID     int      `json:"vmid,omitempty"`
	Storage  string   `json:"storage,omitempty"`
	Status   string   `json:"status"`
	Template int      `json:"template,omitempty"`
}

func request(ctx context.Context, c Config, method, path string) ([]byte, error) {
	return formRequest(ctx, c, method, path, nil)
}
func formRequest(ctx context.Context, c Config, method, path string, params url.Values) ([]byte, error) {
	var roots *x509.CertPool
	if c.CA != "" {
		roots = x509.NewCertPool()
		if !roots.AppendCertsFromPEM([]byte(c.CA)) {
			return nil, errors.New("CA certificate not valid. Use PEM format")
		}
	}
	client := http.Client{
		Timeout:       12 * time.Second,
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Endpoint+"/api2/json"+path, strings.NewReader(params.Encode()))
	if err != nil {
		return nil, errors.New("Address PVE not valid")
	}
	if method == http.MethodPost || method == http.MethodPut {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Authorization", "PVEAPIToken="+c.TokenID+"="+c.Token)
	res, err := client.Do(req)
	if err != nil {
		var mismatch x509.HostnameError
		if errors.As(err, &mismatch) {
			return nil, errors.New("The PVE certificate does not cover the name or IP indicated. Use an address present in the node certificate")
		}
		var unknown x509.UnknownAuthorityError
		if errors.As(err, &unknown) {
			return nil, errors.New("CA PVE not recognized. Verify public certificate pve-root-ca.pem")
		}
		var cert *tls.CertificateVerificationError
		if errors.As(err, &cert) {
			return nil, errors.New("PVE certificate not verified. Check host name and CA")
		}
		return nil, errors.New("PVE not reachable. Check address, port and TLS connection")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 200:
	case 401, 403:
		return nil, errors.New("PVE access denied. Token verification and permissions")
	default:
		return nil, fmt.Errorf("Risposta PVE inattesa (HTTP %d)", res.StatusCode)
	}
	const limit = 8 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(body) > limit {
		return nil, errors.New("Incomplete PVE response")
	}
	return body, nil
}

func Read(ctx context.Context, c Config) ([]Resource, error) {
	body, err := request(ctx, c, http.MethodGet, "/cluster/resources")
	if err != nil {
		return nil, err
	}
	var result struct {
		Data []Resource `json:"data"`
	}
	invalid := errors.New("Inventory PVE incomplete or invalid")
	if json.Unmarshal(body, &result) != nil || result.Data == nil {
		return nil, invalid
	}
	seen := map[int]bool{}
	nodes := 0
	resources := []Resource{}
	for _, r := range result.Data {
		switch r.Type {
		case "node":
			nodes++
		case "qemu", "lxc":
			if r.VMID <= 0 || seen[r.VMID] {
				return nil, invalid
			}
			seen[r.VMID] = true
		case "storage":
			if r.Storage == "" {
				return nil, invalid
			}
		default:
			continue
		}
		if r.Node == "" || r.ID == "" {
			return nil, invalid
		}
		resources = append(resources, r)
	}
	if nodes == 0 {
		return nil, errors.New("No visible node. Check PVE token reading permissions")
	}
	return resources, nil
}
