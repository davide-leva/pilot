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
	v := &Vault{db, aead}
	if err := v.migrateSystemRef(ctx, legacyGiteaRef, GiteaRef); err != nil {
		return nil, fmt.Errorf("migrazione credenziale Gitea: %w", err)
	}
	if err := v.migrateSystemRef(ctx, legacyOpenAIRef, OpenAIRef); err != nil {
		return nil, fmt.Errorf("migrazione credenziale OpenAI: %w", err)
	}
	return v, nil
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

// Keep the panel login separate from secrets that can be injected into stacks.
func (v *Vault) SealNPMLogin(endpoint string, login []byte) []byte {
	return v.aead.Seal(nil, nil, login, []byte("pilot/npm/login/v1:"+endpoint))
}
func (v *Vault) OpenNPMLogin(endpoint string, sealed []byte) ([]byte, error) {
	return v.aead.Open(nil, nil, sealed, []byte("pilot/npm/login/v1:"+endpoint))
}

// Router credentials are never available to application deployments.
func (v *Vault) SealRouter(origin string, login []byte) []byte {
	return v.aead.Seal(nil, nil, login, []byte("pilot/router/nx200/v1:"+origin))
}
func (v *Vault) OpenRouter(origin string, sealed []byte) ([]byte, error) {
	return v.aead.Open(nil, nil, sealed, []byte("pilot/router/nx200/v1:"+origin))
}

// Signing keys are internal to the connector and cannot be listed or injected.
func (v *Vault) SealGiteaHook(binding string, key []byte) []byte {
	return v.aead.Seal(nil, nil, key, []byte("pilot/gitea/hook/v1:"+binding))
}
func (v *Vault) OpenGiteaHook(binding string, data []byte) ([]byte, error) {
	return v.aead.Open(nil, nil, data, []byte("pilot/gitea/hook/v1:"+binding))
}

// The reference is authenticated alongside the ID and version. Rename and
// reseal together, keeping the same ID for bindings and audit history.
func (v *Vault) migrateSystemRef(ctx context.Context, oldRef, newRef string) error {
	tx, err := v.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id string
	var version int64
	var ciphertext []byte
	err = tx.QueryRowContext(ctx, `SELECT id,version,ciphertext FROM secrets WHERE ref=$1
 AND ($2 OR EXISTS (SELECT FROM pilot_setup WHERE settings->>'PILOT_GITEA_URL'<>'')) FOR UPDATE`, oldRef, oldRef != legacyGiteaRef).Scan(&id, &version, &ciphertext)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	token, err := v.aead.Open(nil, nil, ciphertext, aad(id, oldRef, version))
	if err != nil {
		return err
	}
	defer clear(token)
	sealed := v.aead.Seal(nil, nil, token, aad(id, newRef, version))
	if _, err = tx.ExecContext(ctx, "UPDATE secrets SET ref=$1,ciphertext=$2,revision=revision+1,updated_at=now() WHERE id=$3", newRef, sealed, id); err != nil {
		return err
	}
	return tx.Commit()
}

func PVEBinding(id, endpoint, tokenID, ca string) string {
	return id + "\x00" + endpoint + "\x00" + tokenID + "\x00" + ca
}

// PVE API tokens are bound to their source and never exposed to deployments.
func (v *Vault) SealPVE(binding string, token []byte) []byte {
	return v.aead.Seal(nil, nil, token, []byte("pilot/pve/v1:"+binding))
}
func (v *Vault) OpenPVE(binding string, sealed []byte) ([]byte, error) {
	return v.aead.Open(nil, nil, sealed, []byte("pilot/pve/v1:"+binding))
}

// AgentRegistrationToken keeps the reusable credential outside deployable secrets.
func (v *Vault) AgentRegistrationToken(ctx context.Context, rotate bool) (string, error) {
	const domain = "pilot/agent-registration/v1"
	var sealed []byte
	if !rotate {
		err := v.db.QueryRowContext(ctx, "SELECT ciphertext FROM agent_registration_token").Scan(&sealed)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	if sealed == nil {
		token := []byte(rand.Text())
		digest := sha256.Sum256(token)
		ciphertext := v.aead.Seal(nil, nil, token, []byte(domain))
		// Concurrent first reads must all return the same token.
		err := v.db.QueryRowContext(ctx, `INSERT INTO agent_registration_token AS current_token (digest,ciphertext)
			VALUES ($1,$2) ON CONFLICT (singleton) DO UPDATE SET
			digest=CASE WHEN $3 THEN excluded.digest ELSE current_token.digest END,
			ciphertext=CASE WHEN $3 THEN excluded.ciphertext ELSE current_token.ciphertext END
			RETURNING ciphertext`, digest[:], ciphertext, rotate).Scan(&sealed)
		if err != nil {
			return "", err
		}
	}
	token, err := v.aead.Open(nil, nil, sealed, []byte(domain))
	return string(token), err
}
