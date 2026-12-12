#!/bin/sh
# Puts the imports of the generated query code in the order the repository's formatter wants: sqlc writes every import that is not of
# the standard library in one group, and `goimports -local` wants the repository's own packages (a column type of kernel/crypt) in a group of
# their own. The code is otherwise exactly what sqlc wrote. `make generate` runs this after sqlc, and the generated gate runs it on its
# own copy before it compares, so what is committed is what sqlc writes, formatted, and nothing else.
#   format-generated.sh [DIR]   the repository (default: this one); every `out:` directory of its sqlc.yaml is formatted
set -eu
dir="${1:-$(cd "$(dirname "$0")/../.." && pwd)}"
cd "$dir"
[ -f sqlc.yaml ] || { echo "format-generated: no sqlc.yaml in $dir" >&2; exit 1; }
# A tree with no go.mod (a test fixture) has no module of its own, so its imports are only sorted.
if ! module=$(go list -m 2>/dev/null); then module=""; fi
format() {
	if [ -n "$module" ]; then goimports -local "$module" -w "$1"; else goimports -w "$1"; fi
}
outs=$(sed -n 's/^[[:space:]]*out:[[:space:]]*//p' sqlc.yaml | tr -d "\"'")
[ -n "$outs" ] || { echo "format-generated: sqlc.yaml names no output directory" >&2; exit 1; }
for out in $outs; do
	[ -d "$out" ] || { echo "format-generated: the output directory $out does not exist" >&2; exit 1; }
	find "$out" -type f -name '*.go' | while read -r file; do format "$file"; done
done
