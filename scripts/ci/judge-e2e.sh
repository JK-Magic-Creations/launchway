#!/bin/sh
# The judge, end to end, on a fresh clone of this repository: the working tree becomes the base (`main`) of the
# clone, and the real scripts/ci/judge.sh judges two changes against it.
#   a change to the README, which no gate protects: the judge must pass it (exit 0);
#   a change to a protected page of the documentation: the judge must ask for the owner (exit 3).
# A judge that fails every change, because the gates of the base cannot run, fails here first. It costs two judge
# runs (about a minute each with a warm cache), which is why it is a gate of its own that the pipeline runs as a
# step beside the others.
#
# The judge's own run of `make check` does not run this gate again (the judge sets LAUNCHWAY_JUDGE): it is the test
# of the judge, and the judge does not test itself in a loop.
set -eu
if [ -n "${LAUNCHWAY_JUDGE-}" ]; then
	echo "judge-e2e: inside the judge, whose own run is the test; nothing to do"
	exit 0
fi
root="$(cd "$(dirname "$0")/../.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT HUP INT TERM
clone="$work/repo"
git clone -q --no-hardlinks "$root" "$clone"
# The working tree, committed or not, is the base: the clone gets every file Git would track, as it is on disk.
(cd "$root" && git ls-files -z -c -o --exclude-standard) | (cd "$root" && tar --null --ignore-failed-read -T - -cf -) | tar -xf - -C "$clone"
cd "$clone"
git="git -c user.name=judge-e2e -c user.email=judge-e2e@example.invalid"
$git checkout -q -B main
$git add -A
$git commit -q --allow-empty -m "base"

# expect_status NAME FILE TEXT WANT: commits a change on a branch from main, runs the judge, and compares the status.
expect_status() {
	name="$1" file="$2" text="$3" want="$4"
	$git checkout -q main
	$git checkout -q -B "change-$name"
	printf '%s\n' "$text" >>"$file"
	$git add -A
	$git commit -q -m "change"
	status=0
	sh scripts/ci/judge.sh refs/heads/main >"$work/$name.log" 2>&1 || status=$?
	if [ "$status" -ne "$want" ]; then
		echo "judge-e2e: $name: the judge exited $status, not $want; the end of its output:" >&2
		tail -n 60 "$work/$name.log" >&2
		exit 1
	fi
	echo "judge-e2e: $name: exit $status, as expected"
}
expect_status readme README.md "A line in the README." 0
expect_status protected docs/gates.md "A line in a protected page." 3
