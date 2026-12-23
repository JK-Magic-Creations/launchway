#!/bin/sh
# The tests of the packages a branch can affect, against its base, with the race detector and the coverage floor: what a
# feature branch runs before it is given in. The joined release runs everything (make check).
#   test-affected.sh BASE SHARDS TIMEOUT
set -eu
base=$1 shards=$2 timeout=$3
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
trap 'exit 1' HUP INT TERM
fork=$(git merge-base "$base" HEAD)
git diff --name-only --no-renames "$fork" >"$work/changed"
git ls-files --others --exclude-standard >>"$work/changed"
go list -json ./... >"$work/packages"
affected "$work/changed" <"$work/packages" >"$work/names"
sharded=""
: >"$work/rest"
while read -r name; do
	case $name in
	*/tools/archtest | */tools/migcheck | */tools/judge/e2e) ;; # the arch and judge-e2e gates run these
	*/cmd/server) sharded=./cmd/server ;;
	*) echo "$name" >>"$work/rest" ;;
	esac
done <"$work/names"
status=0
: >"$work/report"
if [ -s "$work/rest" ]; then
	xargs go test -timeout "$timeout" -count=1 -race -cover <"$work/rest" >"$work/report" 2>&1 || status=1
fi
if [ -n "$sharded" ]; then
	sh scripts/ci/shard-test.sh "$sharded" "$shards" "$timeout" scripts/ci/shard-times-server.txt >>"$work/report" 2>&1 || status=1
fi
cat "$work/report"
if [ "$status" = 0 ] && [ -s "$work/report" ]; then covercheck quality/rules.json <"$work/report" || status=1; fi
exit $status
