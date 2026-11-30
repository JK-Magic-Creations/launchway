#!/bin/sh
# The script of the check vuln-reach-go of policies, byte for byte (generated; see internal/standards/starters_wiring_test.go).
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
export GOFLAGS="-buildvcs=false -modcacherw" GOMODCACHE=/workspace/.standing/cache/gomod GOCACHE=/workspace/.standing/cache/gobuild
n=0; bad=0
find . -name go.mod -not -path './.standing/*' -not -path '*/vendor/*' -not -path '*/node_modules/*' | head -20 > /tmp/mods
while IFS= read -r mod; do
  d=$(dirname "$mod"); n=$((n+1))
  ( cd "$d" && go run golang.org/x/vuln/cmd/govulncheck@v1.1.4 -format sarif ./... > "/tmp/g$n.sarif" 2> "/tmp/g$n.err" ); rc=$?
  if [ -s "/tmp/g$n.sarif" ]; then
    if [ "$d" != "." ]; then
      p=$(printf '%s' "${d#./}" | sed 's/[&#\\]/\\&/g')
      sed -E "s#\"uri\": ?\"([^:\"]+)\"#\"uri\": \"$p/\\1\"#g" "/tmp/g$n.sarif" > ".standing/vuln-reach-go-$n.sarif"
    else
      cp "/tmp/g$n.sarif" ".standing/vuln-reach-go-$n.sarif"
    fi
    [ "$rc" = 0 ] || { echo "govulncheck failed in $d (exit $rc); what it reported is kept and judged"; bad=1; badkind=tool_failed; badwhy="govulncheck failed for a module"; }
  else
    echo "govulncheck produced no report in $d:"; head -5 "/tmp/g$n.err"; bad=1; badkind=no_report; badwhy="govulncheck produced no report for a module"
  fi
done < /tmp/mods
[ "$n" -gt 0 ] || { echo "No go.mod found; nothing to check."; exit 0; }
[ "$bad" = 0 ] || could_not_run "$badkind" "$badwhy"
