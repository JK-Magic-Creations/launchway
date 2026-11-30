#!/bin/sh
# The OpenSSF Scorecard of the PUBLIC repository (https://github.com/ossf/scorecard). Not a gate:
# the score depends on settings outside the code (branch protection, review) and on GitHub's
# view of the repository. Needs a GitHub token for the API (GITHUB_AUTH_TOKEN, or `gh auth login`).
# Only the public repository is sent to the tool.
set -eu
# Nothing here may ask a person for a username, password or passphrase, or read or
# write a developer's own Git configuration (see docs/development/quality-gates.md). A
# workspace owned by another user, as a Runner step finds it, stays usable: safe.directory
# comes from the environment, so the home's own .gitconfig is not needed for it.
unset SSH_ASKPASS
export GIT_ASKPASS=/bin/false GIT_TERMINAL_PROMPT=0 SSH_ASKPASS_REQUIRE=never GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.directory GIT_CONFIG_VALUE_0='*'
. "$(dirname "$0")/lib.sh"
REPO="${SCORECARD_REPO:-github.com/JK-Magic-Creations/launchway}"
token="${GITHUB_AUTH_TOKEN:-$(gh auth token 2>/dev/null || true)}"
[ -n "$token" ] || { echo "scorecard: set GITHUB_AUTH_TOKEN or sign in with gh" >&2; exit 2; }
GITHUB_AUTH_TOKEN="$token" go run "$SCORECARD" --repo="$REPO" --show-details "$@"
