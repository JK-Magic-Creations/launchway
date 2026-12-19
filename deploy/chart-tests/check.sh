#!/bin/sh
# The chart's checks, offline: helm lint, a render of every values file in ci/ against the committed render the Go tests read
# (cmd/server/testdata/chart), and a refusal of every values file in refused/ by the schema and, with the schema skipped, by the
# templates. Needs helm; run it from anywhere. `check.sh update` rewrites the committed renders and chart.sha256, the hash of every
# file of deploy/chart that the Go test recomputes (so a change to the chart that was not rendered again fails `make check`).
# The values files and this script are beside the chart, not in it: `helm package` ships the chart alone.
# Contacts no cluster: helm lint, helm template and diff only.
set -eu

here=$(cd "$(dirname "$0")" && pwd)
chart=$here/../chart
golden=$here/../../cmd/server/testdata/chart
mode=${1:-check}
helm version --short >/dev/null 2>&1 || { echo "check.sh: helm is not installed" >&2; exit 2; }
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failed=0
mkdir -p "$golden"

render() { # name, chart directory, values file
	helm template lw "$2" --namespace launchway -f "$3" >"$work/$1.yaml"
}

for values in "$here"/ci/*.yaml; do
	name=$(basename "$values" .yaml)
	helm lint "$chart" --strict -f "$values" >"$work/lint.txt" 2>&1 || { cat "$work/lint.txt"; echo "FAIL lint $name"; failed=1; }
	render "$name" "$chart" "$values"
done
helm lint "$chart/charts/station" --strict -f "$here/station-ci/standalone.yaml" >"$work/lint.txt" 2>&1 || { cat "$work/lint.txt"; echo "FAIL lint station"; failed=1; }
render station-standalone "$chart/charts/station" "$here/station-ci/standalone.yaml"

# The hash of the chart: the sha256 of every file's sha256 line, in byte order of the paths (cmd/server/chart_test.go computes the same).
(cd "$chart" && find . -type f | LC_ALL=C sort | while read -r f; do sha256sum "$f"; done | sha256sum | cut -d' ' -f1) >"$work/chart.sha256"

for out in "$work"/*.yaml "$work/chart.sha256"; do
	name=$(basename "$out")
	[ "$name" = lint.txt ] && continue
	if [ "$mode" = update ]; then
		cp "$out" "$golden/$name"
	elif ! cmp -s "$out" "$golden/$name"; then
		echo "FAIL the committed render $name differs from the chart: run deploy/chart-tests/check.sh update"
		failed=1
	fi
done

for refused in "$here"/refused/*.yaml; do
	name=$(basename "$refused" .yaml)
	schema=$(sed -n '1s/^# schema: //p' "$refused")
	template=$(sed -n '2s/^# template: //p' "$refused")
	if helm template lw "$chart" --namespace launchway -f "$here/ci/minimal.yaml" -f "$refused" >"$work/out.txt" 2>&1; then
		echo "FAIL $name rendered: it must be refused"
		failed=1
	elif [ "$schema" != - ] && ! grep -qF -- "$schema" "$work/out.txt"; then
		echo "FAIL $name was refused, but not by the schema as '$schema':"
		cat "$work/out.txt"
		failed=1
	fi
	if [ "$template" != - ]; then
		if helm template lw "$chart" --namespace launchway -f "$here/ci/minimal.yaml" -f "$refused" --skip-schema-validation >"$work/out.txt" 2>&1; then
			echo "FAIL $name rendered with the schema skipped: the templates must refuse it too"
			failed=1
		elif ! grep -qF -- "$template" "$work/out.txt"; then
			echo "FAIL $name was refused with the schema skipped, but not as '$template':"
			cat "$work/out.txt"
			failed=1
		fi
	fi
done

[ "$failed" = 0 ] && echo "chart checks passed"
exit "$failed"
