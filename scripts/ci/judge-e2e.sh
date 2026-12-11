#!/bin/sh
# The judge, end to end, on a fresh clone of this repository: the working tree becomes the base (`main`) of the
# clone, and the real scripts/ci/judge.sh judges two changes against it.
#   a change to the README, which no gate protects: the judge must pass it (exit 0);
#   a change to a protected page of the documentation: the judge must ask for the owner (exit 3).
# A judge that fails every change, because the gates of the base cannot run, fails here first. It costs two judge
# runs (a README change needs one verdict run, a protected change a verdict run and the change's own gates, so about
# three runs of the gates in all), which is why it is a gate of its own that the pipeline runs as a step beside the
# others. A local `make check` sets JUDGE_E2E_WHEN=changed and runs it only when a protected path differs from the
# merge base with main, as judge.sh --protected-changed says; if that cannot be decided it runs. Called directly, as
# the pipeline does, it always runs.
#
# The judge's own run of `make check` does not run this gate again (the judge sets LAUNCHWAY_JUDGE): it is the test
# of the judge, and the judge does not test itself in a loop.
set -eu
if [ -n "${LAUNCHWAY_JUDGE-}" ]; then
	echo "judge-e2e: skipped, inside the judge, whose own run is the test"
	[ -z "${GATE_RESULT_FILE-}" ] || echo skipped >"$GATE_RESULT_FILE"
	exit 0
fi
root="$(cd "$(dirname "$0")/../.." && pwd)"
if [ "${JUDGE_E2E_WHEN-}" = changed ]; then
	decision="$(cd "$root" && sh scripts/ci/judge.sh --protected-changed refs/heads/main 2>/dev/null)" || decision=run
	if [ "$decision" = unchanged ]; then
		echo "judge-e2e: skipped, no protected path changed (the pipeline always runs it)"
		[ -z "${GATE_RESULT_FILE-}" ] || echo skipped >"$GATE_RESULT_FILE"
		exit 0
	fi
fi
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
	began="$(date +%s)"
	sh scripts/ci/judge.sh refs/heads/main >"$work/$name.log" 2>&1 || status=$?
	if [ "$status" -ne "$want" ]; then
		echo "judge-e2e: $name: the judge exited $status, not $want; the end of its output:" >&2
		tail -n 60 "$work/$name.log" >&2
		exit 1
	fi
	echo "judge-e2e: $name: exit $status, as expected ($(($(date +%s) - began))s)"
}
expect_status readme README.md "A line in the README." 0
expect_status protected docs/gates.md "A line in a protected page." 3
