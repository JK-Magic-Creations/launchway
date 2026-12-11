#!/bin/sh
# Formatting, vet and module tidiness of the Go code in a directory (default: the repository).
#   go-hygiene.sh fmt [DIR]    gofmt and goimports would change nothing
#   go-hygiene.sh vet [DIR]    go vet reports nothing
#   go-hygiene.sh tidy [DIR]   go mod tidy would change nothing
set -eu
mode="${1:?usage: go-hygiene.sh fmt|vet|tidy [DIR]}"
dir="${2:-$(cd "$(dirname "$0")/../.." && pwd)}"
cd "$dir"
case "$mode" in
fmt)
	module=$(go list -m)
	files=$(find . \( -name .git -o -name .cache -o -name bin -o -name node_modules \) -prune -o -name '*.go' -print)
	[ -n "$files" ] || { echo "go-hygiene: no Go files found in $dir" >&2; exit 1; }
	# shellcheck disable=SC2086 # file names hold no spaces
	bad=$(gofmt -l $files; goimports -local "$module" -l $files)
	if [ -n "$bad" ]; then
		echo "go-hygiene: these files need formatting (run gofmt -w and goimports -w -local $module):" >&2
		echo "$bad" | sort -u >&2
		exit 1
	fi
	;;
vet)
	go vet ./...
	;;
tidy)
	go mod tidy -diff
	;;
*)
	echo "go-hygiene: unknown mode $mode" >&2
	exit 2
	;;
esac
