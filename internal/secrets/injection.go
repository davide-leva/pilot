package secrets

import (
	"bytes"
	"context"
	"database/sql"
	"sort"
	"strings"
)

// Pin is safe to include in a plan. The ID also detects delete/recreate at v1.
type Pin struct {
	ID      string `json:"id"`
	Ref     string `json:"ref"`
	Version int64  `json:"version"`
}

// WithEnvironment receives server-authorized pins only. Values live for the
// duration of consume, never in the durable job or its result.
func (v *Vault) WithEnvironment(ctx context.Context, tx *sql.Tx, pins map[string]Pin, consume func([][]byte) error) error {
	names := make([]string, 0, len(pins))
	for name := range pins {
		names = append(names, name)
	}
	sort.Strings(names)
	env := make([][]byte, 0, len(names))
	defer func() {
		for _, entry := range env {
			clear(entry)
		}
	}()
	for _, name := range names {
		p := pins[name]
		if !variablePattern.MatchString(name) || !refPattern.MatchString(p.Ref) || p.Ref == GiteaRef || p.Ref == GitLabRef || p.Ref == OpenAIRef || p.Ref == legacyOpenAIRef || strings.HasPrefix(p.Ref, "secret://monitor/") || strings.HasPrefix(p.Ref, "secret://git-") || p.ID == "" || p.Version < 1 {
			return ErrInvalid
		}
		var sealed []byte
		if err := tx.QueryRowContext(ctx, "SELECT ciphertext FROM secrets WHERE id=$1 AND ref=$2 AND version=$3 FOR SHARE", p.ID, p.Ref, p.Version).Scan(&sealed); err != nil {
			return ErrStale
		}
		value, err := v.aead.Open(nil, nil, sealed, aad(p.ID, p.Ref, p.Version))
		if err != nil || len(value) == 0 || bytes.IndexByte(value, 0) >= 0 {
			clear(value)
			return ErrInvalid
		}
		env = append(env, append([]byte(name+"="), value...))
		clear(value)
	}
	return consume(env)
}
