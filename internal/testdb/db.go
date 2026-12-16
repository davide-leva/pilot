// Package testdb isolates integration tests in dedicated PostgreSQL schemas.
package testdb

import (
	"crypto/rand"
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"pilot"
)

func Open(t *testing.T) *sql.DB {
	t.Helper()
	url := os.Getenv("PILOT_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("requires temporary PostgreSQL")
	}
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	admin := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { admin.Close() })
	schema := "pilot_test_" + strings.ToLower(rand.Text())
	if _, err = admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error(err)
		}
	})
	scoped := cfg.Copy()
	scoped.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*scoped)
	t.Cleanup(func() { db.Close() })
	goose.SetBaseFS(pilot.Assets)
	if err = goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	if err = goose.Up(db, "migrations"); err != nil {
		t.Fatal(err)
	}
	return db
}
