package testlib

import (
	"os"
	"testing"
)

// Names of the environment variables that tell the test of a real OpenBao (or Vault) server where one is. This package is the one
// place the tests read them.
const (
	// EnvOpenBao is the address of a throwaway dev-mode OpenBao server, http://host:port, whose root token is OpenBaoRootToken.
	EnvOpenBao = "LAUNCHWAY_TEST_OPENBAO"
	// OpenBaoRootToken is the fixed root token of the throwaway server scripts/ci/test-openbao.sh starts. It opens nothing but that
	// server, which keeps its data in memory.
	OpenBaoRootToken = "test-only-root-token"
)

// NeedOpenBao returns the address of the throwaway OpenBao server the test needs. When there is none the test fails, with the way to
// start one: a test never skips, so no gate can pass by not running.
func NeedOpenBao(t testing.TB) string {
	t.Helper()
	addr := os.Getenv(EnvOpenBao)
	if addr == "" {
		t.Fatalf("no OpenBao: set %s (scripts/ci/test-openbao.sh up starts one; make openbao-test does both)", EnvOpenBao)
	}
	return addr
}
