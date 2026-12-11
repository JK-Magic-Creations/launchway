#!/bin/sh
# The generated query code is what the queries generate: `sqlc diff` in a directory (default: the repository) fails
# when a committed generated file differs from what sqlc would write now, is missing, or has no query behind it.
# A directory with no sqlc.yaml is refused, so the gate cannot pass by seeing nothing.
set -eu
dir="${1:-$(cd "$(dirname "$0")/../.." && pwd)}"
cd "$dir"
[ -f sqlc.yaml ] || { echo "generated: no sqlc.yaml in $dir" >&2; exit 1; }
exec sqlc diff
