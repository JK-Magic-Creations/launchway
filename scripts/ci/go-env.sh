# shellcheck shell=sh
# Sourced by the pipeline's steps (`. scripts/ci/go-env.sh`): the module and build caches live in the workspace,
# where the step's cache saves them. A GOMODCACHE the runner sets is kept.
unset SSH_ASKPASS
export GIT_ASKPASS=/bin/false GIT_TERMINAL_PROMPT=0 SSH_ASKPASS_REQUIRE=never
export GOMODCACHE="${GOMODCACHE:-$PWD/.cache/go-mod}" GOCACHE="$PWD/.cache/go-build" GOFLAGS="${GOFLAGS:-} -modcacherw"
# The throwaway PostgreSQL of a step that names the test-postgres service: it is in the step's own pod. Not a credential.
export LAUNCHWAY_TEST_POSTGRES="${LAUNCHWAY_TEST_POSTGRES:-postgres://launchway:launchway@127.0.0.1:5432/postgres?sslmode=disable}"
GOTOOLCHAIN="$(sh scripts/ci/toolchain.sh print)" && export GOTOOLCHAIN
