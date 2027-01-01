package catalog

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/acme"
)

// Exercise the actual ACME client, including its CSR, without contacting any CA.
func TestDNS01Order(t *testing.T) {
	const tech = "https://dns.test"
	for _, tc := range []struct {
		endpoint             string
		fail, mirror, reject bool
	}{{endpoint: Cloudflare}, {endpoint: Cloudflare, fail: true}, {endpoint: tech}, {endpoint: tech, fail: true}, {endpoint: Cloudflare, mirror: true}, {endpoint: Cloudflare, mirror: true, fail: true}, {endpoint: Cloudflare, mirror: true, reject: true}} {
		fail := tc.fail
		t.Run(fmt.Sprint(tc.endpoint, "-deny-validation-", fail), func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			must(e)
			caKey, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			must(e)
			root := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test CA"}, BasicConstraintsValid: true, IsCA: true, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(1, 0, 0), KeyUsage: x509.KeyUsageCertSign}
			raw, e := x509.CreateCertificate(rand.Reader, root, root, &caKey.PublicKey, caKey)
			must(e)
			root, e = x509.ParseCertificate(raw)
			must(e)
			roots := x509.NewCertPool()
			roots.AddCert(root)
			zone := strings.Repeat("a", 32)
			if tc.endpoint == tech {
				t.Setenv("PILOT_TECHNITIUM_URL", tech)
				zone = "example.org"
			}
			path := "/zones/" + zone + "/dns_records"
			rid := strings.Repeat("b", 32)
			const record = "_acme-challenge.example.org"
			var value, chain string
			var accepted, deleted, techDeleted, techAdded bool
			const ca = "https://ca.invalid"
			client := &http.Client{Transport: lifecycleTransport(func(r *http.Request) (*http.Response, error) {
				h := http.Header{}
				h.Set("Replay-Nonce", rand.Text())
				code := 200
				var body string
				if r.URL.Host == "ca.invalid" && r.Header.Get("Authorization") != "" {
					t.Fatal("provider token sent to CA")
				}
				switch strings.TrimPrefix(strings.TrimPrefix(r.URL.String(), Cloudflare), ca) {

				case tech + "/api/zones/records/add", tech + "/api/zones/records/delete":
					if r.Method != "POST" || r.PostFormValue("token") != "test" || r.FormValue("domain") != record || r.FormValue("type") != "TXT" || r.FormValue("zone") != "example.org" || r.Header.Get("Authorization") != "Bearer test" {
						t.Fatal("unexpected Technitium request")
					}
					if strings.HasSuffix(r.URL.Path, "/add") {
						if tc.mirror && (value == "" || value != r.FormValue("text")) {
							t.Fatal("different TXT")
						}
						if tc.reject {
							body = `{"status":"error"}`
							break
						}
						techAdded = true
						value = r.FormValue("text")
						if value == "" || r.FormValue("overwrite") != "false" {
							t.Fatal("invalid challenge")
						}
					} else {
						if value == "" || value != r.FormValue("text") {
							t.Fatal("wrong TXT cleanup")
						}
						techDeleted = true
						if !tc.mirror {
							deleted = true
						}
					}
					body = `{"status":"ok"}`
				case "/directory":
					body = `{"newAccount":"https://ca.invalid/register","newOrder":"https://ca.invalid/orders","newNonce":"https://ca.invalid/nonce"}`
				case "/nonce":
				case "/register":
					code = 201
					h.Set("Location", ca+"/account")
					body = `{"status":"valid"}`
				case "/orders":
					code = 201
					h.Set("Location", ca+"/order")
					body = `{"status":"pending","authorizations":["https://ca.invalid/auth"]}`
				case "/auth":
					status := "pending"
					if accepted {
						status = "valid"
					}
					body = fmt.Sprintf(`{"status":%q,"identifier":{"type":"dns","value":"example.org"},"wildcard":true,"challenges":[{"type":"http-01","url":"https://ca.invalid/wrong"},{"type":"dns-01","token":"token","url":"https://ca.invalid/challenge"}]}`, status)
				case "/challenge":
					if value == "" || deleted || tc.mirror && !techAdded {
						t.Fatal("challenge without TXT")
					}
					accepted = true
					if fail {
						code = 400
						body = `{"detail":"sensitive test value"}`
					} else {
						body = `{"type":"dns-01","status":"valid"}`
					}
				case "/order":
					body = `{"status":"ready","finalize":"https://ca.invalid/finalize"}`
				case "/finalize":
					var jws struct{ Payload string }
					must(json.NewDecoder(r.Body).Decode(&jws))
					payload, e := base64.RawURLEncoding.DecodeString(jws.Payload)
					must(e)
					var req struct{ CSR string }
					must(json.Unmarshal(payload, &req))
					csrRaw, e := base64.RawURLEncoding.DecodeString(req.CSR)
					must(e)
					csr, e := x509.ParseCertificateRequest(csrRaw)
					must(e)
					must(csr.CheckSignature())
					leaf := &x509.Certificate{SerialNumber: big.NewInt(2), DNSNames: csr.DNSNames, Subject: csr.Subject, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().AddDate(0, 2, 0)}
					der, e := x509.CreateCertificate(rand.Reader, leaf, root, csr.PublicKey, caKey)
					must(e)
					for _, v := range [][]byte{der, raw} {
						chain += string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: v}))
					}
					body = `{"status":"valid","certificate":"https://ca.invalid/chain"}`
				case "/chain":
					body = chain
				case "/zones/" + zone:
					body = fmt.Sprintf(`{"success":true,"result":{"id":%q,"name_servers":["one.ns.cloudflare.com","two.ns.cloudflare.com"]}}`, zone)
				case path:
					if r.Method != "POST" || value != "" || r.Header.Get("Authorization") != "Bearer test" {
						t.Fatal("unexpected DNS write")
					}
					var txt dnsRecord
					must(json.NewDecoder(r.Body).Decode(&txt))
					if txt.Type != "TXT" || txt.Name != record || txt.TTL != 60 {
						t.Fatal(txt)
					}
					value = txt.Content
					body = fmt.Sprintf(`{"success":true,"result":{"id":%q,"type":"TXT","name":%q,"content":%q}}`, rid, record, value)
				case path + "/" + rid:
					if r.Method != "DELETE" || deleted {
						t.Fatal("unexpected cleanup")
					}
					deleted = true
					body = fmt.Sprintf(`{"success":true,"result":{"id":%q}}`, rid)
				default:
					t.Fatal("unexpected request", r.URL.Path)
				}
				return &http.Response{Header: h, StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			})}
			order := dnsOrder{client: &acme.Client{Key: key, DirectoryURL: ca + "/directory", HTTPClient: client}, dns: Adapter{Endpoint: tc.endpoint, Client: client, Token: "test"}, zone: zone, roots: roots, lookup: func(_ context.Context, server, name string) ([]string, error) {
				if name != record+"." {
					t.Fatal(name)
				}
				if tc.endpoint == tech && server == "" {
					return []string{value}, nil
				}
				switch server {
				case "one.ns.cloudflare.com.":
					return []string{"old-challenge"}, nil
				case "two.ns.cloudflare.com.":
					return []string{"unrelated", value}, nil
				default:
					t.Fatalf("unexpected resolver %q", server)
					return nil, nil
				}
			}}
			if tc.mirror {
				t.Setenv("PILOT_TECHNITIUM_URL", tech)
				order.mirrors = []ChallengeZone{{DNS: Adapter{Endpoint: tech, Client: client, Token: "test"}, Zone: "example.org"}}
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			bundle, e := order.issue(ctx, "*.example.org")
			if tc.reject {
				if accepted || !deleted || techDeleted || e != errTXT {
					t.Fatal("partial challenge cleanup", e)
				}
				return
			}
			if !accepted || !deleted || fail != (e != nil) || tc.mirror && !techDeleted {
				t.Fatal(accepted, deleted, e)
			}
			if !fail && (bundle.Leaf.Subject.CommonName != "*.example.org" || len(bundle.Key) == 0 || len(bundle.Chain) == 0) {
				t.Fatal("invalid bundle")
			}
			if fail && e != errOrder {
				t.Fatal(e)
			}
		})
	}
}

func TestDNS01ResolverFallback(t *testing.T) {
	o := dnsOrder{lookup: func(ctx context.Context, server, name string) ([]string, error) {
		if server != "" {
			return nil, context.DeadlineExceeded
		}
		return []string{"current"}, nil
	}}
	servers := []string{"one.ns.cloudflare.com.", ""}
	if !o.visible(t.Context(), servers, "example.org.", "current") || o.visible(t.Context(), servers, "example.org.", "stale") {
		t.Fatal("fallback must match the exact challenge")
	}
}
