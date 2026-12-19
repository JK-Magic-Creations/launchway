// Package openbaotest holds the test of the Station's Vault reader against a real OpenBao server. The test is behind the build tag
// openbao, and runs with `make openbao-test`, which starts the throwaway server (scripts/ci/test-openbao.sh) and stops it after. The
// fake-server tests of the reader (station/secrets) stay in the ordinary run.
package openbaotest
