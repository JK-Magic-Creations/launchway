#!/bin/sh
# The script of the check secrets of policies, byte for byte (generated; see internal/standards/starters_wiring_test.go).
set +e
mkdir -p .standing
git config --global --add safe.directory /workspace >/dev/null 2>&1
could_not_run() { echo "launchway: could not run: $1"; exit 69; }
# unreachable FILE: the tool's output says a network call failed or ran out of time.
unreachable() { grep -qiE 'dial tcp|i/o timeout|no such host|connection refused|context deadline exceeded|TLS handshake timeout|network is unreachable|max retries exhausted|Client.Timeout' "$1" 2>/dev/null; }
# fatal FILE: the tool says it hit a fatal error.
fatal() { grep -qE '(^|[^A-Za-z])FATAL([^A-Za-z]|$)|^panic:|^fatal error:' "$1" 2>/dev/null; }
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
[ -s /tmp/r.sarif ] || could_not_run "gitleaks wrote no report"
cp /tmp/r.sarif .standing/secrets.sarif
