#!/bin/sh
# Formatting, vet and module tidiness of the Go code in a directory (default: the repository).
#   go-hygiene.sh fmt [DIR]    gofmt and goimports would change nothing
#   go-hygiene.sh vet [DIR]    go vet reports nothing
#   go-hygiene.sh tidy [DIR]   go mod tidy would change nothing
set -eu
mode="${1:?usage: go-hygiene.sh fmt|vet|tidy [DIR]}"
dir="${2:-$(cd "$(dirname "$0")/../.." && pwd)}"
cd "$dir"
gofiles() {
	find . \( -path ./.git -o -path ./.cache -o -path ./bin \) -prune -o -type f -name '*.go' "$@"
}
case "$mode" in
fmt)
	module=$(go list -m)
	count=$(gofiles -print | wc -l)
	[ "$count" -gt 0 ] || { echo "go-hygiene: no Go files found in $dir" >&2; exit 1; }
	bad="$(gofiles -exec gofmt -l {} + ; gofiles -exec goimports -local "$module" -l {} +)"
	if [ -n "$bad" ]; then
		echo "go-hygiene: these files need formatting (run gofmt -w and goimports -w -local $module):" >&2
		echo "$bad" | sort -u >&2
		exit 1
	fi
	;;
vet)
	go vet ./...
	go vet -tags scale ./kernel/records/graph/
	;;
tidy)
	go mod tidy -diff
	;;
*)
	echo "go-hygiene: unknown mode $mode" >&2
	exit 2
	;;
esac
