// Package settings exposes a read-only snapshot of non-secret instance options.
// Only the single Pilot server publishes a snapshot, after a committed change.
package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"sync/atomic"
)

var current atomic.Pointer[map[string]string]

func Load(ctx context.Context, db *sql.DB) error {
	var raw []byte
	if err := db.QueryRowContext(ctx, "SELECT settings FROM pilot_setup").Scan(&raw); err != nil {
		return err
	}
	var values map[string]string
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	Publish(values)
	return nil
}
func Publish(values map[string]string) { current.Store(&values) }
func Get(key string) string {
	if snapshot := current.Load(); snapshot != nil {
		if value, ok := (*snapshot)[key]; ok {
			return value
		}
	}
	return os.Getenv(key)
}
