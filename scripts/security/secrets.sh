#!/bin/sh
# Secrets anywhere in the whole Git history of a repository (default: this one), with gitleaks and
# its built-in rules, read from quality/gitleaks.toml (which only extends the defaults). No other configuration,
# ignore file, baseline or "gitleaks:allow" comment is honoured, and there is no list of known findings: any finding fails.
# A shallow clone fails too, because a scan that cannot see the history must not pass.
set -eu
dir="${1:-$(cd "$(dirname "$0")/../.." && pwd)}"
root="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$dir"
if [ "$(git rev-parse --is-shallow-repository)" = true ]; then
	echo "secrets: this checkout is shallow; fetch the full history" >&2
	exit 1
fi
# gitleaks also reads an ignore file or a baseline found in the repository it scans; none may exist.
silencers="$(find . -name .git -prune -o -name '.gitleaks*' -print)"
if [ -n "$silencers" ]; then
	echo "secrets: these files could silence the scan, and no such file is allowed:" >&2
	echo "$silencers" >&2
	exit 1
fi
exec gitleaks git "$dir" --config "$root/quality/gitleaks.toml" --gitleaks-ignore-path "$root/quality" --ignore-gitleaks-allow --no-banner --redact --exit-code 1 --log-opts="--all"
