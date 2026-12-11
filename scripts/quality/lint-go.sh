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
if [ ! -f "$rules" ]; then
	exec golangci-lint run --config "$root/.golangci.yml" ./...
fi
command -v jq >/dev/null 2>&1 || { echo "lint: jq is needed to read the generated-files list of $rules" >&2; exit 1; }
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
jq -e '[.bans[] | select(.kind == "generated") | .targets[]]' "$rules" >"$work/generated.json" ||
	{ echo "lint: $rules holds no generated-files list" >&2; exit 1; }
status=0
golangci-lint run --config "$root/.golangci.yml" --path-mode=abs --show-stats=false --output.text.path=/dev/null --output.json.path="$work/issues.json" ./... || status=$?
# 1 means findings; anything else (a failure to run, a timeout) is final.
if [ "$status" -ne 0 ] && [ "$status" -ne 1 ]; then
	exit "$status"
fi
[ -s "$work/issues.json" ] || { echo "lint: golangci-lint wrote no report" >&2; exit 1; }
here="$(pwd -P)/"
jq -r --arg here "$here" --slurpfile gen "$work/generated.json" '
	.Issues // [] | map(.Pos.Filename |= ltrimstr($here))
	| map(select((.FromLinter == "dupl" and (.Pos.Filename as $f | $gen[0] | index($f))) | not))
	| .[] | "\(.Pos.Filename):\(.Pos.Line):\(.Pos.Column): \(.Text) (\(.FromLinter))"' "$work/issues.json" >"$work/kept.txt"
if [ -s "$work/kept.txt" ]; then
	cat "$work/kept.txt"
	exit 1
fi
