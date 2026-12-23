#!/bin/sh
# Runs the tests of one package as go test -race -cover does, split into shards that run side by side: one test binary, built
# once, in several processes, each with a part of the tests. A test makes its own database, ports and folders, so the processes
# share nothing but the database server. shardtest judges the run: every test the binary lists ran in exactly one shard, every
# shard ended well, and the coverage is that of the shards joined.
#   shard-test.sh PACKAGE SHARDS TIMEOUT TIMES_FILE
set -eu
package=$1 shards=$2 timeout=$3 times=$4
root=$(pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
trap 'exit 1' HUP INT TERM
dir=$(go list -f '{{.Dir}}' "$package")
import=$(go list -f '{{.ImportPath}}' "$package")
started=$(date +%s)
# go test vets what it builds; go test -c does not.
go vet "$package"
go test -c -race -cover -covermode=atomic -o "$work/pkg.test" "$package"
# A binary built for coverage warns when it has nowhere to write it; the list run writes none anyone reads.
(cd "$dir" && GOCOVERDIR="$work" "$work/pkg.test" -test.list .) >"$work/list"
shardtest plan "$work" "$shards" "$root/$times"
for plan in "$work"/shard-*.run; do
	id=${plan##*/shard-}
	id=${id%.run}
	(
		cd "$dir"
		status=0
		"$work/pkg.test" -test.paniconexit0 -test.v -test.timeout="$timeout" -test.run="$(cat "$plan")" \
			-test.coverprofile="$work/cover-$id" >"$work/log-$id" 2>&1 || status=$?
		echo "$status" >"$work/status-$id"
	) &
done
wait
status=0
shardtest judge "$work" "$import" "$(($(date +%s) - started))" || status=$?
mkdir -p "$root/bin"
if [ -f "$work/times" ]; then cp "$work/times" "$root/bin/shard-times-${package##*/}.txt"; fi
exit $status
