#!/bin/sh
# Checks the SQLite quarantine list (quality/sqlite-quarantine.json) and that it only shrank since the branch left main: the
# copy of the list at the merge base is written to .cache/quarantine-base.json and handed to scripts/quality/quarantine,
# which refuses a new entry, an entry that went from passing to failing, a failing count that rose and a cause that was added.
#
# QUARANTINE_BASE names the revision to compare with (default: the merge base with main, origin/main or launchway/main,
# whichever exists first; on main itself, its parent). A revision that has no list yet is the commit that introduces it: nothing
# to compare with.
#
# QUARANTINE_REQUIRE_BASE=1 is what the product's pipeline and the hosted workflow set: there, a base that cannot be found is a
# FAILURE, never a skip, so the check cannot be passed by a checkout that lacks the history. The script first tries to get
# it (git fetch of main, and of the history when the clone is shallow); if that fails too, fetch main by hand
# (git fetch origin main; with actions/checkout, fetch-depth: 0) or name a revision with QUARANTINE_BASE. Without the variable (a
# laptop with no main, a source archive) the comparison is skipped and said so.
set -eu
cd "$(dirname "$0")/../.."
# Git here never asks anyone for anything, and reads a checkout owned by another user (a pipeline workspace).
export GIT_ASKPASS=/bin/false GIT_TERMINAL_PROMPT=0 SSH_ASKPASS_REQUIRE=never GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.directory GIT_CONFIG_VALUE_0='*'
list=quality/sqlite-quarantine.json
require=${QUARANTINE_REQUIRE_BASE:-}
rev=${QUARANTINE_BASE:-}
have_git() { command -v git >/dev/null 2>&1 && git rev-parse --git-dir >/dev/null 2>&1; }
find_rev() {
	for ref in main origin/main launchway/main; do
		if git rev-parse --verify -q "$ref^{commit}" >/dev/null 2>&1; then
			mb=$(git merge-base HEAD "$ref" 2>/dev/null || true)
			if [ -n "$mb" ]; then
				if [ "$mb" = "$(git rev-parse HEAD)" ] && git rev-parse --verify -q "HEAD^" >/dev/null 2>&1; then
					mb=$(git rev-parse HEAD^)
				fi
				printf '%s' "$mb"
				return 0
			fi
		fi
	done
	return 1
}
if [ -z "$rev" ] && have_git; then
	rev=$(find_rev || true)
	if [ -z "$rev" ] && [ -n "$require" ]; then
		# No prompts, no waiting: a clone with no credentials here simply fails and the message below says what to do.
		git fetch --no-tags --quiet origin main 2>/dev/null || true
		if [ "$(git rev-parse --is-shallow-repository 2>/dev/null)" = true ]; then
			git fetch --no-tags --quiet --unshallow origin 2>/dev/null || true
		fi
		rev=$(find_rev || true)
	fi
fi
base=
if [ -n "$rev" ] && have_git && git cat-file -e "$rev^{commit}" 2>/dev/null; then
	if git cat-file -e "$rev:$list" 2>/dev/null; then
		mkdir -p .cache
		base="$PWD/.cache/quarantine-base.json"
		git show "$rev:$list" > "$base"
		echo "quarantine: comparing the list with its copy at $(printf %.12s "$rev")"
	else
		echo "quarantine: $(printf %.12s "$rev") has no list yet: this is the change that introduces it, nothing to compare with"
	fi
elif [ -n "$require" ]; then
	echo "quarantine: cannot find the revision to compare the list with (looked for main, origin/main and launchway/main, and tried to fetch it)." >&2
	echo "quarantine: fetch it (git fetch origin main; with actions/checkout set fetch-depth: 0), or name a revision with QUARANTINE_BASE." >&2
	exit 1
else
	echo "quarantine: no earlier copy of the list to compare with (revision '${rev:-none}'); only the checks that need none run"
fi
# The list of packages whose walled test databases carry row-level security only grows: its copy at the same revision. A
# revision that has none (the change that introduces it) has nothing to compare with.
rlsbase=
if [ -n "$base" ] && git cat-file -e "$rev:quality/rls-packages.json" 2>/dev/null; then
	rlsbase="$PWD/.cache/rls-packages-base.json"
	git show "$rev:quality/rls-packages.json" > "$rlsbase"
fi
LAUNCHWAY_RLS_BASE=$rlsbase LAUNCHWAY_QUARANTINE_BASE=$base go run ./scripts/quality/quarantine check
