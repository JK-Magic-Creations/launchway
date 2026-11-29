#!/bin/sh
# Known vulnerabilities in every dependency Launchway locks: Go modules (go.mod), the web UI's npm
# lock file and the documentation site's npm lock file, from OSV.dev (Google's open vulnerability
# database, which aggregates GitHub advisories, the Go and npm databases and more) with osv-scanner.
# Policy: any finding fails. An exception goes in osv-scanner.toml with a reason and an expiry date
# (ignoreUntil); an expired exception stops applying. npm audit runs too, because the registry's
# own advisories sometimes arrive first: high and critical fail for the shipped web UI.
#
#   scripts/security/osv.sh [lockfiles|npm]
#
# With no argument both parts run. The product's pipeline runs them apart, each in the image that has its tools
# (`lockfiles` needs only Go; `npm` needs only Node).
set -eu
# Nothing here may ask a person for a username, password or passphrase, or read or
# write a developer's own Git configuration (see docs/development/quality-gates.md). A
# workspace owned by another user, as a Runner step finds it, stays usable: safe.directory
# comes from the environment, so the home's own .gitconfig is not needed for it.
unset SSH_ASKPASS
export GIT_ASKPASS=/bin/false GIT_TERMINAL_PROMPT=0 SSH_ASKPASS_REQUIRE=never GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.directory GIT_CONFIG_VALUE_0='*'
. "$(dirname "$0")/lib.sh"
cd "$ROOT"
part="${1:-all}"
if [ "$part" = all ] || [ "$part" = lockfiles ]; then
echo "== osv-scanner"
go run "$OSV_SCANNER" scan source --config osv-scanner.toml --lockfile go.mod --lockfile web/package-lock.json --lockfile docs/package-lock.json --lockfile requirements.txt:scripts/ci/db-contract/alembic-1.14.1.txt --lockfile requirements.txt:scripts/ci/db-contract/alembic-1.20.1.txt
fi
if [ "$part" = all ] || [ "$part" = npm ]; then
echo "== npm audit, web UI (fails on high and above; the UI ships to browsers)"
(cd web && npm audit --package-lock-only --audit-level=high)
echo "== npm audit, documentation tools (build-time only; fails on high and above)"
(cd docs && npm audit --package-lock-only --audit-level=high)
fi
