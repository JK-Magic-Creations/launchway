#!/bin/sh
# golangci-lint over the Go code in a directory (default: the repository), with the repository's
# one configuration, named on the command line so no other file is discovered. There is no way to name another
# one and no baseline: any finding fails.
#
# One narrow exception: the duplicate-code linter (dupl) is not held against a file that is on the generated-files
# list of quality/rules.json (the list `make generated` verifies), matched by exact path. Generated code repeats itself
# by construction. Every other linter still judges those files, and dupl still judges every other file.
set -eu
root="$(cd "$(dirname "$0")/../.." && pwd)"
dir="${1:-$root}"
cd "$dir"
rules="quality/rules.json"
# Every package of the module except the installed npm packages of the documentation site and the web application,
# which may hold Go files of their own that are not this repository's code. Only these two directories are left out.
module="$(go list -m)"
packages="$(go list ./... | grep -v -e "^$module/docs/node_modules/" -e "^$module/web/node_modules/" | sed "s#^$module#.#")"
[ -n "$packages" ] || { echo "lint: no Go package found" >&2; exit 1; }
set --
while IFS= read -r package; do set -- "$@" "$package"; done <<EOF
$packages
EOF
if [ ! -f "$rules" ]; then
	exec golangci-lint run --config "$root/.golangci.yml" "$@"
fi
command -v lintfilter >/dev/null 2>&1 || { echo "lint: lintfilter (the gate tool built by make tools) is needed to read the generated-files list of $rules" >&2; exit 1; }
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
status=0
golangci-lint run --config "$root/.golangci.yml" --path-mode=abs --show-stats=false --output.text.path=/dev/null --output.json.path="$work/issues.json" "$@" || status=$?
# 1 means findings; anything else (a failure to run, a timeout) is final.
if [ "$status" -ne 0 ] && [ "$status" -ne 1 ]; then
	exit "$status"
fi
[ -s "$work/issues.json" ] || { echo "lint: golangci-lint wrote no report" >&2; exit 1; }
# Every finding is kept, except the duplicate-code finding on a file of the list; the status is lintfilter's.
lintfilter "$rules" "$work/issues.json" "$(pwd -P)"
