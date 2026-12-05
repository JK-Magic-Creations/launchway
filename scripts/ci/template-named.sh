#!/bin/sh
# The tests of the wall check that run in template mode although their package is still on the quarantine list
# (quality/sqlite-quarantine.json): `make test-template` and the pipeline's test-postgres-template step both end with this script, so
# the two run the same thing. internal/engine is quarantined for other tests; these (internal/engine/wall_check_test.go: opening
# checks the wall and never builds it) must pass there, every one, and none may be skipped. When the package leaves the list its
# whole run covers them and this script goes. docs/development/sqlite-quarantine.md
# Needs LAUNCHWAY_TEST_POSTGRES (a throwaway server) and LAUNCHWAY_TEST_DB=template in the environment.
set -eu
cd "$(dirname "$0")/../.."
file=internal/engine/wall_check_test.go
names=$(sed -n 's/^func \(Test[A-Za-z0-9_]*\)(t \*testing\.T).*/\1/p' "$file")
[ -n "$names" ] || { echo "template-named: no test found in $file" >&2; exit 1; }
pattern="^($(echo "$names" | paste -sd'|'))\$"
out=$(mktemp)
trap 'rm -f "$out"' EXIT
status=0
LAUNCHWAY_TEST_DB=template go test -count=1 -v -timeout 15m ./internal/engine/ -run "$pattern" > "$out" 2>&1 || status=$?
grep -E '^(--- |ok|FAIL|panic)' "$out" || true
for n in $names; do
	grep -q "^--- PASS: $n " "$out" || { echo "template-named: $n did not pass (failed, skipped or did not run)" >&2; status=1; }
done
exit $status
