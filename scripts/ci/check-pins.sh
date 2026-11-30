#!/bin/sh
# Fails when the product's own pipeline can change without a commit: a container image that a new upstream push
# could replace, or a tool that installs "whatever is newest". A tag moves; a digest does not.
#
#   - every `image:` of .launchway/pipeline.yaml (and .launchway/pipelines/*.yaml, and `defaults`) names a digest
#     (`name:tag@sha256:...`; the tag is for people, the digest is what runs);
#   - every *_IMAGE of scripts/security/lib.sh does too, and a scanner image the pipeline names is the very same
#     reference as there (one pin, not two);
#   - `go run`, `go install` and `npx` in the pipeline files name an exact version (`@v1.2.3`, never `@latest`
#     or none).
#
# Run it with `make check-pins`; the pipeline runs it in step `check-pins`.
set -eu
# Nothing here may ask a person for a username, password or passphrase, or read or
# write a developer's own Git configuration (see docs/development/quality-gates.md). A
# workspace owned by another user, as a Runner step finds it, stays usable: safe.directory
# comes from the environment, so the home's own .gitconfig is not needed for it.
unset SSH_ASKPASS
export GIT_ASKPASS=/bin/false GIT_TERMINAL_PROMPT=0 SSH_ASKPASS_REQUIRE=never GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.directory GIT_CONFIG_VALUE_0='*'
cd "$(dirname "$0")/../.."
fail=0
bad() { echo "check-pins: $1" >&2; fail=1; }
files=".launchway/pipeline.yaml"
# shellcheck disable=SC2012
[ ! -d .launchway/pipelines ] || files="$files $(ls .launchway/pipelines/*.y*ml 2>/dev/null | tr '\n' ' ')"
digest='@sha256:[0-9a-f]{64}$'

for f in $files; do
	# Lines of the shape `    image: REF` (a step's or the defaults'); a comment after the value is not part of it.
	grep -nE '^[[:space:]]+image:[[:space:]]+[^[:space:]{]' "$f" | while IFS= read -r line; do
		n=${line%%:*}
		ref=$(printf '%s' "${line#*:}" | sed 's/^[[:space:]]*image:[[:space:]]*//; s/[[:space:]]*#.*$//; s/^"//; s/"$//')
		printf '%s' "$ref" | grep -qE "$digest" || echo "$f:$n: image $ref is not pinned by digest" >&2
	done > "${TMPDIR:-/tmp}/check-pins.$$" 2>&1 || true
	if [ -s "${TMPDIR:-/tmp}/check-pins.$$" ]; then cat "${TMPDIR:-/tmp}/check-pins.$$" >&2; fail=1; fi
	rm -f "${TMPDIR:-/tmp}/check-pins.$$"
	# A tool that fetches its newest version when it runs: a Go module run or installed with no exact version, or npx
	# told to install what it does not find.
	if grep -nE '(go (run|install) +[a-z][a-z0-9.-]+\.[a-z]+/[^ ]*|npx +(-y|--yes)\b.*)' "$f" | grep -v '^[0-9]*:[[:space:]]*#' | grep -vE '@v[0-9]+\.[0-9]+\.[0-9]+'; then
		bad "$f: a tool above is not pinned to an exact version"
	fi
done

# The scanners' images of scripts/security/lib.sh.
grep -E "^[A-Z_]*IMAGE='" scripts/security/lib.sh | while IFS= read -r l; do
	printf '%s' "$l" | grep -qE "@sha256:[0-9a-f]{64}'" || echo "scripts/security/lib.sh: ${l%%=*} is not pinned by digest" >&2
done 2> "${TMPDIR:-/tmp}/check-pins.$$" || true
if [ -s "${TMPDIR:-/tmp}/check-pins.$$" ]; then cat "${TMPDIR:-/tmp}/check-pins.$$" >&2; fail=1; fi
rm -f "${TMPDIR:-/tmp}/check-pins.$$"

# A scanner image the pipeline names is the one of lib.sh, character for character.
for f in $files; do
	for repo in ghcr.io/gitleaks/gitleaks ghcr.io/aquasecurity/trivy ghcr.io/hadolint/hadolint; do
		# shellcheck disable=SC2013 # a reference holds no space
		for ref in $(grep -oE "$repo:[^[:space:]\"']+" "$f" | sort -u); do
			grep -qF "'$ref'" scripts/security/lib.sh || bad "$f: $ref is not the reference scripts/security/lib.sh pins"
		done
	done
done

[ "$fail" = 0 ] && echo "check-pins: every image is named by digest and every tool by version"
exit "$fail"
