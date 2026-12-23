#!/bin/sh
# The chart's checks, offline: helm lint, a render of every values file in ci/ against the committed render the Go tests read
# (cmd/server/testdata/chart), and a refusal of every values file in refused/ by the schema and, with the schema skipped, by the
# templates. Needs helm; run it from anywhere. `check.sh update` rewrites the committed renders and chart.sha256, the hash of every
# file of deploy/chart and deploy/chart-tests that the Go test recomputes (so a change to the chart that was not rendered again fails `make check`).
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
helm lint "$chart/charts/station" --strict -f "$here/station-ci/ca-no-stores.yaml" >"$work/lint.txt" 2>&1 || { cat "$work/lint.txt"; echo "FAIL lint station ca-no-stores"; failed=1; }
render station-ca-no-stores "$chart/charts/station" "$here/station-ci/ca-no-stores.yaml"
helm lint "$chart/charts/station" --strict -f "$here/station-ci/stores-no-join.yaml" >"$work/lint.txt" 2>&1 || { cat "$work/lint.txt"; echo "FAIL lint station stores-no-join"; failed=1; }
render station-stores-no-join "$chart/charts/station" "$here/station-ci/stores-no-join.yaml"

# --step-disk-mib is passed only when it is set, so that a chart upgraded without its image still starts.
if grep -q -- '--step-disk-mib' "$work/station-standalone.yaml"; then
	echo "FAIL the Station chart passes --step-disk-mib when stepDiskMiB is not set"; failed=1
fi
if ! helm template lw "$chart/charts/station" --namespace launchway -f "$here/station-ci/standalone.yaml" --set executor.kubernetes.stepDiskMiB=4096 |
	grep -q -- '"--step-disk-mib=4096"'; then
	echo "FAIL the Station chart does not pass --step-disk-mib when stepDiskMiB is set"; failed=1
fi

# The most a step may ask for is passed only when it is set, for the same reason; 0 for the services is a value of its own.
if grep -q -- '--step-memory-max-mib\|--step-cpus-max\|--services-memory-mib' "$work/station-standalone.yaml"; then
	echo "FAIL the Station chart passes the most a step may ask for when it is not set"; failed=1
fi
helm template lw "$chart/charts/station" --namespace launchway -f "$here/station-ci/standalone.yaml" \
	--set executor.kubernetes.stepMemoryMaxMiB=8192,executor.kubernetes.stepCPUsMax=4,executor.kubernetes.servicesMemoryMiB=0 >"$work/most.txt"
for flag in --step-memory-max-mib=8192 --step-cpus-max=4 --services-memory-mib=0; do
	grep -q -- "\"$flag\"" "$work/most.txt" || { echo "FAIL the Station chart does not pass $flag"; failed=1; }
done

# So are the limits of the test reports.
if grep -q -- '--reports-' "$work/station-standalone.yaml"; then
	echo "FAIL the Station chart passes the limits of the reports when they are not set"; failed=1
fi
helm template lw "$chart/charts/station" --namespace launchway -f "$here/station-ci/standalone.yaml" \
	--set reports.files=100,reports.fileMiB=64,reports.totalMiB=200 >"$work/reports.txt"
for flag in --reports-files=100 --reports-file-mib=64 --reports-total-mib=200; do
	grep -q -- "\"$flag\"" "$work/reports.txt" || { echo "FAIL the Station chart does not pass $flag"; failed=1; }
done

# The hash of the chart and of what tests it (deploy/chart and deploy/chart-tests, the values files, the refused cases and this script
# included): the sha256 of every file's sha256 line, in byte order of the paths (cmd/server/chart_test.go computes the same).
(cd "$here/.." && find chart chart-tests -type f | LC_ALL=C sort | while read -r f; do sha256sum "$f"; done | sha256sum | cut -d' ' -f1) >"$work/chart.sha256"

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

# The namespace check of the Station chart, called with namespaces as lookup would return them (helm template cannot ask a cluster):
# a copy of lookup-chart with the Station chart as a local dependency (no network), whose template says ok or bad for each case.
cp -R "$here/lookup-chart" "$work/lookup-chart"
sed -i "s|STATION_CHART_DIRECTORY|$chart/charts/station|" "$work/lookup-chart/Chart.yaml"
if ! helm dependency update "$work/lookup-chart" >"$work/dep.txt" 2>&1; then
	cat "$work/dep.txt"; echo "FAIL the lookup check chart's dependency"; failed=1
elif ! helm template lk "$work/lookup-chart" --namespace launchway --show-only templates/cases.yaml >"$work/cases.txt" 2>&1; then
	cat "$work/cases.txt"; echo "FAIL the lookup check chart did not render"; failed=1
else
	cases=$(grep -c '^  - ' "$here/lookup-chart/values.yaml") || true
	oks=$(grep -c '^# ok ' "$work/cases.txt") || true
	if grep -q '^# bad ' "$work/cases.txt" || [ "$oks" != "$cases" ]; then
		grep '^# bad ' "$work/cases.txt" || true
		echo "FAIL the namespace check does not give the problems it must (an ok line for each of $cases cases, found $oks)"
		failed=1
	fi
fi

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
