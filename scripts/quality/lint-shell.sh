#!/bin/sh
# Lints every shell script with shellcheck: with no arguments, every file under scripts/ and every *.sh
# in the repository; otherwise the files named. Any finding fails, and so does finding no script.
set -eu
root="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$root"
if [ "$#" -gt 0 ]; then
	exec shellcheck --norc -x -S style "$@"
fi
scripts() {
	find . \( -path ./.git -o -path ./.cache -o -path ./bin -o -path ./docs/node_modules -o -path ./web/node_modules \) -prune -o \
		-type f \( -path './scripts/*' -o -name '*.sh' \) "$@"
}
count=$(scripts -print | wc -l)
[ "$count" -gt 0 ] || { echo "lint-shell: no scripts found" >&2; exit 1; }
scripts -exec shellcheck --norc -x -S style {} +
