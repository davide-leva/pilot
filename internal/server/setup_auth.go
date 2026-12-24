package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/png"
	"net/http"
	"time"

	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
	"pilot/internal/secrets"
)

func codeHash(code string) []byte {
	digest := sha256.Sum256([]byte(code))
	return digest[:]
}

// SetupCode is only called from the local CLI. Never log the returned value.
func SetupCode(ctx context.Context, db *sql.DB) (string, error) {
	code := rand.Text()
	res, err := db.ExecContext(ctx, `UPDATE pilot_setup SET code_hash=$1, expires_at=now()+interval '10 minutes',
 pending_factor=NULL,pending_recovery=NULL WHERE step=1 AND NOT EXISTS(SELECT FROM users)`, codeHash(code))
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return "", errors.New("amministratore già configurato")
	}
	return code, nil
}
func (a api) setupStatus(w http.ResponseWriter, r *http.Request) {
	var initial, mfa bool
	if a.db.QueryRowContext(r.Context(), `SELECT step=1, EXISTS(SELECT FROM users WHERE username='admin' AND factor IS NOT NULL) FROM pilot_setup`).Scan(&initial, &mfa) != nil {
		unavailable(w)
		return
	}
	json.NewEncoder(w).Encode(object{"initial": initial, "mfa": mfa})
}

func (a api) enrollAdmin(v *secrets.Vault, prepare bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Code, Password, OTP string }
		if !bodyJSON(w, r, &in) || in.Code == "" || !prepare && (len(in.Password) < 12 || len(in.Password) > 72) {
			fail(w, 400, "Inserisci il codice e una password di 12–72 byte")
			return
		}
		ctx := r.Context()
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			unavailable(w)
			return
		}
		defer tx.Rollback()
		var encrypted, recovery []byte
		err = tx.QueryRowContext(ctx, `SELECT pending_factor,pending_recovery FROM pilot_setup
 WHERE step=1 AND code_hash=$1 AND expires_at>clock_timestamp() AND NOT EXISTS(SELECT FROM users) FOR UPDATE`, codeHash(in.Code)).Scan(&encrypted, &recovery)
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 403, "Codice non valido o scaduto. Se necessario, esegui make setup-code.")
			return
		}
		if err != nil {
			unavailable(w)
			return
		}
		if prepare {
			key, err := totp.Generate(totp.GenerateOpts{Issuer: "Pilot", AccountName: "admin"})
			if err != nil {
				unavailable(w)
				return
			}
			qr, err := key.Image(200, 200)
			if err != nil {
				unavailable(w)
				return
			}
			var buf bytes.Buffer
			if png.Encode(&buf, qr) != nil {
				unavailable(w)
				return
			}
			codes, hashes := make([]string, 8), make([]string, 8)
			for i := range codes {
				codes[i] = rand.Text()
				hashes[i] = base64.RawURLEncoding.EncodeToString(codeHash(codes[i]))
			}
			data, _ := json.Marshal(hashes)
			if _, err = tx.ExecContext(ctx, "UPDATE pilot_setup SET pending_factor=$1,pending_recovery=$2", v.SealFactor(key.Secret()), data); err != nil || tx.Commit() != nil {
				unavailable(w)
				return
			}
			json.NewEncoder(w).Encode(object{"qr": buf.Bytes(), "seed": key.Secret(), "recovery": codes})
			return
		}
		counter := factorCounter(v, encrypted, in.OTP)
		if counter == 0 {
			fail(w, 400, "Codice dell’app non valido. Controlla l’orario e la chiave.")
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), 12)
		if err != nil {
			unavailable(w)
			return
		}
		var id int64
		if tx.QueryRowContext(ctx, `INSERT INTO users(username,password_hash,factor,recovery,last_counter)
 VALUES('admin',$1,$2,$3,$4) RETURNING id`, string(hash), encrypted, recovery, counter).Scan(&id) != nil {
			unavailable(w)
			return
		}
		if _, err = tx.ExecContext(ctx, `UPDATE pilot_setup SET step=2,code_hash=NULL,expires_at=NULL,pending_factor=NULL,pending_recovery=NULL`); err != nil || tx.Commit() != nil {
			unavailable(w)
			return
		}
		a.issueSession(w, r, id)
	}
}

func factorCounter(v *secrets.Vault, encrypted []byte, code string) int64 {
	if v == nil || len(encrypted) == 0 || len(code) != 6 {
		return 0
	}
	seed, err := v.OpenFactor(encrypted)
	if err != nil {
		return 0
	}
	defer clear(seed)
	now := time.Now()
	for _, delta := range []time.Duration{0, -30 * time.Second, 30 * time.Second} {
		t := now.Add(delta)
		expected, err := totp.GenerateCode(string(seed), t)
		if err == nil && expected == code {
			return t.Unix() / 30
		}
	}
	return 0
}

func (a api) consumeFactor(ctx context.Context, v *secrets.Vault, id int64, encrypted []byte, code string) bool {
	var res sql.Result
	var err error
	if counter := factorCounter(v, encrypted, code); counter != 0 {
		res, err = a.db.ExecContext(ctx, "UPDATE users SET last_counter=$2 WHERE id=$1 AND last_counter<$2", id, counter)
	} else {
		digest := base64.RawURLEncoding.EncodeToString(codeHash(code))
		res, err = a.db.ExecContext(ctx, "UPDATE users SET recovery=recovery-$2::text WHERE id=$1 AND recovery ? $2", id, digest)
	}
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}
