#!/bin/sh
# One shard of the pipeline's Go test step: no race detector and no -short, every test with its limits, as the whole
# suite ran when it was one step. The shard's name is a line of scripts/ci/test-shards.txt.
#
#   scripts/ci/test-shard.sh NAME
#
# The results go to reports/go-test.json as go test -json; the step still fails when a test fails (the exit status is
# kept, not lost in a pipe). The log gets one line per package, and for each failure its name and the last lines of its
# output (scripts/ci/go-test-summary.sh); every test, with its whole output, is in the Tests tab.
# TIMEOUT (default 28m) is go test's per-package limit. The api package alone ran about 18 minutes on 2 CPUs before it
# was split, and 28 minutes leaves room for a loaded node.
set -eu
cd "$(dirname "$0")/../.."
name=${1:?usage: test-shard.sh NAME}
spec=$(awk -v n="$name" '$1 == n { print $2 }' scripts/ci/test-shards.txt)
[ -n "$spec" ] || { echo "test-shard: no shard named '$name' in scripts/ci/test-shards.txt" >&2; exit 2; }
# The step is repeated by for_each, so the runner sets LAUNCHWAY_EACH_SHARD for it. The tests must not see it: the
# starter scripts that internal/starters runs read every LAUNCHWAY_EACH_* variable to name their report and Python
# environment directories (scripts/common.sh), and with one set they look for .venv-<shard> where the tests made
# .venv. The old single test step had none. Nothing the tests run takes the shard from the environment.
unset LAUNCHWAY_EACH_SHARD
mkdir -p reports
status=0
MODE=plain TIMEOUT="${TIMEOUT:-28m}" sh scripts/ci/race-group.sh "$spec" -json > reports/go-test.json || status=$?
sh scripts/ci/go-test-summary.sh reports/go-test.json
exit $status
