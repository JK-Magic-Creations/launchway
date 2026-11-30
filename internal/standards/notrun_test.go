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
	for name, body := range tools {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	script := strings.NewReplacer("/tmp/", tmp+"/", "/osv-scanner", filepath.Join(bin, "osv-scanner")).Replace(c.Script)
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
