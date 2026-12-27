package secrets

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"database/sql"
	"errors"
)

// Keep the ACME account independent of individual orders and their rollbacks.
func (v *Vault) ACMEAccount(ctx context.Context) (*ecdsa.PrivateKey, error) {
	aad := []byte("pilot/acme/account/v1")
	var sealed []byte
	err := v.db.QueryRowContext(ctx, "SELECT ciphertext FROM acme_account").Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if e != nil {
			return nil, e
		}
		raw, e := x509.MarshalECPrivateKey(key)
		if e != nil {
			return nil, e
		}
		defer clear(raw)
		if _, e = v.db.ExecContext(ctx, "INSERT INTO acme_account(ciphertext) VALUES($1) ON CONFLICT DO NOTHING", v.aead.Seal(nil, nil, raw, aad)); e != nil {
			return nil, e
		}
		err = v.db.QueryRowContext(ctx, "SELECT ciphertext FROM acme_account").Scan(&sealed)
	}
	if err != nil {
		return nil, err
	}
	data, err := v.aead.Open(nil, nil, sealed, aad)
	if err != nil {
		return nil, err
	}
	defer clear(data)
	return x509.ParseECPrivateKey(data)
}
