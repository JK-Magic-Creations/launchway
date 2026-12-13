#!/bin/sh
# Runs one gate of the web application: the program web/gates/NAME.ts, with the pinned Node.js and the packages that
# web/package-lock.json names.
#   gate.sh NAME
# Node.js is the one on PATH when it is exactly the pinned version; otherwise the pinned download in bin/ (install-node.sh).
# The packages are installed with `npm ci --ignore-scripts` into bin/web, which no gate reads as source, and web/node_modules
# is a link to them. npm checks every package against the integrity hash the lock file records, and no package runs a script.
# They are installed again when package.json, the lock file or the Node.js version changes.
set -eu
name="${1:?usage: gate.sh GATE}"
root="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$root"
[ -f "web/gates/$name.ts" ] || { echo "web gate: there is no program web/gates/$name.ts" >&2; exit 1; }

want=v26.15.0
found="$(command -v node >/dev/null 2>&1 && node --version)" || found=none
if [ "$found" != "$want" ]; then
	nodedir="$root/bin/node-$want"
	[ -x "$nodedir/bin/node" ] || sh scripts/web/install-node.sh "$nodedir"
	PATH="$nodedir/bin:$PATH"
	export PATH
fi
[ "$(node --version)" = "$want" ] || { echo "web gate: Node.js $want is required, found $(node --version)" >&2; exit 1; }

deps="$root/bin/web"
key="$(cat web/package.json web/package-lock.json | sha256sum | cut -c1-16)-$want"
if [ ! -f "$deps/key" ] || [ "$(cat "$deps/key")" != "$key" ] || [ ! -L web/node_modules ]; then
	rm -rf "$deps" web/node_modules
	mkdir -p "$deps"
	cp web/package.json web/package-lock.json "$deps/"
	(cd "$deps" && npm ci --ignore-scripts --no-audit --no-fund --loglevel=error)
	ln -s ../bin/web/node_modules web/node_modules
	echo "$key" >"$deps/key"
fi

cd web
exec node "gates/$name.ts"
