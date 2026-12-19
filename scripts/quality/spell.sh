#!/bin/sh
# Spelling in every Markdown file under a directory (default: the repository), with misspell.
# Any finding fails, and so does finding no Markdown file.
set -eu
dir="${1:-$(cd "$(dirname "$0")/../.." && pwd)}"
cd "$dir"
markdown() {
	find . \( -path ./.git -o -path ./.cache -o -path ./bin -o -path ./docs/node_modules -o -path ./web/node_modules \) -prune -o -type f -name '*.md' "$@"
}
count=$(markdown -print | wc -l)
[ "$count" -gt 0 ] || { echo "spell: no Markdown files found" >&2; exit 1; }
markdown -exec misspell -error {} +
