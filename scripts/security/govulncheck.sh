#!/bin/sh
# Known vulnerabilities in the Go code, with govulncheck (the Go team's tool, backed by the Go
# vulnerability database). Policy:
#   - a vulnerability the code can REACH (a call path from our code to the vulnerable function)
#     fails the build, in the source and in the built binary;
#   - one in a package we import or a module we require but never call is advisory: it is printed,
#     and the dependency is updated at the next routine bump (it cannot be exploited through us
#     today, but a later change could start calling it).
set -eu
# Nothing here may ask a person for a username, password or passphrase, or read or
# write a developer's own Git configuration (see docs/development/quality-gates.md). A
# workspace owned by another user, as a Runner step finds it, stays usable: safe.directory
# comes from the environment, so the home's own .gitconfig is not needed for it.
unset SSH_ASKPASS
export GIT_ASKPASS=/bin/false GIT_TERMINAL_PROMPT=0 SSH_ASKPASS_REQUIRE=never GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.directory GIT_CONFIG_VALUE_0='*'
. "$(dirname "$0")/lib.sh"
cd "$ROOT"
GOVULNCHECK='golang.org/x/vuln/cmd/govulncheck@v1.10.0'
echo "== source (fails on reachable findings)"
go run "$GOVULNCHECK" ./...
echo "== advisory: imported or required but not called"
go run "$GOVULNCHECK" -format json ./... | jq -r 'select(.finding != null) | select(.finding.trace[0].function == null) | "  \(.finding.osv) in \(.finding.trace[0].module) \(.finding.trace[0].version) (fixed in \(.finding.fixed_version // "no fix yet"))"' | sort -u
if [ -x bin/launchway ]; then
  echo "== built binary (what ships)"
  go run "$GOVULNCHECK" -mode=binary bin/launchway
fi
