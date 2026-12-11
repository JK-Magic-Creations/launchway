package testlib

import (
	"os"
	"testing"
)

// Names of the environment variables that tell the tests where PostgreSQL is.
// This package is the one place the tests read them.
const (
	// EnvPostgres is the address of a throwaway PostgreSQL server whose login
	// is a superuser: the helper makes the database logins and databases in it.
	EnvPostgres = "LAUNCHWAY_TEST_POSTGRES"
)

// NeedPostgres returns the address of the throwaway PostgreSQL server the test
// needs. When there is none the test fails, with the way to start one: a test
// never skips, so no gate can pass by not running.
func NeedPostgres(t testing.TB) string {
	t.Helper()
	addr := os.Getenv(EnvPostgres)
	if addr == "" {
		t.Fatalf("no PostgreSQL: set %s (scripts/ci/test-postgres.sh up starts one)", EnvPostgres)
	}
	return addr
}
