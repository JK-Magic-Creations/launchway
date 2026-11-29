# Sourced by the pipeline's Go steps (`. scripts/ci/go-env.sh`): the module and build caches live in the workspace,
# where the step's cache saves them (the cache key is the lock files and the toolchain, so a changed dependency or Go
# version starts a new one). A GOMODCACHE the runner sets is kept.
export GOMODCACHE="${GOMODCACHE:-$PWD/.cache/go-mod}" GOCACHE="$PWD/.cache/go-build" GOFLAGS="${GOFLAGS:-} -modcacherw"
