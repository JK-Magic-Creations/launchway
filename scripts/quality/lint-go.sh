#!/bin/sh
# golangci-lint over the Go code in a directory (default: the repository), with the repository's
# one configuration (or the file named in LINT_CONFIG). There is no baseline: any finding fails.
set -eu
root="$(cd "$(dirname "$0")/../.." && pwd)"
dir="${1:-$root}"
cd "$dir"
exec golangci-lint run --config "${LINT_CONFIG:-$root/.golangci.yml}" ./...
