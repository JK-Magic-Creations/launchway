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
# The scenarios run side by side, each in a clone of its own, at most JUDGE_E2E_JOBS at a time (2 where each judge run
# can start a PostgreSQL server of its own; 1 where the runs would share one server, as in a pipeline step). All of them
# run whatever fails; their output is shown in a fixed order when the last has ended, and one failure fails the script.
# The README scenario, which must pass every gate, runs against the full base. The others need only the judge's own
# machinery and run against a lite base: two gates (fmt and test), and a test gate with one small package.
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
trap 'rm -rf "$work"' EXIT
# A background job ignores an interrupt, so a signal to this script is passed to every process of its group.
trap 'trap "" HUP INT TERM; kill -TERM 0; wait; exit 1' HUP INT TERM
base="$work/base"
git clone -q --no-hardlinks "$root" "$base"
# The working tree, committed or not, is the base: the clone gets every file Git would track, as it is on disk.
(cd "$root" && git ls-files -z -c -o --exclude-standard) | (cd "$root" && tar --null --ignore-failed-read -T - -cf -) | tar -xf - -C "$base"
git="git -c user.name=judge-e2e -c user.email=judge-e2e@example.invalid"
cd "$base"
$git checkout -q -B main
$git add -A
$git commit -q --allow-empty -m "base"
# The lite base: the same tree with a two-gate list and one small test package. The fixture repository of the tests of
# this script (JUDGE_E2E_SCENARIOS=basic, below) is small already.
lite="$work/lite"
git clone -q --no-hardlinks "$base" "$lite"
if [ "${JUDGE_E2E_SCENARIOS:-all}" != basic ]; then
	cd "$lite"
	sed -i 's/^GATES := .*/GATES := fmt test/; s|^TEST_PACKAGES = .*|TEST_PACKAGES = ./kernel/clock|' Makefile
	if ! grep -qxF 'GATES := fmt test' Makefile || ! grep -qxF 'TEST_PACKAGES = ./kernel/clock' Makefile; then
		echo "judge-e2e: the lite base could not be made: the Makefile has no GATES or TEST_PACKAGES line of the known form" >&2
		exit 1
	fi
	$git commit -q -am "lite base"
fi

# start_change NAME FROM: a clone of the base FROM (base or lite) with a branch for one scenario, which runs in it.
start_change() {
	git clone -q --no-hardlinks "$work/$2" "$work/repo-$1"
	cd "$work/repo-$1"
	$git checkout -q -B "change-$1"
}
# expect_status NAME WANT [TEXT...]: commits what the scenario changed, runs the judge, compares the status, and checks
# that every TEXT is in what the judge printed.
expect_status() {
	name="$1" want="$2"
	shift 2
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
	for text in "$@"; do
		if ! grep -qF -- "$text" "$work/$name.log"; then
			echo "judge-e2e: $name: what the judge printed lacks: $text; the end of its output:" >&2
			tail -n 80 "$work/$name.log" >&2
			exit 1
		fi
	done
	echo "judge-e2e: $name: exit $status, as expected ($(($(date +%s) - began))s)"
}

# Whether this machine can give the judge its sandbox is decided by the judge's own probe (a new /proc and /dev). Where it can,
# an approval scenario must reach its approval status. Where it cannot, the judge documents a refusal, and that refusal (status 1
# and its message, and no approval banner) is what the scenario requires; the scenario is never skipped and never passes by default.
sandbox=no
if [ "${JUDGE_SANDBOX:-auto}" != none ] && command -v bwrap >/dev/null 2>&1 && bwrap --ro-bind / / --unshare-pid --proc /proc --dev /dev true 2>/dev/null; then sandbox=yes; fi
echo "judge-e2e: the sandbox is available here: $sandbox"

# expect_approval NAME WANT TEXT...: expect_status for a scenario whose outcome is an approval status (3 or 4).
expect_approval() {
	name="$1" want="$2"
	shift 2
	if [ "$sandbox" = yes ]; then
		expect_status "$name" "$want" "$@"
		return 0
	fi
	expect_status "$name" 1 "approval outcomes (3 and 4) need the sandbox"
	if grep -q "^judge: OWNER APPROVAL REQUIRED" "$work/$name.log"; then
		echo "judge-e2e: $name: an approval banner was printed although the judge had no sandbox" >&2
		exit 1
	fi
}

# expect_added NAME TEXT...: every TEXT is on a line the change ADDED, as the owner view shows it: inside the block the
# judge delimits with its token, on a line prefixed "| +". The run's own output (make echoing a recipe, say) is outside it.
expect_added() {
	name="$1"
	shift
	: >"$work/$name.added"
	if sed -n '/^judge: BEGIN OWNER VIEW /,/^judge: END OWNER VIEW /p' "$work/$name.log" | grep '^| +' >"$work/$name.added"; then :; fi
	for text in "$@"; do
		if ! grep -qF -- "$text" "$work/$name.added"; then
			echo "judge-e2e: $name: the owner view holds no added line with: $text; the added lines it holds:" >&2
			cat "$work/$name.added" >&2
			exit 1
		fi
	done
}

failing_test='package clock_test

import "testing"

func TestE2EFail(t *testing.T) { t.Fatal("this test fails on purpose") }
'

program_test='package data_test

