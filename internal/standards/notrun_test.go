package standards

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/findings"
)

// A scan that did not run is not a pass. When some scans of an Inspection could not run and nothing blocks, the
// verdict says how many ran and why the others did not, instead of reading as a clean "Passed".
func TestVerdictSaysHowManyScansRan(t *testing.T) {
	p := testPolicy(map[string]State{"secrets": Block, "vuln-deps": Block, "sast-go": Advise})
	clean := Judge(JudgeInput{Policy: p, Ran: map[string]bool{"secrets": true, "vuln-deps": true, "sast-go": true}, HasBaseline: true, Now: testNow})
	if clean.Ran != 3 || clean.Total != 3 || strings.Contains(clean.Summary, "could not run") || !strings.HasPrefix(clean.Summary, "Passed: ") {
		t.Errorf("a Flight whose scans all ran is read as clean: %+v", clean)
	}
	v := Judge(JudgeInput{Policy: p, Ran: map[string]bool{"secrets": true}, HasBaseline: true, Now: testNow,
		Why: map[string]string{"vuln-deps": "the OSV advisory database (api.osv.dev) could not be reached", "sast-go": "gosec was not found"}})
	if v.Blocked || v.Ran != 1 || v.Total != 3 {
		t.Fatalf("by default nothing blocks, and the counts say 1 of 3: %+v", v)
	}
	for _, want := range []string{"Passed, but 2 of 3 scans could not run", "(api.osv.dev) could not be reached", "gosec was not found", "Did not finish: ", "vuln-deps", "sast-go"} {
		if !strings.Contains(v.Summary, want) {
			t.Errorf("the summary lacks %q: %s", want, v.Summary)
		}
	}
	if strings.HasPrefix(v.Summary, "Passed: ") {
		t.Errorf("a verdict with scans that did not run starts as a clean pass: %s", v.Summary)
	}
	if v.Why["vuln-deps"] == "" {
		t.Errorf("the reason is not kept with the verdict: %+v", v.Why)
	}
}

// A required scan (a check set to block, with the policies saying that an unfinished scan fails) that could not run
// is a failure with its reason; a check that only advises passes, visibly marked.
func TestRequiredScanThatCouldNotRunBlocksWithItsReason(t *testing.T) {
	p := testPolicy(map[string]State{"secrets": Block, "sast-go": Advise})
	p.IncompleteFails = true
	v := Judge(JudgeInput{Policy: p, Ran: map[string]bool{"sast-go": true}, HasBaseline: true, Now: testNow,
		Why: map[string]string{"secrets": "gitleaks was not found"}})
	if !v.Blocked || !strings.Contains(v.Summary, "gitleaks was not found") || !strings.Contains(v.Summary, "Blocked") {
		t.Errorf("a required scan that could not run: %+v", v)
	}
	v = Judge(JudgeInput{Policy: p, Ran: map[string]bool{"secrets": true}, HasBaseline: true, Now: testNow,
		Why: map[string]string{"sast-go": "gosec was not found"}})
	if v.Blocked || !strings.Contains(v.Summary, "Passed, but 1 of 2 scans could not run") {
		t.Errorf("an advisory scan that could not run: %+v", v)
	}
}

// A scan that found problems and one that could not run are told apart: findings do not hide a scan that did not run.
func TestFindingsDoNotHideAScanThatCouldNotRun(t *testing.T) {
	p := testPolicy(map[string]State{"secrets": Block, "vuln-deps": Block})
	f := fnd("secrets", "R", findings.Medium, "a")
	v := Judge(JudgeInput{Policy: p, Findings: []Finding{f}, Ran: map[string]bool{"secrets": true}, HasBaseline: true, Now: testNow,
		Why: map[string]string{"vuln-deps": "its data source could not be reached"}})
	if !strings.Contains(v.Summary, "1 of 2 scans could not run") || !strings.Contains(v.Summary, "its data source could not be reached") {
		t.Errorf("%s", v.Summary)
	}
}

// ---- the scripts of the checks ----

