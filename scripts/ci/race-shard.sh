#!/bin/sh
# One group of the pipeline's race-detector step: the tests of one group of packages under `go test -race -short`, the same
# groups, flags and per-package limit as the hosted workflow's `race` job (.github/workflows/ci.yml), through the same script
# (scripts/ci/race-group.sh).
#
#   scripts/ci/race-shard.sh GROUP-SHARD-SHARDS     (api-1-8 runs what the hosted job calls api:1/8)
#
# The results go to reports/go-test.json as go test -json; the step still fails when a test fails (the exit status is kept).
# TIMEOUT (default 25m, as on the hosted job) is go test's per-package limit.
set -eu
cd "$(dirname "$0")/../.."
name=${1:?usage: race-shard.sh GROUP-SHARD-SHARDS}
spec=$(printf '%s\n' "$name" | sed -n 's|^\([a-z]*\)-\([0-9][0-9]*\)-\([0-9][0-9]*\)$|\1:\2/\3|p')
[ -n "$spec" ] || { echo "race-shard: '$name' is not GROUP-SHARD-SHARDS" >&2; exit 2; }
# The step is repeated by for_each, so the runner sets LAUNCHWAY_EACH_GROUP for it; the tests must not see it (see test-shard.sh).
unset LAUNCHWAY_EACH_GROUP
mkdir -p reports
status=0
MODE=race TIMEOUT="${TIMEOUT:-25m}" sh scripts/ci/race-group.sh "$spec" -json > reports/go-test.json || status=$?
sh scripts/ci/go-test-summary.sh reports/go-test.json
exit $status
