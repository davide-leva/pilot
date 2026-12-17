package server

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
)

// Pilot is the OAuth resource server. The external issuer authenticates
// users and issues short-lived, audience-restricted JWT access tokens.
type delegation struct {
	Client    string `json:"client_id"`
	Subject   string `json:"sub"`
	Username  string `json:"username"`
	Resources grants `json:"resources"`
}
type mcpConfig struct {
	origin, issuer string
	key            *rsa.PublicKey
	clients        []delegation
}

func mcpSettings() *mcpConfig {
	if os.Getenv("PILOT_MCP_ENABLED") != "1" {
		return nil
	}
	cfg := &mcpConfig{origin: os.Getenv("PILOT_MCP_ORIGIN"), issuer: os.Getenv("PILOT_MCP_ISSUER")}
	for _, s := range []string{cfg.origin, cfg.issuer} {
		u, err := url.Parse(s)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || s == cfg.origin && s != "https://"+u.Host {
			return nil
		}
	}
	der, err := base64.StdEncoding.DecodeString(os.Getenv("PILOT_MCP_PUBLIC_KEY"))
	if err != nil {
		return nil
	}
	pub, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil
	}
	key, ok := pub.(*rsa.PublicKey)
	if !ok || key.N.BitLen() < 2048 {
		return nil
	}
	cfg.key = key
	if json.Unmarshal([]byte(os.Getenv("PILOT_MCP_CLIENTS")), &cfg.clients) != nil || len(cfg.clients) == 0 {
		return nil
	}
	for i, d := range cfg.clients {
		if d.Client == "" || d.Subject == "" || d.Username != "admin" || len(d.Resources) == 0 {
			return nil
		}
		for _, before := range cfg.clients[:i] {
			if before.Client == d.Client && before.Subject == d.Subject {
				return nil
			}
		}
		for scope, ids := range d.Resources {
			if !knownScope(scope) || len(ids) == 0 {
				return nil
			}
			for _, key := range ids {
				if key == "" || !resourceKey.MatchString(key) {
					return nil
				}
			}
		}
	}
	return cfg
}

type tokenClaims struct {
	Iss           string
	Sub           string
	Aud           json.RawMessage
	Exp, Nbf, Iat int64
	Client        string `json:"client_id"`
	Scope         string
}

func (c *mcpConfig) verify(token string) (tokenClaims, bool) {
	var claims tokenClaims
	if len(token) > 16384 {
		return claims, false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return claims, false
	}
	decode := base64.RawURLEncoding.Strict().DecodeString
	header, err := decode(parts[0])
	var h struct {
		Alg, Typ string
		Crit     json.RawMessage
	}
	if err != nil || json.Unmarshal(header, &h) != nil || h.Alg != "RS256" || !strings.EqualFold(h.Typ, "at+jwt") || h.Crit != nil {
		return claims, false
	}
	sig, err := decode(parts[2])
	hash := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err != nil || rsa.VerifyPKCS1v15(c.key, crypto.SHA256, hash[:], sig) != nil {
		return claims, false
	}
	raw, err := decode(parts[1])
	if err != nil || json.Unmarshal(raw, &claims) != nil {
		return claims, false
	}
	now := time.Now().Unix()
	if claims.Iss != c.issuer || claims.Sub == "" || claims.Client == "" || claims.Iat <= 0 || claims.Iat > now || claims.Nbf > now || claims.Exp <= now {
		return claims, false
	}
	var audiences []string
	var single string
	if json.Unmarshal(claims.Aud, &single) == nil {
		audiences = []string{single}
	} else if json.Unmarshal(claims.Aud, &audiences) != nil {
		return claims, false
	}
	return claims, slices.Contains(audiences, c.origin+"/mcp")
}
func (c *mcpConfig) identity(o observer, r *http.Request) (principal, int) {
	var p principal
	headers := r.Header.Values("Authorization")
	if len(headers) != 1 {
		return p, 401
	}
	kind, token, _ := strings.Cut(headers[0], " ")
	claims, ok := c.verify(token)
	if !strings.EqualFold(kind, "Bearer") || !ok {
		return p, 401
	}
	for _, d := range c.clients {
		if claims.Client != d.Client || claims.Sub != d.Subject {
			continue
		}
		if o.db.QueryRowContext(r.Context(), "SELECT id FROM users WHERE username=$1 AND username='admin'", d.Username).Scan(&p.user) != nil {
			return p, 403
		}
		p.client = "mcp/" + d.Client
		p.grant = grantID(d)
		p.allow = grants{}
		for _, scope := range strings.Fields(claims.Scope) {
			if ids := d.Resources[scope]; len(ids) > 0 {
				p.allow[scope] = ids
			}
		}
		if len(p.tools()) > 0 {
			return p, 200
		}
	}
	return p, 403
}
