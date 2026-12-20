package api

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/evyz/litematic-ai/services/api/internal/store"
)

// testStore opens a store in its own temporary schema of the database from PG*.
func testStore(t *testing.T, ctx context.Context) (*store.Store, *sql.DB) {
	t.Helper()
	if os.Getenv("DB_TEST") != "1" {
		t.Skip("set DB_TEST=1 and PG* for a test database")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	admin, err := sql.Open("pgx", "")
	check(err)
	schema := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = admin.Exec("create schema " + schema)
	check(err)
	t.Cleanup(func() {
		admin.Exec("drop schema " + schema + " cascade")
		admin.Close()
	})
	t.Setenv("PGOPTIONS", "-c search_path="+schema)
	s, err := store.Open(ctx)
	check(err)
	db, err := sql.Open("pgx", "")
	check(err)
	t.Cleanup(func() { db.Close() })
	var current string
	check(db.QueryRow("select current_schema()").Scan(&current))
	if current != schema {
		t.Fatal(current)
	}
	return s, db
}
