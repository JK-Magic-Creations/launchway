#!/bin/sh
# The gate files may only get stricter than they are on main. This compares the working tree with the
# merge base of HEAD and main (origin/main when it exists, else main; nothing can change which), and fails
# on any loosening. The judge is built from the BASE revision, in a directory of its own, so a change cannot
# weaken the code that judges it. Only the change that introduces the judge, when the base has none, is not
# compared, and it says so.
set -eu
root="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$root"
ref=""
for candidate in refs/remotes/origin/main refs/heads/main; do
	if git rev-parse --verify --quiet "$candidate^{commit}" >/dev/null; then
		ref="$candidate"
		break
	fi
done
if [ -z "$ref" ]; then
	echo "protect: neither origin/main nor main exists, so there is nothing to compare with" >&2
	exit 1
fi
base="$(git merge-base HEAD "$ref")"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir "$work/base"
git archive "$base" | tar -x -C "$work/base"
if [ ! -d "$work/base/tools/protect" ]; then
	# Only the change that introduces the judge gets here: there is no judge to hold it to, so nothing is compared.
	echo "protect: the base revision has no judge, so this change, which introduces it, is not compared" >&2
	exit 0
fi
(cd "$work/base" && go build -o "$work/judge" ./tools/protect)
"$work/judge" "$work/base" "$root"
