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
export GOFLAGS="-buildvcs=false -modcacherw" GOMODCACHE=/workspace/.standing/cache/gomod GOCACHE=/workspace/.standing/cache/gobuild
n=0; bad=0
find . -name go.mod -not -path './.standing/*' -not -path '*/vendor/*' -not -path '*/node_modules/*' | head -20 > /tmp/mods
while IFS= read -r mod; do
  d=$(dirname "$mod"); n=$((n+1))
  ( cd "$d" && go run golang.org/x/vuln/cmd/govulncheck@v1.1.4 -format sarif ./... > "/tmp/g$n.sarif" 2> "/tmp/g$n.err" )
  if [ -s "/tmp/g$n.sarif" ]; then
    if [ "$d" != "." ]; then
      p=$(printf '%s' "${d#./}" | sed 's/[&#\\]/\\&/g')
      sed -E "s#\"uri\": ?\"([^:\"]+)\"#\"uri\": \"$p/\\1\"#g" "/tmp/g$n.sarif" > ".standing/vuln-reach-go-$n.sarif"
    else
      cp "/tmp/g$n.sarif" ".standing/vuln-reach-go-$n.sarif"
    fi
  else
    echo "govulncheck produced no report in $d:"; head -5 "/tmp/g$n.err"; bad=1
  fi
done < /tmp/mods
[ "$n" -gt 0 ] || { echo "No go.mod found; nothing to check."; exit 0; }
if [ "$bad" != 0 ]; then
  any_findings ".standing/vuln-reach-go-*.sarif" && { echo "launchway: note: govulncheck produced no report for some modules; what was found is kept and judged"; exit 0; }
  could_not_run no_report "govulncheck produced no report for a module"
fi
