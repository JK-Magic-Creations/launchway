#!/bin/sh
# Secret scan of the whole Git history (every branch, so every commit that was ever made), with gitleaks.
# What is staged is checked by the optional pre-commit hook (scripts/security/pre-commit).
# quality/gitleaks-baseline.json holds the findings known to be test fixtures and documentation
# examples. A finding beyond it fails; an entry that no longer matches anything also fails, so the
# baseline can only shrink. History rewrites change commit ids: regenerate with
#   scripts/security/gitleaks.sh --update   (refuses to add an entry; only BASELINE_INIT=1 does, once)
# GITLEAKS_SCOPE=head scans only the history of the checked-out commit (what a push publishes, and what
# the hosted checkout holds): findings on other local branches are not judged, and a baseline entry
# whose commit is not an ancestor of HEAD is left alone. `make prepush` uses it.
# GITLEAKS_RUNNER=go runs gitleaks with `go run` at the pinned version, with no container tool: where only Go and
# Git exist, as in the product's own pipeline (the container scan is the default on a developer machine).
# The comparison with the baseline is scripts/security/gitleaksbaseline (Go), not jq.
set -eu
# Nothing here may ask a person for a username, password or passphrase, or read or
# write a developer's own Git configuration (see docs/development/quality-gates.md). A
# workspace owned by another user, as a Runner step finds it, stays usable: safe.directory
# comes from the environment, so the home's own .gitconfig is not needed for it.
unset SSH_ASKPASS
export GIT_ASKPASS=/bin/false GIT_TERMINAL_PROMPT=0 SSH_ASKPASS_REQUIRE=never GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.directory GIT_CONFIG_VALUE_0='*'
. "$(dirname "$0")/lib.sh"
cd "$ROOT"
out="$(mktemp -d)"; chmod 777 "$out"; trap 'rm -rf "$out"' EXIT
scope=--all
[ "${GITLEAKS_SCOPE:-}" != head ] || scope="$(git rev-parse HEAD)"
if [ "$(git rev-parse --is-shallow-repository)" = true ]; then
  echo "gitleaks: this checkout is shallow; the history before it is not scanned" >&2
  # The product's pipeline sets GITLEAKS_REQUIRE_FULL=1: a scan that cannot see the history must not pass.
  [ -z "${GITLEAKS_REQUIRE_FULL:-}" ] || exit 1
fi
flags="--no-banner --redact --config $ROOT/quality/gitleaks.toml --report-format json --exit-code 0"
if [ "${GITLEAKS_RUNNER:-container}" = go ]; then
  # shellcheck disable=SC2086 # flags is a few words
  go run "$GITLEAKS_MODULE" git "$ROOT" --log-opts="$scope" $flags --report-path "$out/found.json" >/dev/null 2>"$out/err" \
    || { cat "$out/err" >&2; exit 2; }
else
  gitdir="$(git rev-parse --path-format=absolute --git-common-dir)"
  $CONTAINER run --rm --security-opt label=disable -v "$gitdir:/gitdir:ro" -v "$out:/out" \
    -v "$ROOT/quality/gitleaks.toml:/gitleaks.toml:ro" "$GITLEAKS_IMAGE" git /gitdir --log-opts="$scope" \
    --no-banner --redact --config /gitleaks.toml --report-format json --report-path /out/found.json --exit-code 0 >/dev/null 2>"$out/err" \
    || { cat "$out/err" >&2; exit 2; }
fi
tool="go run ./scripts/security/gitleaksbaseline"
if [ "${1:-}" = "--update" ]; then
  # shellcheck disable=SC2086 # the optional flag is one word
  $tool update ${BASELINE_INIT:+-init} "$out/found.json" quality/gitleaks-baseline.json
  exit $?
fi
# The commits of the baseline that this checkout holds (for a scan of the checked-out history alone: and that are in
# it); the Go program judges an entry that matches nothing only for these.
: > "$out/held"
for c in $(sed -n 's/.*"Commit": *"\([0-9a-f]*\)".*/\1/p' quality/gitleaks-baseline.json | sort -u); do
  git cat-file -e "$c^{commit}" 2>/dev/null || continue
  if [ "${GITLEAKS_SCOPE:-}" = head ]; then git merge-base --is-ancestor "$c" HEAD 2>/dev/null || continue; fi
  echo "$c" >> "$out/held"
done
$tool check -held "$out/held" "$out/found.json" quality/gitleaks-baseline.json
