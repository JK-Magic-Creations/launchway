#!/bin/sh
# shellcheck over every shell script: with no arguments, every file under scripts/ and every *.sh
# in the repository; otherwise the files named.
set -eu
root="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$root"
if [ "$#" -eq 0 ]; then
	set -- $(find . \( -name .git -o -name .cache -o -name bin -o -name node_modules \) -prune -o -type f \( -path './scripts/*' -o -name '*.sh' \) -print | sort)
fi
[ "$#" -gt 0 ] || { echo "lint-shell: no scripts found" >&2; exit 1; }
exec shellcheck -x -S style "$@"