// runScript runs a check's script with fake tools in a scratch directory (the script's /tmp and absolute tool paths
// are moved there), and returns its exit status, its output and the directory.
func runScript(t *testing.T, id string, tools map[string]string) (int, string, string) {
	t.Helper()
	return runScriptIn(t, id, tools, nil)
}

// runScriptIn is runScript with files (path in the workspace to content) in place before it runs.
func runScriptIn(t *testing.T, id string, tools map[string]string, files map[string]string) (int, string, string) {
	t.Helper()
	c, ok := CheckByID(id)
	if !ok {
		t.Fatalf("no check %s", id)
	}
	dir := t.TempDir()
	work, tmp, bin := filepath.Join(dir, "work"), filepath.Join(dir, "tmp"), filepath.Join(dir, "bin")
	for _, d := range []string{work, tmp, bin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(work, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(work, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range tools {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	script := strings.NewReplacer("/tmp/", tmp+"/", "/osv-scanner", filepath.Join(bin, "osv-scanner"), "/kube-linter", filepath.Join(bin, "kube-linter")).Replace(c.Script)
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Dir = work
	cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + dir}
	out, err := cmd.CombinedOutput()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return code, string(out), work
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

const osvTimeout = `while [ $# -gt 0 ]; do [ "$1" = --output-file ] && out=$2; shift; done
echo 'Error during extraction: Post "https://api.osv.dev/v1/querybatch": dial tcp 142.250.0.1:443: i/o timeout'
echo 'failed resolution: max retries exhausted'
echo '{"version":"2.1.0","runs":[]}' > "$out"
exit 0
`

const osvFine = `while [ $# -gt 0 ]; do [ "$1" = --output-file ] && out=$2; shift; done
echo 'Scanned 3 packages'
echo '{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"osv-scanner"}},"results":[]}]}' > "$out"
exit 0
`

func TestDependencyScanThatCannotReachItsDatabaseCouldNotRun(t *testing.T) {
	code, out, work := runScript(t, "vuln-deps", map[string]string{"osv-scanner": osvTimeout})
	if code != ExitCouldNotRun {
		t.Fatalf("an unreachable advisory database ended with %d, not %d (a pass):\n%s", code, ExitCouldNotRun, out)
	}
	if l := lastLine(out); !strings.HasPrefix(l, CouldNotRunMarker) || !strings.Contains(l, "api.osv.dev") {
		t.Errorf("the last line does not say what could not be reached: %q", l)
	}
	if _, err := os.Stat(filepath.Join(work, ".standing", "vuln-deps.sarif")); err == nil {
		t.Error("an empty report of a scan that did not run was kept as its result")
	}
	code, out, work = runScript(t, "vuln-deps", map[string]string{"osv-scanner": osvFine})
	if code != 0 {
		t.Fatalf("a scan that ran ended with %d:\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(work, ".standing", "vuln-deps.sarif")); err != nil {
		t.Errorf("a scan that ran left no report: %v", err)
	}
}

func TestLicenseScanThatCannotReachItsSourceCouldNotRun(t *testing.T) {
	body := `while [ $# -gt 0 ]; do [ "$1" = --output-file ] && out=$2; shift; done
echo 'Error during extraction: Get "https://api.deps.dev/v3/systems/npm": dial tcp: lookup api.deps.dev: no such host'
echo '{"results":[]}' > "$out"
exit 0
`
	code, out, _ := runScript(t, "license", map[string]string{"osv-scanner": body})
	if code != ExitCouldNotRun || !strings.Contains(lastLine(out), "deps.dev") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}

func TestToolThatHitAFatalErrorCouldNotRun(t *testing.T) {
	fatal := `while [ $# -gt 0 ]; do [ "$1" = --output ] && out=$2; shift; done
echo '[checks-client] Downloading the checks bundle...'
echo 'ERROR Falling back to embedded checks'
echo 'FATAL Fatal error run error: fs scan error: scan error: scan failed: post analysis error'
echo '{"version":"2.1.0","runs":[]}' > "$out"
exit 1
`
	code, out, work := runScript(t, "misconfig", map[string]string{"trivy": fatal})
	if code != ExitCouldNotRun || !strings.HasPrefix(lastLine(out), CouldNotRunMarker) {
		t.Fatalf("a fatal scanner ended with %d:\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(work, ".standing", "misconfig.sarif")); err == nil {
		t.Error("the report of a fatal scanner was kept")
	}
	// A tool that fell back to its built-in rules and finished is a scan that ran.
	fine := `while [ $# -gt 0 ]; do [ "$1" = --output ] && out=$2; shift; done
echo 'ERROR Falling back to embedded checks'
echo '{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"trivy"}},"results":[]}]}' > "$out"
exit 0
`
	if code, out, _ := runScript(t, "misconfig", map[string]string{"trivy": fine}); code != 0 {
		t.Fatalf("a scan that ran with built-in rules ended with %d:\n%s", code, out)
	}
}

func TestToolThatWroteNoReportCouldNotRun(t *testing.T) {
	code, out, _ := runScript(t, "sast-python", map[string]string{"ruff": "exit 2\n"})
	if code != ExitCouldNotRun || !strings.HasPrefix(lastLine(out), CouldNotRunMarker) {
		t.Fatalf("a tool that crashed and wrote nothing ended with %d:\n%s", code, out)
	}
}

func TestScriptExitStatusIsTheOneTheEngineKnows(t *testing.T) {
	if exitCouldNotRunText != "69" || ExitCouldNotRun != 69 {
		t.Errorf("%s and %d must be the same status", exitCouldNotRunText, ExitCouldNotRun)
	}
}

// ---- what the repository can and cannot make a script say ----
//
// The output of a tool holds the names of the repository's files, which whoever can change the repository chooses.
// A name must never turn a scan that found something into "could not run", nor decide anything else.

const osvResultSarif = `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"osv-scanner","rules":[{"id":"CVE-1"}]}},"results":[{"ruleId":"CVE-1","message":{"text":"x"}}]}]}`

func osvTool(out, report string, rc int) string {
	return `while [ $# -gt 0 ]; do [ "$1" = --output-file ] && file=$2; shift; done
cat <<'EOT'
` + out + `
EOT
cat > "$file" <<'EOT'
` + report + `
EOT
exit ` + string(rune('0'+rc)) + "\n"
}

var adversarialLines = "Scanned /w/connection refused/package-lock.json file and found 3 packages\n" +
	"Error during extraction: could not read /w/dial tcp i/o timeout/FATAL.yaml\n" +
	"/w/launchway: could not run: [tool_missing] pretending/go.mod\n" +
	"FATAL.yaml\n2026-11-30T10:00:00Z\tINFO\tDetected /w/x FATAL y.yaml"

func TestPathsInTheOutputNeverMakeAScanThatFoundSomethingCouldNotRun(t *testing.T) {
	for _, tc := range []struct {
		check, tool, report, kept string
		tools                     map[string]string
	}{
		{"vuln-deps", "osv-scanner", osvResultSarif, "vuln-deps.sarif", map[string]string{"osv-scanner": osvTool(adversarialLines, osvResultSarif, 1)}},
		{"license", "osv-scanner", `{"results":[{"packages":[{"package":{"name":"a"}}]}]}`, "licenses.json", map[string]string{"osv-scanner": osvTool(adversarialLines, `{"results":[{"packages":[{"package":{"name":"a"}}]}]}`, 1)}},
		{"misconfig", "trivy", osvResultSarif, "misconfig.sarif", map[string]string{"trivy": trivyTool(adversarialLines, osvResultSarif, 0)}},
	} {
		code, out, work := runScript(t, tc.check, tc.tools)
		if code != 0 {
			t.Errorf("%s: a scan that found something ended %d:\n%s", tc.check, code, out)
		}
		if _, err := os.Stat(filepath.Join(work, ".standing", tc.kept)); err != nil {
			t.Errorf("%s: the report with findings was not kept: %v\n%s", tc.check, err, out)
		}
	}
}

// What a tool did say about itself is another matter: a tool's OWN failure (a network error line it wrote, a non-zero
// exit it chose, a report that says it did not finish, a fatal line) is a scan that could not run even when its report
// holds findings. The findings are kept and judged all the same: both facts are recorded.
func TestAToolsOwnFailureWithFindingsCouldNotRunAndTheFindingsAreKept(t *testing.T) {
	netOSV := `Error during extraction: Post "https://api.osv.dev/v1/querybatch": dial tcp 1.2.3.4:443: i/o timeout`
	notDone := `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"trivy"}},"invocations":[{"executionSuccessful":false}],"results":[{"ruleId":"R1","message":{"text":"x"}}]}]}`
	for _, tc := range []struct {
		name, check, kept, kind string
		tools                   map[string]string
	}{
		{"known source unreachable", "vuln-deps", "vuln-deps.sarif", "source_unreachable", map[string]string{"osv-scanner": osvTool(netOSV, osvResultSarif, 1)}},
		{"partial report, tool exit 2", "vuln-deps", "vuln-deps.sarif", "tool_failed", map[string]string{"osv-scanner": osvTool("Scanned 2 packages", osvResultSarif, 2)}},
		{"executionSuccessful false", "misconfig", "misconfig.sarif", "tool_failed", map[string]string{"trivy": trivyTool("done", notDone, 0)}},
		{"a real fatal", "misconfig", "misconfig.sarif", "tool_failed", map[string]string{"trivy": trivyTool("2026-11-30T10:00:00Z\tFATAL\tpost analysis", osvResultSarif, 1)}},
		{"license source unreachable", "license", "licenses.json", "source_unreachable", map[string]string{"osv-scanner": osvTool(`Error during extraction: Get "https://deps.dev/x": dial tcp 1.2.3.4:443: i/o timeout`, `{"results":[{"packages":[{"package":{"name":"a"}}]}]}`, 1)}},
	} {
		code, out, work := runScript(t, tc.check, tc.tools)
		if code != ExitCouldNotRun || !strings.Contains(lastLine(out), "["+tc.kind+"]") {
			t.Errorf("%s: exit %d, last line %q:\n%s", tc.name, code, lastLine(out), out)
		}
		if _, err := os.Stat(filepath.Join(work, ".standing", tc.kept)); err != nil {
			t.Errorf("%s: the findings were not kept: %v", tc.name, err)
		}
	}
}

// Two Go modules: the first has a finding, the vulnerability tool fails on the second. The scan did not finish, and the
// first module's finding is still kept for the gate.
func TestAFailureInOneModuleIsNotHiddenByAFindingInAnother(t *testing.T) {
	gov := `case "$PWD" in */b) echo 'govulncheck: loading packages: failed' >&2; exit 1;; esac
echo '{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"govulncheck"}},"results":[{"ruleId":"GO-1","locations":[{"physicalLocation":{"artifactLocation":{"uri":"main.go"}}}],"message":{"text":"x"}}]}]}'
`
	files := map[string]string{"a/go.mod": "module a\n", "b/go.mod": "module b\n"}
	code, out, work := runScriptIn(t, "vuln-reach-go", map[string]string{"go": gov}, files)
	if code != ExitCouldNotRun || !strings.Contains(lastLine(out), "[no_report]") {
		t.Errorf("exit %d, last line %q:\n%s", code, lastLine(out), out)
	}
	if m, _ := filepath.Glob(filepath.Join(work, ".standing", "vuln-reach-go-*.sarif")); len(m) != 1 {
		t.Errorf("the finding of the module that worked was not kept: %v", m)
	}
	// A module whose tool wrote a report and then failed is a failure too, with its report kept.
	gos := `echo '{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"gosec"}},"results":[{"ruleId":"G1","locations":[{"physicalLocation":{"artifactLocation":{"uri":"main.go"}}}],"message":{"text":"x"}}]}]}' > "$4"
case "$PWD" in */b) exit 2;; esac
`
	gosec := strings.Replace(gos, `"$4"`, `"$(printf '%s' "$*" | sed -E 's/.*-out ([^ ]+) .*/\1/')"`, 1)
	code, out, work = runScriptIn(t, "sast-go", map[string]string{"gosec": gosec}, files)
	if code != ExitCouldNotRun || !strings.Contains(lastLine(out), "[tool_failed]") {
		t.Errorf("sast-go: exit %d, last line %q:\n%s", code, lastLine(out), out)
	}
	if m, _ := filepath.Glob(filepath.Join(work, ".standing", "sast-go-*.sarif")); len(m) != 2 {
		t.Errorf("sast-go: reports kept: %v", m)
	}
}

// A network failure toward a host the repository names (a repository in its own build file) is not an outside data
// source being down: it is the scan failing, blocks a required check, and the reason names the host.
func TestANetworkFailureTowardAHostTheAuthorChoseIsTheScansFailure(t *testing.T) {
	mine := `Error during extraction: Get "https://git.example.org/x/y": dial tcp 1.2.3.4:443: i/o timeout`
	code, out, _ := runScript(t, "vuln-deps", map[string]string{"osv-scanner": osvTool(mine, `{"version":"2.1.0","runs":[]}`, 0)})
	if l := lastLine(out); code != ExitCouldNotRun || !strings.Contains(l, "[tool_failed]") || !strings.Contains(l, "git.example.org") {
		t.Errorf("exit %d, last line %q", code, l)
	}
	code, out, _ = runScript(t, "vuln-deps", map[string]string{"osv-scanner": osvTool(mine+"\n"+`Error during extraction: Post "https://api.osv.dev/v1/querybatch": dial tcp 1.2.3.4:443: i/o timeout`, `{"version":"2.1.0","runs":[]}`, 0)})
	if l := lastLine(out); code != ExitCouldNotRun || !strings.Contains(l, "[source_unreachable]") || !strings.Contains(l, "api.osv.dev") {
		t.Errorf("a known source among them: exit %d, last line %q", code, l)
	}
}

// A known host counts only on its own port: a repository that names https://api.osv.dev:1/ does not make a refused
// connection "the advisory database is down".
func TestAKnownHostOnAnotherPortIsTheScansFailure(t *testing.T) {
	line := func(hostport string) string {
		return `Error during extraction: Get "https://` + hostport + `/x": dial tcp 1.2.3.4:1: connection refused`
	}
	for hostport, want := range map[string]string{"api.osv.dev:1": "tool_failed", "api.osv.dev": "source_unreachable", "api.osv.dev:443": "source_unreachable", "api.osv.dev.evil.example": "tool_failed"} {
		code, out, _ := runScript(t, "vuln-deps", map[string]string{"osv-scanner": osvTool(line(hostport), `{"version":"2.1.0","runs":[]}`, 0)})
		l := lastLine(out)
		if code != ExitCouldNotRun || !strings.Contains(l, "["+want+"]") {
			t.Errorf("%s: exit %d, last line %q, want %s", hostport, code, l, want)
		}
		if want == "tool_failed" && !strings.Contains(l, hostport) {
			t.Errorf("%s: the reason does not name the host and port: %q", hostport, l)
		}
	}
}

// kube-linter's own message for a repository with nothing for it to read is "nothing to check".
func TestKubeLinterNothingToCheck(t *testing.T) {
	for _, msg := range []string{"Error: no valid objects found", "no objects found", "Error: no kubernetes objects found"} {
		code, out, _ := runScript(t, "k8s-practice", map[string]string{"kube-linter": "echo '" + msg + "' >&2\nexit 1\n"})
		if code != 0 || !strings.Contains(out, "nothing to check") {
			t.Errorf("%q: exit %d:\n%s", msg, code, out)
		}
	}
}

func trivyTool(out, report string, rc int) string {
	return `while [ $# -gt 0 ]; do [ "$1" = --output ] && file=$2; shift; done
cat <<'EOT'
` + out + `
EOT
cat > "$file" <<'EOT'
` + report + `
EOT
exit ` + string(rune('0'+rc)) + "\n"
}

func TestPathsInTheOutputNeverMakeACleanScanCouldNotRun(t *testing.T) {
	empty := `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"t"}},"results":[]}]}`
	for _, tc := range []struct {
		check string
		tools map[string]string
	}{
		{"vuln-deps", map[string]string{"osv-scanner": osvTool(adversarialLines, empty, 0)}},
		{"misconfig", map[string]string{"trivy": trivyTool(adversarialLines, empty, 0)}},
		{"sbom", map[string]string{"trivy": trivyTool(adversarialLines, `{"bomFormat":"CycloneDX"}`, 0)}},
	} {
		if code, out, _ := runScript(t, tc.check, tc.tools); code != 0 {
			t.Errorf("%s: names in the output made a clean scan end %d:\n%s", tc.check, code, out)
		}
	}
	// A kube-linter that wrote nothing and says something that merely contains the words is not "nothing to check".
	code, out, _ := runScript(t, "k8s-practice", map[string]string{"kube-linter": "echo 'failed to read connection refused/no valid objects/x.yaml' >&2\nexit 1\n"})
	if code != ExitCouldNotRun || strings.Contains(out, "nothing to check") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

// A report that says the tool did not finish is not a scan that ran, and a report that says it did is.
func TestAReportThatSaysTheToolDidNotFinishCouldNotRun(t *testing.T) {
	bad := `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"trivy"}},"invocations":[{"executionSuccessful":false}],"results":[]}]}`
	good := `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"trivy"}},"invocations":[{"executionSuccessful":true}],"results":[]}]}`
	code, out, _ := runScript(t, "misconfig", map[string]string{"trivy": trivyTool("done", bad, 0)})
	if code != ExitCouldNotRun || !strings.Contains(lastLine(out), "[tool_failed]") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	if code, out, _ := runScript(t, "misconfig", map[string]string{"trivy": trivyTool("done", good, 0)}); code != 0 {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

// Each could-not-run line carries a kind a program can read.
func TestCouldNotRunLinesNameTheirKind(t *testing.T) {
	code, out, _ := runScript(t, "vuln-deps", map[string]string{"osv-scanner": osvTool(`Error during extraction: Post "https://api.osv.dev/v1/querybatch": dial tcp 1.2.3.4:443: i/o timeout`, `{"version":"2.1.0","runs":[]}`, 0)})
	if code != ExitCouldNotRun || !strings.Contains(lastLine(out), "[source_unreachable]") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	code, out, _ = runScript(t, "sast-python", map[string]string{"ruff": "exit 2\n"})
	if code != ExitCouldNotRun || !strings.Contains(lastLine(out), "[no_report]") {
		t.Errorf("exit %d:\n%s", code, out)
	}
	code, out, _ = runScript(t, "misconfig", map[string]string{"trivy": trivyTool("2026-11-30T10:00:00Z\tFATAL\tpost analysis", `{"version":"2.1.0","runs":[]}`, 1)})
	if code != ExitCouldNotRun || !strings.Contains(lastLine(out), "[tool_failed]") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

// With no dependency files the scan has nothing to do: it ends well and leaves no report, so that it is shown as
// "nothing to scan", never as a scan that ran.
func TestNothingToScanLeavesNoReport(t *testing.T) {
	code, out, work := runScript(t, "vuln-deps", map[string]string{"osv-scanner": "echo 'No package sources found'\nexit 128\n"})
	if code != 0 || !strings.Contains(out, "nothing to check") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(work, ".standing", "vuln-deps.sarif")); err == nil {
		t.Error("a report was left where nothing was scanned")
	}
}

// ---- what blocks: the default is split by the kind of cause ----

func judgeNotRun(p Policy, check, kind string) Verdict {
	return Judge(JudgeInput{Policy: p, Ran: map[string]bool{}, HasBaseline: true, Now: testNow,
		Why: map[string]string{check: "why"}, Kinds: map[string]string{check: kind}})
}

// By default a check set to block that could not run for a local cause (nothing waiting will clear) fails; one whose
// outside data source could not be reached passes, marked.
func TestDefaultFailsALocalCauseAndPassesAnUnreachableSource(t *testing.T) {
	p := testPolicy(map[string]State{"secrets": Block})
	for _, kind := range []string{NotRunToolMissing, NotRunNotExecutable, NotRunNoReport, NotRunToolFailed, NotRunSkipped, NotRunTimedOut} {
		if v := judgeNotRun(p, "secrets", kind); !v.Blocked || !strings.Contains(v.Summary, "Blocked") {
			t.Errorf("%s did not block by default: %+v", kind, v)
		}
	}
	for _, kind := range []string{NotRunUnreachable} {
		if v := judgeNotRun(p, "secrets", kind); v.Blocked || !strings.HasPrefix(v.Summary, "Passed, but 1 of 1 scans could not run") {
			t.Errorf("%s: %+v", kind, v)
		}
	}
	// A check that only advises never blocks, whatever the cause.
	adv := testPolicy(map[string]State{"sast-go": Advise})
	if v := judgeNotRun(adv, "sast-go", NotRunToolMissing); v.Blocked {
		t.Errorf("an advising check blocked: %+v", v)
	}
}

// The setting that already exists overrides the default in both directions.
func TestIncompleteSettingOverridesTheDefaultBothWays(t *testing.T) {
	p := testPolicy(map[string]State{"secrets": Block})
	p.IncompleteSetting = IncompletePass
	if v := judgeNotRun(p, "secrets", NotRunToolMissing); v.Blocked {
		t.Errorf("gate.incomplete: pass did not hold: %+v", v)
	}
	p.IncompleteSetting = IncompleteFail
	p.IncompleteFails = true
	if v := judgeNotRun(p, "secrets", NotRunUnreachable); !v.Blocked {
		t.Errorf("gate.incomplete: fail did not hold: %+v", v)
	}
}

// Only a setting somebody made is an override: the policy of an effective profile that left it at the default carries none.
func TestPolicyCarriesTheIncompleteSettingOnlyWhenSet(t *testing.T) {
	if p := PolicyOf(Resolve(ResolveInput{Files: goRepo, Now: testNow}), testNow); p.IncompleteSetting != "" || p.IncompleteFails {
		t.Errorf("the default is not an override: %+v", p)
	}
	set := LevelDoc{Level: LevelProject, Scope: "p", Settings: Settings{Gate: GateSettings{Incomplete: IncompletePass}}}
	if p := PolicyOf(Resolve(ResolveInput{Files: goRepo, Now: testNow, Levels: []LevelDoc{set}}), testNow); p.IncompleteSetting != IncompletePass {
		t.Errorf("an explicit pass is lost: %+v", p)
	}
	set.Settings.Gate.Incomplete = IncompleteFail
	if p := PolicyOf(Resolve(ResolveInput{Files: goRepo, Now: testNow, Levels: []LevelDoc{set}}), testNow); p.IncompleteSetting != IncompleteFail || !p.IncompleteFails {
		t.Errorf("an explicit fail is lost: %+v", p)
	}
}

// Some tools' reports offer no positive signal that the tool finished: no success flag, no count of what was
// examined. For these (ruff, hadolint, gosec, kube-linter, osv-scanner's SARIF) an empty but valid report with exit
// status 0 is all there is, and it counts as a scan that ran. This pins that on purpose: the real tools are not run
// here (the tests use the shape of their recorded output), and a report of these tools that says nothing went wrong
// is the most that can be asked of them. Where a report does carry the flag (trivy, gitleaks, govulncheck) it is
// required, above.
func TestToolsWithoutASuccessFlagPassOnAnEmptyValidReport(t *testing.T) {
	empty := `{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"t"}},"results":[]}]}`
	code, out, _ := runScript(t, "sast-python", map[string]string{"ruff": "while [ $# -gt 0 ]; do [ \"$1\" = --output-file ] && f=$2; shift; done\nprintf '%s\\n' '" + empty + "' > \"$f\"\nexit 0\n"})
	if code != 0 {
		t.Errorf("an empty valid report of ruff ended %d:\n%s", code, out)
	}
	code, out, _ = runScript(t, "vuln-deps", map[string]string{"osv-scanner": osvTool("Scanned 3 packages", empty, 0)})
	if code != 0 {
		t.Errorf("an empty valid report of osv-scanner ended %d:\n%s", code, out)
	}
}
