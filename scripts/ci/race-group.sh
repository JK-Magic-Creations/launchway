#!/bin/sh
# Runs one group of the Go packages under the race detector, the way the hosted CI matrix does
# (.github/workflows/ci.yml, job `race`), with -short: the tests that are long end-to-end runs or
# scale tests skip themselves, and the full non-race run (`go test ./...`, as the project's pipeline
# runs it) is where they run.
#
#   scripts/ci/race-group.sh GROUP[:SHARD/SHARDS] [extra go test flags]
#
# Groups (disjoint; together every package except internal/forge/storagespike, which starts the test
# binary again as each Git hook, seconds per start when race-instrumented, and is raced for no
# benefit: the non-race run covers it):
#   api      internal/api            (its tests, split by name into SHARDS shards: shard i takes
#                                     every SHARDS-th test of the sorted list)
#   engine   internal/engine         (same)
#   storage  internal/forge/storage  (its tests, split by name like api)
#   forge    the other packages under internal/forge/
#   rest     every other package     (split by package: shard i takes every SHARDS-th package)
#   cmd      cmd/launchway           (only for MODE=race: its tests, split by name like api; in MODE=plain it is in rest)
#   source   internal/source        (only for MODE=plain)
#   spike    internal/forge/storagespike (not raced: see above; the project's own pipeline runs it, MODE=plain)
# MODE=race (default) runs `go test -race -short`; MODE=plain runs `go test` as the pipeline does (no race
# detector, no -short), for the PostgreSQL job, where a package's tests are too many for one job.
# WEIGHTS names how long the slow tests take, to deal the tests of a split package out evenly: scripts/ci/race-weights.txt
# (seconds, under the race detector) for MODE=race, scripts/ci/test-weights.txt (tenths of a second) for MODE=plain. DRY_RUN=1 prints what would run (DRY_RUN=list: the packages and tests, whole). TIMEOUT (default 20m) is go test's per-package timeout.
set -eu
spec=${1:?usage: race-group.sh GROUP[:SHARD/SHARDS] [go test flags]}
shift
group=${spec%%:*}
shard=1
shards=1
case $spec in
*:*/*)
	rest=${spec#*:}
	shard=${rest%/*}
	shards=${rest#*/}
	;;
esac
case $shard$shards in
*[!0-9]* | '') echo "race-group: bad shard in '$spec'" >&2; exit 2 ;;
esac
[ "$shard" -ge 1 ] && [ "$shard" -le "$shards" ] || { echo "race-group: shard $shard of $shards is out of range" >&2; exit 2; }
timeout=${TIMEOUT:-20m}
mode=${MODE:-race}
case $mode in
race)
	flags='-race -short'
	weights=${WEIGHTS:-$(dirname "$0")/race-weights.txt}
	default_weight=3
	;;
plain)
	flags=''
	weights=${WEIGHTS:-$(dirname "$0")/test-weights.txt}
	default_weight=1
	;;
*) echo "race-group: MODE is race or plain, not '$mode'" >&2; exit 2 ;;
esac

every=$(go list ./...)
all=$(printf '%s\n' "$every" | grep -v '/internal/forge/storagespike$')
case $group in
api) pkgs=$(printf '%s\n' "$all" | grep '/internal/api$') ;;
engine) pkgs=$(printf '%s\n' "$all" | grep '/internal/engine$') ;;
storage) pkgs=$(printf '%s\n' "$all" | grep '/internal/forge/storage$') ;;
source) pkgs=$(printf '%s\n' "$all" | grep '/internal/source$') ;;
spike) pkgs=$(printf '%s\n' "$every" | grep '/internal/forge/storagespike$') ;;
forge) pkgs=$(printf '%s\n' "$all" | grep '/internal/forge/' | grep -v '/internal/forge/storage$') ;;
cmd)
	[ "$mode" = race ] || { echo "race-group: the group cmd is for MODE=race (MODE=plain has cmd/launchway in rest)" >&2; exit 2; }
	pkgs=$(printf '%s\n' "$all" | grep '/cmd/launchway$')
	;;
