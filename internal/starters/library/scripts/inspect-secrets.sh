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
# accept_sarif SOURCE DESTINATION TOOL: keep a report. With findings it is copied out first, so they are judged; a
# report that says the tool did not finish is then still a scan that could not run.
accept_sarif() {
  has_findings "$1" && cp "$1" "$2"
  sarif_ran "$1" || could_not_run tool_failed "$3 reported that it did not run to the end"
  cp "$1" "$2"
}
# net_lines FILE: the lines the tool wrote with its own error prefix for a failed network call.
net_lines() { grep -E '^Error during extraction: .*(Post|Get|Head) "https?://[^"]+": .*(dial tcp|i/o timeout|no such host|connection refused|context deadline exceeded|TLS handshake timeout|network is unreachable)' "$1" 2>/dev/null; }
net_error() { net_lines "$1" | grep -q .; }
# known_net FILE: one of those calls was to a data source the scanners themselves use, on its own port (none, or 443). A host the repository names (a
# repository in its own build file) is not one: its failure is the scan's, not an outside source being down.
known_net() { net_lines "$1" | grep -qE '"https?://(api\.osv\.dev|api\.deps\.dev|deps\.dev|osv-vulnerabilities\.storage\.googleapis\.com|vuln\.go\.dev)(:443)?[/"]'; }
net_host() { net_lines "$1" | sed -nE 's#.*"https?://([^/"]+).*#\1#p' | head -1 | tr -cd 'A-Za-z0-9._:-'; }
# net_fail FILE REASON: a failed network call ends the scan: toward a known data source it is that source being out of
# reach (REASON), toward any other host it is the tool failing, and the reason names the host.
net_fail() {
  net_error "$1" || return 0
  known_net "$1" && could_not_run source_unreachable "$2"
  could_not_run tool_failed "a network call to $(net_host "$1") failed; that host is named by the repository, not by the scan"
}
# trivy_fatal FILE: a line at the level trivy gives a fatal error (after its timestamp, at the start of the line).
trivy_fatal() { grep -qE '^[0-9TZ:.+-]+[[:space:]]+FATAL[[:space:]]' "$1" 2>/dev/null; }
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
