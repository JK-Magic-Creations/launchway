#!/bin/sh
# Known vulnerabilities reachable from the Go code in a directory (default: the repository).
# Any finding fails. GOMEMLIMIT keeps the memory of the check down on a loaded machine.
set -eu
dir="${1:-$(cd "$(dirname "$0")/../.." && pwd)}"
cd "$dir"
GOMEMLIMIT=3GiB exec govulncheck ./...
