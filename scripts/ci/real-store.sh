#!/bin/sh
# The blob part's test of a real S3-compatible service (kernel/blob/store/s3, TestTheStoreKeepsTheRulesOfARealService): the
# signed URLs, the checksums of parts, the conditional completion and the store's own check, against the service that
# LAUNCHWAY_TEST_S3 names (the form is in internal/testlib/s3.go). It is a daily gate: it needs a service and a bucket the run may
# fill and empty. When LAUNCHWAY_TEST_S3 is not set it says so, plainly, and the table shows the gate as skipped: it never passes
# by testing the fake. When it is set, LAUNCHWAY_TEST_S3_REQUIRED makes the test fail rather than fall back to the fake.
set -eu
if [ -z "${LAUNCHWAY_TEST_S3-}" ]; then
	echo "real-store: NOT RUN: no S3-compatible service is configured (set LAUNCHWAY_TEST_S3); nothing proved against a real store"
	[ -z "${GATE_RESULT_FILE-}" ] || echo skipped >"$GATE_RESULT_FILE"
	exit 0
fi
LAUNCHWAY_TEST_S3_REQUIRED=1 go test -timeout "${GO_TEST_TIMEOUT:-30m}" -count=1 -v \
	-run '^TestTheStoreKeepsTheRulesOfARealService$' ./kernel/blob/store/s3/
