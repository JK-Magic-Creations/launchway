#!/bin/sh
# Every third-party module compiled into the code in a directory (default: the repository) must carry
# one of the permitted licences. The module itself is not checked against the list.
set -eu
dir="${1:-$(cd "$(dirname "$0")/../.." && pwd)}"
allowed="${ALLOWED_LICENSES:-Apache-2.0,BSD-2-Clause,BSD-3-Clause,MIT,ISC,MPL-2.0,Unlicense,0BSD}"
cd "$dir"
exec go-licenses check ./... --allowed_licenses="$allowed" --ignore "$(go list -m)"
