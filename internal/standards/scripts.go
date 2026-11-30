package standards

// The scripts of the checks. Each runs with /bin/sh in the tool's pinned
// image, in the workspace, and writes its report under .standing/. A
// script fails only when the tool did not do its work (no report), never
// because it found something: what blocks is decided by the gate, from
// the findings, against the target branch's. Reports are written to /tmp
// first and copied in when complete, so a half-written file is never read
// and a parallel scan never reads another check's report.

// A script that cannot do its work says so with could_not_run: it prints one last line that starts with
// CouldNotRunMarker, then the kind in square brackets and the reason, and ends with ExitCouldNotRun. That is neither a
// pass nor "found nothing". The reason is written here, in plain words; it never repeats the tool's own output.
//
// What decides "could not run" is the tool's own signals: its exit status, the absence of a report, a report that says
// the tool did not finish (SARIF invocations[].executionSuccessful), and a line the tool wrote with its own error
// prefix at the start of the line. Never a word found anywhere in the output: the output holds the names of the
// repository's files, which anyone who can change the repository can choose. And a report that holds findings is
// always kept and always judged, and a tool's own failure is never erased by a finding: the report is copied out first and
// the scan then still ends as could not run, so both are recorded (what it found, and that it did not finish).
const scriptPrelude = `set +e
mkdir -p .standing
git config --global --add safe.directory /workspace >/dev/null 2>&1
could_not_run() { echo "` + CouldNotRunMarker + `[$1] $2"; exit ` + exitCouldNotRunText + `; }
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
`

const scriptSecrets = scriptPrelude + `opts=""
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
`

const scriptVulnDeps = scriptPrelude + `/osv-scanner scan source -r --format sarif --output-file /tmp/r.sarif . > /tmp/osv.log 2>&1 ; rc=$?
cat /tmp/osv.log
[ "$rc" = "128" ] && { echo "No dependency files were found; nothing to check."; exit 0; }
[ -s /tmp/r.sarif ] && has_findings /tmp/r.sarif && cp /tmp/r.sarif .standing/vuln-deps.sarif
net_fail /tmp/osv.log "the OSV advisory database (api.osv.dev) could not be reached, so the dependencies were not looked up"
[ -s /tmp/r.sarif ] || could_not_run no_report "osv-scanner wrote no report (exit $rc)"
case "$rc" in 0|1) ;; *) could_not_run tool_failed "osv-scanner failed (exit $rc)" ;; esac
accept_sarif /tmp/r.sarif .standing/vuln-deps.sarif osv-scanner
`

const goModules = `find . -name go.mod -not -path './.standing/*' -not -path '*/vendor/*' -not -path '*/node_modules/*' | head -20`

const goEnv = `export GOFLAGS="-buildvcs=false -modcacherw" GOMODCACHE=/workspace/.standing/cache/gomod GOCACHE=/workspace/.standing/cache/gobuild
`

const scriptVulnReachGo = scriptPrelude + goEnv + `n=0; bad=0
` + goModules + ` > /tmp/mods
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
`

const scriptSastGo = scriptPrelude + goEnv + `n=0; bad=0
` + goModules + ` > /tmp/mods
while IFS= read -r mod; do
  d=$(dirname "$mod"); n=$((n+1))
  ( cd "$d" && gosec -fmt sarif -out "/tmp/s$n.sarif" -no-fail ./... > "/tmp/s$n.log" 2>&1 ); rc=$?
  if [ -s "/tmp/s$n.sarif" ]; then
    if [ "$d" != "." ]; then
      p=$(printf '%s' "${d#./}" | sed 's/[&#\\]/\\&/g')
      sed -E "s#\"uri\": ?\"([^:/\"][^:\"]*)\"#\"uri\": \"$p/\\1\"#g" "/tmp/s$n.sarif" > ".standing/sast-go-$n.sarif"
    else
      cp "/tmp/s$n.sarif" ".standing/sast-go-$n.sarif"
    fi
    [ "$rc" = 0 ] || { echo "gosec failed in $d (exit $rc); what it reported is kept and judged"; bad=1; badkind=tool_failed; badwhy="gosec failed for a module"; }
  else
    echo "gosec produced no report in $d:"; tail -5 "/tmp/s$n.log"; bad=1; badkind=no_report; badwhy="gosec produced no report for a module"
  fi
done < /tmp/mods
[ "$n" -gt 0 ] || { echo "No go.mod found; nothing to check."; exit 0; }
[ "$bad" = 0 ] || could_not_run "$badkind" "$badwhy"
`

const scriptSastPython = scriptPrelude + `ruff check --select S --ignore S101 --no-cache --exit-zero --output-format sarif --output-file /tmp/r.sarif .
[ -s /tmp/r.sarif ] || could_not_run no_report "ruff wrote no report"
accept_sarif /tmp/r.sarif .standing/sast-python.sarif ruff
`

