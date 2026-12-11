# shellcheck shell=sh
# Sourced by the pipeline's steps (`. scripts/ci/go-env.sh`): the module and build caches live in the workspace,
# where the step's cache saves them. A GOMODCACHE the runner sets is kept.
unset SSH_ASKPASS
export GIT_ASKPASS=/bin/false GIT_TERMINAL_PROMPT=0 SSH_ASKPASS_REQUIRE=never
export GOMODCACHE="${GOMODCACHE:-$PWD/.cache/go-mod}" GOCACHE="$PWD/.cache/go-build" GOFLAGS="${GOFLAGS:-} -modcacherw"
