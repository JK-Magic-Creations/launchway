#!/bin/sh
# The chart's checks, offline: helm lint, a render of every values file in ci/ against the committed render the Go tests read
# (cmd/server/testdata/chart), and a refusal of every values file in refused/ by the schema and, with the schema skipped, by the
# templates. Needs helm; run it from anywhere. `check.sh update` rewrites the committed renders.
# Contacts no cluster: helm lint, helm template and diff only.
set -eu

chart=$(cd "$(dirname "$0")" && pwd)
golden=$chart/../../cmd/server/testdata/chart
mode=${1:-check}
helm version --short >/dev/null 2>&1 || { echo "check.sh: helm is not installed" >&2; exit 2; }
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failed=0
mkdir -p "$golden"

render() { # name, chart directory, values files...
	name=$1
	dir=$2
	shift 2
	args=""
	for f in "$@"; do args="$args -f $f"; done
	# shellcheck disable=SC2086
	helm template lw "$dir" --namespace launchway $args >"$work/$name.yaml"
}

for values in "$chart"/ci/*.yaml; do
	name=$(basename "$values" .yaml)
	helm lint "$chart" --strict -f "$values" >"$work/lint.txt" 2>&1 || { cat "$work/lint.txt"; echo "FAIL lint $name"; failed=1; }
	render "$name" "$chart" "$values"
done
helm lint "$chart/charts/station" --strict -f "$chart/charts/station/ci/standalone.yaml" >"$work/lint.txt" 2>&1 || { cat "$work/lint.txt"; echo "FAIL lint station"; failed=1; }
render station-standalone "$chart/charts/station" "$chart/charts/station/ci/standalone.yaml"

for out in "$work"/*.yaml; do
	name=$(basename "$out")
	[ "$name" = lint.txt ] && continue
	if [ "$mode" = update ]; then
		cp "$out" "$golden/$name"
	elif ! cmp -s "$out" "$golden/$name"; then
		echo "FAIL the committed render $name differs from the chart: run deploy/chart/check.sh update"
		failed=1
	fi
done

for refused in "$chart"/refused/*.yaml; do
	name=$(basename "$refused" .yaml)
	schema=$(sed -n '1s/^# schema: //p' "$refused")
	template=$(sed -n '2s/^# template: //p' "$refused")
	if helm template lw "$chart" -f "$chart/ci/minimal.yaml" -f "$refused" >"$work/out.txt" 2>&1; then
		echo "FAIL $name rendered: it must be refused"
		failed=1
	elif [ "$schema" != - ] && ! grep -qF -- "$schema" "$work/out.txt"; then
		echo "FAIL $name was refused, but not by the schema as '$schema':"
		cat "$work/out.txt"
		failed=1
	fi
	if [ "$template" != - ]; then
		if helm template lw "$chart" -f "$chart/ci/minimal.yaml" -f "$refused" --skip-schema-validation >"$work/out.txt" 2>&1; then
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
