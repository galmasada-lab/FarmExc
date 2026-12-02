// Package pgtest gives tests a fresh, empty PostgreSQL database.
//
// Set FARMEXC_TEST_DATABASE_URL to a DSN of a role that may create databases, e.g.
// "postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable". Without it, database tests are
// skipped, unless FARMEXC_REQUIRE_PG=1 (set in CI), in which case they fail.
package pgtest

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"testing"

	_ "github.com/lib/pq" // driver
)

// DSN creates a database for this test, drops it when the test ends, and returns its DSN.
func DSN(t testing.TB) string {
	t.Helper()
	base := os.Getenv("FARMEXC_TEST_DATABASE_URL")
	if base == "" {
		if os.Getenv("FARMEXC_REQUIRE_PG") == "1" {
			t.Fatal("FARMEXC_TEST_DATABASE_URL is not set but FARMEXC_REQUIRE_PG=1")
		}
		t.Skip("PostgreSQL tests skipped: set FARMEXC_TEST_DATABASE_URL")
	}
	admin, err := sql.Open("postgres", base)
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	name := "farmexc_test_" + hex.EncodeToString(b)
	if _, err := admin.Exec(`CREATE DATABASE ` + name); err != nil {
		admin.Close()
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(`DROP DATABASE IF EXISTS ` + name + ` WITH (FORCE)`)
		admin.Close()
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	return u.String()
}
