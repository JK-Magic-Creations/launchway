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
# go-licenses finds the standard library by the GOROOT it was built with and `go list` by the one the go command reports; when
# they are spelled differently (a symlinked install, or a toolchain fetched into the module cache) every standard-library
# package looks like it has no module. Naming one GOROOT for both makes them agree.
GOROOT="$(go env GOROOT)"
export GOROOT
exec go-licenses check ./... --allowed_licenses="$allowed" --ignore "$(go list -m)"
