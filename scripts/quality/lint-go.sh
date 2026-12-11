#!/bin/sh
# golangci-lint over the Go code in a directory (default: the repository), with the repository's
# one configuration, named on the command line so no other file is discovered. There is no way to name another
# one and no baseline: any finding fails.
set -eu
root="$(cd "$(dirname "$0")/../.." && pwd)"
dir="${1:-$root}"
cd "$dir"
exec golangci-lint run --config "$root/.golangci.yml" ./...
