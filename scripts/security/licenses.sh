#!/bin/sh
# Every third-party module compiled into the code in a directory (default: the repository) must carry
# one of the permitted licences, which quality/rules.json lists. The module itself is not checked.
set -eu
root="$(cd "$(dirname "$0")/../.." && pwd)"
dir="${1:-$root}"
allowed="$(sed -n 's/^ *"licenses": *\[\(.*\)\],\{0,1\} *$/\1/p' "$root/quality/rules.json" | tr -d '" ')"
if [ -z "$allowed" ]; then
	echo "licenses: quality/rules.json lists no permitted licences" >&2
	exit 1
fi
cd "$dir"
exec go-licenses check ./... --allowed_licenses="$allowed" --ignore "$(go list -m)"
