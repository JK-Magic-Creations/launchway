#!/bin/sh
# The generated query code is what the queries generate: `sqlc diff` in a directory (default: the repository) fails
# when a committed generated file differs from what sqlc would write now, is missing, or has no query behind it.
# A directory with no sqlc.yaml is refused, so the gate cannot pass by seeing nothing.
set -eu
here="$(cd "$(dirname "$0")" && pwd)"
dir="${1:-$(cd "$here/../.." && pwd)}"
cd "$dir"
[ -f sqlc.yaml ] || { echo "generated: no sqlc.yaml in $dir" >&2; exit 1; }
# sqlc runs a program for a configuration that names a plugin (a process, or WebAssembly), and a gate must not start what the
# configuration chooses: no such key is accepted.
if grep -nE '^[[:space:]]*(-[[:space:]]+)?(plugins|process|wasm|codegen)[[:space:]]*:|engine:[[:space:]]*["'"'"']?plugin' sqlc.yaml >&2; then
	echo "generated: sqlc.yaml names a plugin (plugins, process, wasm or codegen); a gate does not run what the configuration chooses" >&2
	exit 1
fi
# The committed code is what sqlc writes with its imports ordered by scripts/quality/format-generated.sh. Generate into a copy of the tree,
# format it the same way, and compare the output directories; a file that is stale, hand-edited, missing or without a query behind it differs.
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
tar --exclude=./.git --exclude=./.worktrees --exclude=./bin --exclude=./.cache -cf - . | tar -xf - -C "$work"
outs=$(sed -n 's/^[[:space:]]*out:[[:space:]]*//p' sqlc.yaml | tr -d "\"'")
for out in $outs; do find "$work/$out" -type f -name "*.go" -delete; done
(cd "$work" && sqlc generate)
sh "$here/format-generated.sh" "$work"
status=0
for out in $outs; do
	diff -r "$out" "$work/$out" || status=1
done
[ "$status" -eq 0 ] || { echo "generated: the committed query code differs from what sqlc writes (run make generate)" >&2; exit 1; }
