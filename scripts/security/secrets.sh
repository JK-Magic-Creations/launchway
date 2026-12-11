#!/bin/sh
# Secrets anywhere in the whole Git history of a repository (default: this one), with gitleaks and
# its built-in rules. There is no configuration file and no list of known findings: any finding fails.
# A shallow clone fails too, because a scan that cannot see the history must not pass.
set -eu
dir="${1:-$(cd "$(dirname "$0")/../.." && pwd)}"
cd "$dir"
if [ "$(git rev-parse --is-shallow-repository)" = true ]; then
	echo "secrets: this checkout is shallow; fetch the full history" >&2
	exit 1
fi
exec gitleaks git "$dir" --no-banner --redact --exit-code 1 --log-opts="--all"
