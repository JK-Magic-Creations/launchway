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
	// EnvPostgresRequired is set to 1 by the gates (make, the pipeline): with it,
	// a missing server fails the test instead of skipping it.
	EnvPostgresRequired = "LAUNCHWAY_POSTGRES_REQUIRED"
)

// NeedPostgres returns the address of the throwaway PostgreSQL server the test
// needs. When there is none, the test fails if the gates required one
// (EnvPostgresRequired=1) and is skipped otherwise, so a bare `go test` of one
// package works without a server while no gate can pass by not running.
func NeedPostgres(t testing.TB) string {
	t.Helper()
	if addr := os.Getenv(EnvPostgres); addr != "" {
		return addr
	}
	if os.Getenv(EnvPostgresRequired) == "1" {
		t.Fatalf("no PostgreSQL: set %s (scripts/ci/test-postgres.sh up starts one)", EnvPostgres)
	}
	t.Skipf("no PostgreSQL: set %s (scripts/ci/test-postgres.sh up starts one)", EnvPostgres)
	return ""
}
