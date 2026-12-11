#!/bin/sh
# Spelling in every Markdown file under a directory (default: the repository), with misspell.
# Any finding fails.
set -eu
dir="${1:-$(cd "$(dirname "$0")/../.." && pwd)}"
cd "$dir"
files=$(find . \( -name .git -o -name .cache -o -name bin -o -name node_modules \) -prune -o -name '*.md' -print | sort)
[ -n "$files" ] || { echo "spell: no Markdown files found" >&2; exit 1; }
# shellcheck disable=SC2086 # file names hold no spaces
exec misspell -error $files
