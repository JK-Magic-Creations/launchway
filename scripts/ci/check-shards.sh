#!/bin/sh
# Proves that the shards of the pipeline's Go test step (scripts/ci/test-shards.txt) together run every package and
# every test there is, each once. Fails, naming what is wrong, when:
#   - the shards the pipeline lists (the `shard: [...]` line of each step that repeats over them) are not those of test-shards.txt;
#   - a package from `go list ./...` is in no shard, or in the shards of two groups;
#   - a test of a package split by test name (api, engine, storage) is in no shard, or in two.
# It builds the test binary of the three split packages to list their tests (cached with the rest of the Go build).
# Run it with `make check-shards`; the pipeline runs it in step `check-shards`.
set -eu
export LC_ALL=C
cd "$(dirname "$0")/../.."
pipeline=.launchway/pipeline.yaml
work=$(mktemp -d "${TMPDIR:-/tmp}/check-shards.XXXXXX")
trap 'rm -rf "$work"' EXIT
fail=0
bad() { echo "check-shards: $1" >&2; fail=1; }

grep -v -e '^#' -e '^$' scripts/ci/test-shards.txt | awk '{ print $1 " " $2 }' > "$work/shards"
[ -s "$work/shards" ] || { echo "check-shards: scripts/ci/test-shards.txt lists no shard" >&2; exit 2; }

# 1. The pipeline and the file name the same shards: in every step that repeats over them (the `test` step today; a later step
# that runs the same shards in another mode is checked the same way).
listed=$(grep -E '^[[:space:]]+shard: *\[' "$pipeline" || true)
[ "$(printf '%s\n' "$listed" | grep -c .)" -ge 1 ] || { echo "check-shards: no 'shard: [...]' line in $pipeline" >&2; exit 2; }
awk '{ print $1 }' "$work/shards" | sort > "$work/in-file"
n=0
printf '%s\n' "$listed" | while IFS= read -r line; do
	n=$((n + 1))
	printf '%s\n' "$line" | sed 's/.*\[\(.*\)\].*/\1/' | tr ',' '\n' | tr -d ' "' | sort > "$work/in-pipeline-$n"
done
for f in "$work"/in-pipeline-*; do
	if ! diff "$f" "$work/in-file" > "$work/diff"; then
		bad "a shard list in the pipeline and scripts/ci/test-shards.txt differ (< pipeline, > file):"
		sed 's/^/  /' "$work/diff" >&2
	fi
done

# 2. Every shard, as race-group.sh would run it (MODE=plain: the same flags the pipeline uses).
: > "$work/pkgs"
: > "$work/tests"
while read -r name spec; do
	group=${spec%%:*}
	MODE=plain DRY_RUN=list sh scripts/ci/race-group.sh "$spec" > "$work/out" 2>/dev/null || { bad "shard $name ($spec) did not resolve"; continue; }
	sed -n 's/^pkg //p' "$work/out" | sed "s|\$| $group|" >> "$work/pkgs"
	sed -n 's/^test //p' "$work/out" | sed "s|^|$group |" >> "$work/tests"
done < "$work/shards"

# 3. Packages: all of `go list ./...`, each in one group.
go list ./... | sort > "$work/every"
awk '{ print $1 }' "$work/pkgs" | sort -u > "$work/covered"
missing=$(comm -23 "$work/every" "$work/covered")
[ -z "$missing" ] || { bad "packages in no shard:"; printf '%s\n' "$missing" | sed 's/^/  /' >&2; }
extra=$(comm -13 "$work/every" "$work/covered")
[ -z "$extra" ] || { bad "shards name packages that do not exist:"; printf '%s\n' "$extra" | sed 's/^/  /' >&2; }
twice=$(sort -u "$work/pkgs" | awk '{ n[$1]++ } n[$1] > 1 { print $1 }' | sort -u)
[ -z "$twice" ] || { bad "packages in the shards of two groups:"; printf '%s\n' "$twice" | sed 's/^/  /' >&2; }

# 4. Tests of the packages split by name: the union of the shards is all of them, with no test twice.
for group in api engine storage; do
	pkg=$(sed -n "s/^\\(.*\\) $group\$/\\1/p" "$work/pkgs" | sort -u)
	[ "$(printf '%s\n' "$pkg" | grep -c .)" = 1 ] || { bad "group $group does not name exactly one package"; continue; }
	go test -list '.' "$pkg" > "$work/list-$group" 2> "$work/err-$group" || { bad "go test -list failed for $pkg:"; cat "$work/err-$group" "$work/list-$group" >&2; continue; }
	grep -E '^(Test|Fuzz|Example)' "$work/list-$group" | LC_ALL=C sort > "$work/all-$group"
	sed -n "s/^$group //p" "$work/tests" | LC_ALL=C sort > "$work/got-$group"
	dup=$(uniq -d "$work/got-$group")
	[ -z "$dup" ] || { bad "tests in two shards of $group:"; printf '%s\n' "$dup" | sed 's/^/  /' >&2; }
	sort -u "$work/got-$group" > "$work/u-$group"
	lost=$(LC_ALL=C comm -23 "$work/all-$group" "$work/u-$group")
	[ -z "$lost" ] || { bad "tests of $pkg in no shard:"; printf '%s\n' "$lost" | sed 's/^/  /' >&2; }
	echo "check-shards: $group: $(wc -l < "$work/all-$group" | tr -d ' ') tests in $(awk -v g="$group" '$2 ~ "^" g ":" { n++ } END { print n + 0 }' "$work/shards") shards"
done

echo "check-shards: $(wc -l < "$work/every" | tr -d ' ') packages, $(wc -l < "$work/shards" | tr -d ' ') shards"
[ "$fail" = 0 ] && echo "check-shards: every package and every test is in exactly one shard"
exit "$fail"
