#!/bin/sh
# Installs what the web gates run with into bin/tools/web, where `make tools` keeps every pinned tool:
#   node/          the pinned Node.js (install-node.sh: an HTTPS download whose SHA-256 is checked before it is unpacked)
#   node_modules/  the packages of web/package-lock.json, by `npm ci --ignore-scripts`: npm checks every package against the
#                  integrity hash the lock file records, and no package runs a script
# and links web/node_modules to the packages. It downloads only what is missing or changed (the key is the pinned Node.js, the
# machine's architecture and the hash of web/package.json and the lock file), so with both in place it needs no network.
# Before anything is installed from a lock file, the gate web-dependencies judges it (exact versions, the registry, the hashes,
# the licenses); a lock it refuses installs nothing.
set -eu
root="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$root"
dir="$root/bin/tools/web"
version="$(sed -n 's/^version=//p' scripts/web/install-node.sh)"
if [ ! -x "$dir/node/bin/node" ] || [ "$("$dir/node/bin/node" --version)" != "$version" ]; then
	sh scripts/web/install-node.sh "$dir/node"
fi
PATH="$dir/node/bin:$PATH" npm_config_update_notifier=false
export PATH npm_config_update_notifier
key="$(cat web/package.json web/package-lock.json | sha256sum | cut -c1-16)-$version-$(uname -m)"
if [ ! -f "$dir/key" ] || [ "$(cat "$dir/key")" != "$key" ]; then
	(cd web && node gates/dependencies.ts) || { echo "install: web/package-lock.json is refused: nothing is installed from it" >&2; exit 1; }
	rm -rf "$dir/packages" "$dir/node_modules" "$dir/key"
	mkdir -p "$dir/packages"
	cp web/package.json web/package-lock.json "$dir/packages/"
	cache="$(mktemp -d)"
	(cd "$dir/packages" && npm ci --ignore-scripts --no-audit --no-fund --loglevel=error --cache "$cache" --registry=https://registry.npmjs.org/)
	rm -rf "$cache"
	mv "$dir/packages/node_modules" "$dir/node_modules"
	rm -rf "$dir/packages"
	echo "$key" >"$dir/key"
fi
if [ "$(readlink web/node_modules 2>/dev/null)" != ../bin/tools/web/node_modules ]; then
	rm -rf web/node_modules
	ln -s ../bin/tools/web/node_modules web/node_modules
fi