rest)
	pkgs=$(printf '%s\n' "$all" | grep -v -e '/internal/api$' -e '/internal/engine$' -e '/internal/forge/')
	# Under the race detector cmd/launchway takes longer than any other package, so it is a group of its own.
	[ "$mode" != race ] || pkgs=$(printf '%s\n' "$pkgs" | grep -v '/cmd/launchway$')
	;;
*)
	echo "race-group: unknown group '$group' (api, engine, storage, source, cmd, forge, spike or rest)" >&2
	exit 2
	;;
esac

run=
case $group in
api | engine | storage | source | cmd)
	# Split one package's tests by name. -list needs the package built, which the run needs anyway.
	# shellcheck disable=SC2086 # flags is a few words
	all_names=$(go test $flags -list '.' "$pkgs" | grep -E '^(Test|Fuzz|Example)' | LC_ALL=C sort)
	if [ -r "$weights" ]; then
		# The tests differ by a factor of a hundred or more in time (the slowest take minutes), so the tests are dealt out by
		# weight, heaviest first, each to the shard with the least load so far (see $weights); a test that is not listed
		# weighs $default_weight. Without the file this is the same as dealing them out in turn.
		names=$(printf '%s\n' "$all_names" | awk -v g="$group" -v wf="$weights" -v dw="$default_weight" 'BEGIN { while ((getline l < wf) > 0) { if (l ~ /^#/ || l == "") continue; split(l, a, " "); if (a[1] == g) w[a[2]] = a[3] } }
			{ printf "%d %s\n", ($1 in w) ? w[$1] : dw, $1 }' | LC_ALL=C sort -k1,1nr -k2,2 | awk -v s="$shard" -v n="$shards" 'BEGIN { for (i = 0; i < n; i++) load[i] = 0 }
			{ b = 0; for (i = 1; i < n; i++) if (load[i] < load[b]) b = i; load[b] += $1; if (b == s - 1) print $2 }' | LC_ALL=C sort)
	else
		names=$(printf '%s\n' "$all_names" | awk -v s="$shard" -v n="$shards" '(NR - 1) % n == s - 1')
	fi
	[ -n "$names" ] || { echo "race-group: no test in shard $spec" >&2; exit 2; }
	run="^($(printf '%s\n' "$names" | paste -sd'|' -))\$"
	echo "race-group: $spec: $(printf '%s\n' "$names" | wc -l | tr -d ' ') tests of $pkgs" >&2
	;;
*)
	pkgs=$(printf '%s\n' "$pkgs" | awk -v s="$shard" -v n="$shards" '(NR - 1) % n == s - 1')
	[ -n "$pkgs" ] || { echo "race-group: no package in $spec" >&2; exit 2; }
	echo "race-group: $spec: $(printf '%s\n' "$pkgs" | wc -l | tr -d ' ') packages" >&2
	;;
esac
echo "race-group: go test $flags -timeout $timeout" >&2
# DRY_RUN=list prints every package, and for a group split by test name every test of the shard, one per line
# ("pkg PATH", "test NAME"): scripts/ci/check-shards.sh compares them with everything there is.
if [ "${DRY_RUN:-}" = list ]; then
	printf '%s\n' "$pkgs" | sed 's/^/pkg /'
	[ -z "$run" ] || printf '%s\n' "$names" | sed 's/^/test /'
	exit 0
fi
[ -z "${DRY_RUN:-}" ] || { printf '%s\n' "$pkgs"; [ -z "$run" ] || printf 'run %s\n' "$run" | cut -c1-200; exit 0; }
if [ -n "$run" ]; then
	# shellcheck disable=SC2086 # flags is a few words; one package path per line, no spaces
	exec go test $flags -count=1 -timeout "$timeout" -run "$run" "$@" $pkgs
fi
# shellcheck disable=SC2086
exec go test $flags -count=1 -timeout "$timeout" "$@" $pkgs