const scriptLintPython = scriptPrelude + `ruff check --no-cache --exit-zero --output-format sarif --output-file /tmp/r.sarif .
[ -s /tmp/r.sarif ] || could_not_run no_report "ruff wrote no report"
accept_sarif /tmp/r.sarif .standing/lint-python.sarif ruff
`

// The license list comes in the environment (names only: letters, digits,
// dots, plus and minus, which the server checks before it puts them there).
const scriptLicense = scriptPrelude + `lic=""; [ -n "$STANDING_LICENSE_ALLOW" ] && lic="=$STANDING_LICENSE_ALLOW"
j() { printf '%s' "$1" | sed 's/[^,][^,]*/"&"/g'; }
/osv-scanner scan source -r --licenses$lic --format json --output-file /tmp/l.json . > /tmp/osv.log 2>&1 ; rc=$?
cat /tmp/osv.log
[ "$rc" = "128" ] && { echo "No dependency files were found; nothing to check."; exit 0; }
wrap() { { printf '{"launchway_licenses":{"allow":[%s],"deny":[%s]},"osv":' "$(j "$STANDING_LICENSE_ALLOW")" "$(j "$STANDING_LICENSE_DENY")"; cat /tmp/l.json; printf '}\n'; } > /tmp/w.json; cp /tmp/w.json .standing/licenses.json; }
[ -s /tmp/l.json ] && tr -d ' \n\t' < /tmp/l.json | grep -q '"results":\[{' && wrap
net_fail /tmp/osv.log "the license source (deps.dev) could not be reached, so the licenses were not looked up"
[ -s /tmp/l.json ] || could_not_run no_report "osv-scanner wrote no report (exit $rc)"
case "$rc" in 0|1) ;; *) could_not_run tool_failed "osv-scanner failed (exit $rc)" ;; esac
wrap
`

const scriptSBOM = scriptPrelude + `trivy fs --skip-dirs .standing --cache-dir .standing/cache/trivy --format cyclonedx --output /tmp/sbom.cdx.json . > /tmp/trivy.log 2>&1 ; rc=$?
cat /tmp/trivy.log
trivy_fatal /tmp/trivy.log && could_not_run tool_failed "trivy hit a fatal error and did not finish"
[ -s /tmp/sbom.cdx.json ] || could_not_run no_report "trivy wrote no bill of materials"
[ "$rc" = 0 ] || could_not_run tool_failed "trivy failed (exit $rc)"
grep -q '"bomFormat"' /tmp/sbom.cdx.json || could_not_run no_report "trivy wrote something that is not a bill of materials"
cp /tmp/sbom.cdx.json .standing/sbom.cdx.json
`

const scriptDockerfile = scriptPrelude + `find . -type f \( -name Dockerfile -o -name 'Dockerfile.*' -o -name '*.Dockerfile' -o -name '*.dockerfile' -o -name Containerfile \) -not -path './.standing/*' -not -path '*/node_modules/*' | head -50 > /tmp/files
n=0; bad=0
while IFS= read -r f; do
  n=$((n+1))
  hadolint -f sarif "$f" > "/tmp/h$n.sarif" 2> "/tmp/h$n.err"
  if [ -s "/tmp/h$n.sarif" ]; then cp "/tmp/h$n.sarif" ".standing/dockerfile-$n.sarif"; else echo "hadolint produced no report for $f:"; head -3 "/tmp/h$n.err"; bad=1; fi
done < /tmp/files
[ "$n" -gt 0 ] || echo "No Dockerfile found; nothing to check."
[ "$bad" = 0 ] || could_not_run no_report "hadolint produced no report for a file"
`

const scriptMisconfig = scriptPrelude + `trivy config --skip-dirs .standing --cache-dir .standing/cache/trivy --format sarif --output /tmp/r.sarif . > /tmp/trivy.log 2>&1 ; rc=$?
cat /tmp/trivy.log
[ -s /tmp/r.sarif ] && has_findings /tmp/r.sarif && cp /tmp/r.sarif .standing/misconfig.sarif
trivy_fatal /tmp/trivy.log && could_not_run tool_failed "trivy hit a fatal error and did not finish"
[ -s /tmp/r.sarif ] || could_not_run no_report "trivy wrote no report"
[ "$rc" = 0 ] || could_not_run tool_failed "trivy failed (exit $rc)"
accept_sarif /tmp/r.sarif .standing/misconfig.sarif trivy
`

