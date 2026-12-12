#!/bin/sh
# The generated query code is what the queries generate: `sqlc diff` in a directory (default: the repository) fails
# when a committed generated file differs from what sqlc would write now, is missing, or has no query behind it.
# A directory with no sqlc.yaml is refused, so the gate cannot pass by seeing nothing.
set -eu
dir="${1:-$(cd "$(dirname "$0")/../.." && pwd)}"
cd "$dir"
[ -f sqlc.yaml ] || { echo "generated: no sqlc.yaml in $dir" >&2; exit 1; }
# sqlc runs a program for a configuration that names a plugin (a process, or WebAssembly), and a gate must not start what the
# configuration chooses: no such key is accepted.
if grep -nE '^[[:space:]]*(-[[:space:]]+)?(plugins|process|wasm|codegen)[[:space:]]*:|engine:[[:space:]]*["'"'"']?plugin' sqlc.yaml >&2; then
	echo "generated: sqlc.yaml names a plugin (plugins, process, wasm or codegen); a gate does not run what the configuration chooses" >&2
	exit 1
fi
exec sqlc diff