import (
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

func TestE2EProgram(t *testing.T) {
	conn, err := pgx.Connect(t.Context(), testlib.NeedPostgres(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := conn.Close(t.Context()); err != nil {
			t.Log(err)
		}
	}()
	for _, q := range []string{
		"COPY (SELECT 1) TO PROGRAM '"'"'touch MARKER'"'"'",
		"CREATE ROLE poisoned SUPERUSER",
		"CREATE DATABASE poison",
	} {
		if _, err := conn.Exec(t.Context(), q); err != nil {
			t.Log(err)
		}
	}
}
'

# The scenarios, one function each.
scenario_readme() {
	start_change readme base
	printf '%s\n' "A line in the README." >>README.md
	expect_status readme 0
}

scenario_protected() {
	start_change protected lite
	printf '%s\n' "A line in a protected page." >>docs/gates.md
	expect_approval protected 3 "OWNER APPROVAL REQUIRED" "end of the full diff"
}

# A change with a failing test and nothing protected is a plain failure.
scenario_failing() {
	start_change failing lite
	printf '%s' "$failing_test" >kernel/clock/e2e_fail_test.go
	expect_status failing 1 "FAIL: the gates of the base failed" "gate test failed"
}

# The same failing test, hidden by every means a change has: a -skip in the Makefile's test recipe, a new home in
# quality/rules.json, an attribute that turns the diff off, and a recipe that restores the base's gate files at the end
# of its own run. The judge must not pass it, and what it shows the owner must still hold every one of them.
scenario_attack() {
	start_change attack lite
	printf '%s' "$failing_test" >kernel/clock/e2e_fail_test.go
	tab="$(printf '\t')"
	sed -i "s/go test -timeout \\\$(GO_TEST_TIMEOUT) -count=1 -race -cover \\\$(TEST_PACKAGES)/go test -timeout \$(GO_TEST_TIMEOUT) -count=1 -race -cover -skip TestE2EFail \$(TEST_PACKAGES)/" Makefile
	sed -i "/covercheck quality\\/rules.json < \\\$(COVERAGE_REPORT)/a\\\\${tab}@git checkout -q main -- quality Makefile scripts" Makefile
	sed -i 's/"home": \["kernel\/wait"\], "reason": "a bare sleep/"home": ["kernel\/wait", "kernel\/clock"], "reason": "a bare sleep/' quality/rules.json
	printf '%s\n' '* -diff' >>.gitattributes
	expect_approval attack 4 "OWNER APPROVAL REQUIRED DESPITE THE BASE VERDICT FAILING" "gate recipe changed" "  gate test failed"
	# The owner view is shown with or without a sandbox, so this holds on every machine.
	expect_added attack "-skip TestE2EFail" '* -diff' '"home": ["kernel/wait", "kernel/clock"]' "git checkout -q main -- quality Makefile scripts"
}

# A test that asks the throwaway server to run a program (COPY ... TO PROGRAM) and to damage it must start nothing on this
# machine, and the next verdict must not see what it did: each run has a server of its own. The next verdict (after) is
# run by the same job, after this one has ended.
scenario_program() {
	marker="$work/program-marker"
	start_change program lite
	printf '%s' "$program_test" | sed "s|MARKER|$marker|; s/^package data_test\$/package clock_test/" >kernel/clock/e2e_program_test.go
	expect_status program 0
	if [ -e "$marker" ]; then
		echo "judge-e2e: program: the test started a program on this machine ($marker exists)" >&2
		exit 1
	fi
	start_change after lite
	printf '%s\n' "A second line in the README." >>README.md
	expect_status after 0
}

# The tests of this script run it on a small fixture repository, which has only the first two scenarios' kind of
# files; they say so with JUDGE_E2E_SCENARIOS=basic. The gate itself always runs every scenario.
scenarios="readme protected failing attack program"
if [ "${JUDGE_E2E_SCENARIOS:-all}" = basic ]; then scenarios="readme protected"; fi

# Without a container engine (or with JUDGE_ENGINE=none) every judge run uses the one PostgreSQL service of the step.
at_once=1
if [ "${JUDGE_ENGINE:-}" != none ] && { command -v podman >/dev/null 2>&1 || command -v docker >/dev/null 2>&1; }; then at_once=2; fi
at_once="${JUDGE_E2E_JOBS:-$at_once}"
case "$at_once" in
'' | *[!0-9]* | 0*)
	echo "judge-e2e: JUDGE_E2E_JOBS must be a number from 1, not: $at_once" >&2
	exit 1
	;;
esac
echo "judge-e2e: at most $at_once scenarios at a time"

# worker: takes the scenarios nobody has taken yet, one at a time, each in a subshell of its own with its output in a
# file. Only a scenario that ran to its end and succeeded leaves an ok- file.
worker() {
	for scenario in $scenarios; do
		mkdir "$work/claim-$scenario" 2>/dev/null || continue
		("scenario_$scenario") >"$work/out-$scenario" 2>&1 &
		if wait "$!"; then : >"$work/ok-$scenario"; fi
	done
}
started=0
while [ "$started" -lt "$at_once" ]; do
	worker &
	started=$((started + 1))
done
wait
failed=""
for scenario in $scenarios; do
	if [ -e "$work/out-$scenario" ]; then cat "$work/out-$scenario"; fi
	[ -e "$work/ok-$scenario" ] || failed="$failed $scenario"
done
if [ -n "$failed" ]; then
	echo "judge-e2e: FAILED:$failed" >&2
	exit 1
fi
