#!/bin/sh
# The Go toolchain every gate runs with is the exact release go.mod names, never whatever Go the host has.
#   toolchain.sh [print [DIR]]   prints the name for GOTOOLCHAIN (go1.27.5)
#   toolchain.sh check [DIR]     fails, with the reason, unless that toolchain is the one that runs
# The Makefile, scripts/ci/go-env.sh and the judge all take the name from here, so it is derived in one place.
set -eu
mode="${1:-print}"
dir="${2:-.}"
version="$(awk '$1 == "go" { print $2; exit }' "$dir/go.mod")"
if [ -z "$version" ]; then
	echo "toolchain: $dir/go.mod has no go line" >&2
	exit 1
fi
case "$version" in
*.*.*) ;;
*)
	echo "toolchain: go.mod names go $version; it must name an exact release (go X.Y.Z)" >&2
	exit 1
	;;
esac
want="go$version"
case "$mode" in
print) echo "$want" ;;
check)
	if ! got="$(GOTOOLCHAIN="$want" go env GOVERSION 2>&1)" || [ "$got" != "$want" ]; then
		cat >&2 <<MSG
toolchain: cannot run $want, which go.mod requires (got: $got).
The toolchain is fetched once, with network access, into the module cache (GOMODCACHE, as golang.org/toolchain@...):
run 'GOTOOLCHAIN=$want go version' or 'go mod download' where the network is open. A run with no network, such as the judge's
sandbox, uses that copy of the module cache, which the judge fills before it closes the network.
MSG
		exit 1
	fi
	;;
*)
	echo "usage: toolchain.sh [print|check] [DIR]" >&2
	exit 2
	;;
esac