const scriptK8s = scriptPrelude + `/kube-linter lint . --format sarif > /tmp/r.sarif 2> /tmp/r.err; rc=$?
if [ ! -s /tmp/r.sarif ]; then
  if grep -qiE '^(Error: )?no (valid |kubernetes )?(objects|yaml)' /tmp/r.err 2>/dev/null; then echo "No Kubernetes objects found; nothing to check."; exit 0; fi
  echo "kube-linter wrote no report (exit $rc):"; head -3 /tmp/r.err; could_not_run no_report "kube-linter wrote no report"
fi
accept_sarif /tmp/r.sarif .standing/k8s-practice.sarif kube-linter
`

const scriptShell = scriptPrelude + `find . -type f \( -name '*.sh' -o -name '*.bash' \) -not -path './.standing/*' -not -path '*/node_modules/*' -not -path './.git/*' | head -500 | tr '\n' '\0' > /tmp/files
[ -s /tmp/files ] || { echo "No shell script found; nothing to check."; exit 0; }
xargs -0 shellcheck -f json1 < /tmp/files > /tmp/r.json 2> /tmp/r.err
[ -s /tmp/r.json ] || { echo "shellcheck wrote no report:"; head -3 /tmp/r.err; could_not_run no_report "shellcheck wrote no report"; }
grep -q '"comments"' /tmp/r.json || could_not_run tool_failed "shellcheck wrote something that is not its report"
cp /tmp/r.json .standing/shell.json
`

const scriptPipelineLint = scriptPrelude + `find . -type f \( -path '*/.launchway/*.yaml' -o -path '*/.launchway/*.yml' \) -not -path './.standing/*' > /tmp/pf
find . -type f \( -name Dockerfile -o -name 'Dockerfile.*' -o -name '*.Dockerfile' -o -name Containerfile \) -not -path './.standing/*' -not -path '*/node_modules/*' > /tmp/df
cat /tmp/pf /tmp/df > /tmp/all
: > /tmp/hits
hit() { printf '%s\t%s\t%s\t%s\t%s\n' "$1" "$2" "$3" "$4" "$5" >> /tmp/hits; }
while IFS= read -r f; do
  grep -nE '(curl|wget)[^|;&]*\|[[:space:]]*(sudo[[:space:]]+)?(ba|z|da)?sh([[:space:]]|$)' "$f" 2>/dev/null | cut -d: -f1 | while read -r n; do
    hit unsafe-pipe-to-shell error "$f" "$n" "A download is piped straight into a shell: whatever the server sends is run, unchecked."
  done
done < /tmp/all
while IFS= read -r f; do
  awk '/^[ \t]*(- )?image:/ && !/@sha256:/ && !/[$]/ {print NR}' "$f" | while read -r n; do
    hit unpinned-image warning "$f" "$n" "An image is named by a tag, which can be moved, instead of by digest."
  done
  grep -niE '^[[:space:]]*[A-Za-z0-9_]*(password|secret|token|api_?key|private_?key)[A-Za-z0-9_]*:[[:space:]]*["'"'"']?[A-Za-z0-9/+=_.-]{8,}' "$f" 2>/dev/null | cut -d: -f1 | while read -r n; do
    hit secret-in-pipeline error "$f" "$n" "A value that looks like a secret is written in the file; keep it in Vault or a secret reference and refer to it by name."
  done
done < /tmp/pf
rules='{"id":"unsafe-pipe-to-shell","name":"unsafe-pipe-to-shell","shortDescription":{"text":"A download is piped into a shell"},"help":{"text":"Download to a file, check its checksum or signature, then run it. Or use an image that already contains the tool."}},{"id":"unpinned-image","name":"unpinned-image","shortDescription":{"text":"An image is not pinned by digest"},"help":{"text":"Write the image as name:tag@sha256:digest. The digest cannot be moved under you."}},{"id":"secret-in-pipeline","name":"secret-in-pipeline","shortDescription":{"text":"A secret is written in plain text"},"help":{"text":"Rotate the value, then keep it in Vault or a secret reference and use secrets: in the step."}}'
{
  printf '{"version":"2.1.0","$schema":"https://json.schemastore.org/sarif-2.1.0.json","runs":[{"tool":{"driver":{"name":"launchway-pipeline-lint","rules":[%s]}},"results":[' "$rules"
  awk -F'\t' 'BEGIN{first=1} {sub(/^\.\//,"",$3); gsub(/\\/,"\\\\",$3); gsub(/"/,"\\\"",$3); printf "%s{\"ruleId\":\"%s\",\"level\":\"%s\",\"message\":{\"text\":\"%s\"},\"locations\":[{\"physicalLocation\":{\"artifactLocation\":{\"uri\":\"%s\"},\"region\":{\"startLine\":%d}}}]}", (first?"":","), $1,$2,$5,$3,$4; first=0}' /tmp/hits
  printf ']}]}\n'
} > /tmp/r.sarif
cp /tmp/r.sarif .standing/pipeline-lint.sarif
`
