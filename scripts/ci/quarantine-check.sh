#!/bin/sh
# Checks the SQLite quarantine list (quality/sqlite-quarantine.json) and that it only shrank since the branch left main:
# the copy of the list at the merge base is written to .cache/quarantine-base.json and handed to scripts/quality/quarantine.
# QUARANTINE_BASE names the revision to compare with (default: the merge base with main, origin/main or launchway/main,
# whichever exists first). Where there is no Git history or no such revision (a shallow clone, a source archive), the
# comparison with the base is skipped, and said so; the checks that need no history (the list names real packages, no package
# off it bypasses PostgreSQL, archtest's TestSQLiteQuarantineOnlyShrinks on made-up bases) still run.
set -eu
cd "$(dirname "$0")/../.."
list=quality/sqlite-quarantine.json
rev=${QUARANTINE_BASE:-}
if [ -z "$rev" ] && command -v git >/dev/null 2>&1 && git rev-parse --git-dir >/dev/null 2>&1; then
	for ref in main origin/main launchway/main; do
		if git rev-parse --verify -q "$ref^{commit}" >/dev/null 2>&1; then
			rev=$(git merge-base HEAD "$ref" 2>/dev/null || true)
			[ -n "$rev" ] && break
		fi
	done
fi
base=
if [ -n "$rev" ] && git cat-file -e "$rev:$list" 2>/dev/null; then
	mkdir -p .cache
	base="$PWD/.cache/quarantine-base.json"
	git show "$rev:$list" > "$base"
	echo "quarantine: comparing the list with its copy at $(printf %.12s "$rev")"
else
	echo "quarantine: no earlier copy of the list to compare with (revision '${rev:-none}'); only the checks that need none run"
fi
LAUNCHWAY_QUARANTINE_BASE=$base go run ./scripts/quality/quarantine check
LAUNCHWAY_QUARANTINE_BASE=$base go test -count=1 -run 'TestSQLiteQuarantine|TestQuarantine' ./internal/archtest/
