#!/usr/bin/env bash
# Removes what control/up.sh added (and nothing else).
# Nothing here may ask a person for a username, password or passphrase, or read or
# write a developer's own Git configuration (see docs/development/quality-gates.md). A
# workspace owned by another user, as a Runner step finds it, stays usable: safe.directory
# comes from the environment, so the home's own .gitconfig is not needed for it.
unset SSH_ASKPASS
export GIT_ASKPASS=/bin/false GIT_TERMINAL_PROMPT=0 SSH_ASKPASS_REQUIRE=never GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.directory GIT_CONFIG_VALUE_0='*'
source "$(dirname "$0")/../lib.sh"
parse_context "$@"
require_kind_context
CTL_DIR=$(cd "$(dirname "$0")" && pwd)
K delete --ignore-not-found validatingadmissionpolicybinding lw-ctl-deployer-rollouts >/dev/null
K delete --ignore-not-found validatingadmissionpolicy lw-ctl-deployer-rollouts >/dev/null
K delete --ignore-not-found -f "$CTL_DIR/cluster.yaml" >/dev/null
log "control test objects removed"
