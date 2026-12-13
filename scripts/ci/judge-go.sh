#!/bin/sh
# The judge in Go (tools/judge), built from the base commit and never from this checkout: the base is exported from
# Git into a new directory, the judge is built there, and the binary judges this checkout against the base.
# It runs in a transient scope of the user's systemd, delegated to the user, whose cgroup it takes for the limits of
# each sandbox (-cgroup self). LAUNCHWAY_JUDGE_POSTGRES names the root file system of the pinned PostgreSQL image, for
# a tree with database tests.
set -eu
base="${1:?usage: judge-go.sh BASE_REF}"
build="$(mktemp -d)"
trap 'rm -rf "$build"' EXIT
git archive --format=tar "$base" | tar -x -C "$build"
(cd "$build" && go build -trimpath -o "$build/judge" ./tools/judge/cmd)
set -- -cgroup self -goroot "$(go env GOROOT)"
if [ -n "${LAUNCHWAY_JUDGE_POSTGRES:-}" ]; then
	set -- "$@" -postgres "$LAUNCHWAY_JUDGE_POSTGRES"
fi
status=0
systemd-run --user --scope --quiet -p Delegate=yes -- "$build/judge" "$@" "$base" || status=$?
exit "$status"
