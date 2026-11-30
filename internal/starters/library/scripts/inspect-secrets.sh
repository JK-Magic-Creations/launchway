#!/bin/sh
# The script of the check secrets of policies, byte for byte (generated; see internal/standards/starters_wiring_test.go).
set +e
mkdir -p .standing
git config --global --add safe.directory /workspace >/dev/null 2>&1
could_not_run() { echo "launchway: could not run: [$1] $2"; exit 69; }
# has_findings FILE: the SARIF report names at least one result.
has_findings() { grep -q '"ruleId"' "$1" 2>/dev/null; }
# sarif_ran FILE: the report does not say the tool failed. A report that has invocations must say one succeeded.
sarif_ran() {
  grep -q '"invocations"' "$1" 2>/dev/null || return 0
  grep -qE '"executionSuccessful" *: *false' "$1" && return 1
  grep -qE '"executionSuccessful" *: *true' "$1"
}
# accept_sarif SOURCE DESTINATION TOOL: keep a report. With findings it is kept whatever else happened; without,
# it must not say the tool did not finish.
accept_sarif() {
  if has_findings "$1"; then
    sarif_ran "$1" || echo "launchway: note: $3 said it did not finish; what it found is kept and judged"
    cp "$1" "$2"; return 0
  fi
  sarif_ran "$1" || could_not_run tool_failed "$3 reported that it did not run to the end"
  cp "$1" "$2"
}
# net_error FILE: a line the tool wrote with its own error prefix, for a failed network call.
net_error() { grep -qE '^Error during extraction: .*(Post|Get|Head) "https?://[^"]+": .*(dial tcp|i/o timeout|no such host|connection refused|context deadline exceeded|TLS handshake timeout|network is unreachable)' "$1" 2>/dev/null; }
# trivy_fatal FILE: a line at the level trivy gives a fatal error (after its timestamp, at the start of the line).
trivy_fatal() { grep -qE '^[0-9TZ:.+-]+[[:space:]]+FATAL[[:space:]]' "$1" 2>/dev/null; }
# any_findings GLOB: one of the reports holds findings.
any_findings() { for f in $1; do has_findings "$f" && return 0; done; return 1; }
opts=""
if [ -n "$LAUNCHWAY_STANDING_SINCE" ] && git cat-file -e "$LAUNCHWAY_STANDING_SINCE^{commit}" 2>/dev/null; then
  opts="--log-opts=$LAUNCHWAY_STANDING_SINCE..HEAD"
  echo "Reading the commits since $LAUNCHWAY_STANDING_SINCE."
else
  echo "Reading every commit in the history."
fi
if [ -d .git ]; then
  gitleaks git . $opts --no-banner --redact --exit-code 0 --report-format sarif --report-path /tmp/r.sarif
else
  echo "The workspace has no Git history; reading the files instead."
  gitleaks dir . --no-banner --redact --exit-code 0 --report-format sarif --report-path /tmp/r.sarif
fi
[ -s /tmp/r.sarif ] || could_not_run no_report "gitleaks wrote no report"
accept_sarif /tmp/r.sarif .standing/secrets.sarif gitleaks
