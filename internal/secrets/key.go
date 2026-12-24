// Package secrets keeps plaintext within the server and never exposes a read API.
package secrets

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
)

type Vault struct {
	db   *sql.DB
	aead cipher.AEAD
}

// A database restored without its original key must not initialize a new vault.
func Open(ctx context.Context, db *sql.DB, path string) (*Vault, error) {
	var expected []byte
	err := db.QueryRowContext(ctx, "SELECT key_hash FROM vault_identity").Scan(&expected)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	key, err := os.ReadFile(path)
	if os.IsNotExist(err) && expected == nil {
		key = make([]byte, 32)
		rand.Read(key)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return nil, err
		}
		_, err = f.Write(key)
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
	} else if err != nil {
		return nil, err
	}
	defer clear(key)
	digest := sha256.Sum256(key)
	if len(key) != 32 || expected != nil && !bytes.Equal(expected, digest[:]) {
		return nil, errors.New("chiave dell’archivio secret non valida")
	}
	if expected == nil {
		if _, err = db.ExecContext(ctx, "INSERT INTO vault_identity(key_hash) VALUES ($1)", digest[:]); err != nil {
			return nil, err
		}
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &Vault{db, aead}, nil
}

func aad(id, ref string, version int64) []byte {
	return []byte(fmt.Sprintf("pilot/secret/v1:%s:%s:%d", id, ref, version))
}

// Authentication factors never enter the list of deployable secrets.
func (v *Vault) SealFactor(seed string) []byte {
	return v.aead.Seal(nil, nil, []byte(seed), []byte("pilot/admin/totp/v1"))
}
func (v *Vault) OpenFactor(ciphertext []byte) ([]byte, error) {
	return v.aead.Open(nil, nil, ciphertext, []byte("pilot/admin/totp/v1"))
}
