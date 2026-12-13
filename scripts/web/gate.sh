#!/bin/sh
# Runs one gate of the web application: the program web/gates/NAME.ts, with the pinned Node.js and the packages that
# web/package-lock.json names, both from bin/tools/web (install.sh, which `make tools` runs: it downloads nothing when they are
# in place). The make target web-NAME only calls this script, so a step can run a gate in an image without make.
#   gate.sh NAME
set -eu
name="${1:?usage: gate.sh GATE}"
root="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$root"
[ -f "web/gates/$name.ts" ] || { echo "web gate: there is no program web/gates/$name.ts" >&2; exit 1; }
sh scripts/web/install.sh
PATH="$root/bin/tools/web/node/bin:$PATH"
export PATH
cd web
exec node "gates/$name.ts"
