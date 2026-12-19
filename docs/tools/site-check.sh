#!/bin/sh
# The documentation site's own check, run by `make docs`: install the pinned packages from docs/package-lock.json (no install
# scripts), run `npm run check`, and always remove the install afterward, whether the check passed or failed. The exit code is the
# check's. An install left in the tree would be read by every gate that reads the whole tree, which is on purpose: so none stays.
set -eu
cd "$(dirname "$0")/.."
rm -rf node_modules
trap 'rm -rf node_modules' EXIT
trap 'exit 130' INT TERM HUP
npm ci --ignore-scripts --no-audit --no-fund
npm run check
