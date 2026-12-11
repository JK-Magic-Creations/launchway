#!/bin/sh
# Lints every shell script with shellcheck: with no arguments, every file under scripts/ and every *.sh
# in the repository; otherwise the files named. Any finding fails, and so does finding no script.
set -eu
root="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$root"
if [ "$#" -gt 0 ]; then
	exec shellcheck -x -S style "$@"
fi
scripts() {
	find . \( -name .git -o -name .cache -o -name bin -o -name node_modules \) -prune -o \
		-type f \( -path './scripts/*' -o -name '*.sh' \) "$@"
}
count=$(scripts -print | wc -l)
[ "$count" -gt 0 ] || { echo "lint-shell: no scripts found" >&2; exit 1; }
scripts -exec shellcheck -x -S style {} +
