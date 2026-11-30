package starters_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A dependency audit that could not be started (the tool is not installed, or cannot be run) must never be
// swallowed by audit_mode: report: the step ends with the shell's own status (127, 126) so that it is shown as a
// step that could not run, and nothing reads it as an audit that found nothing.
func TestPythonAuditThatCannotBeRunIsNeverReportOnly(t *testing.T) {
	x := newPyFixture(t, "pip")
	if out, status := x.run(t, "setup.sh"); status != 0 {
		t.Fatalf("setup %d\n%s", status, out)
	}
	for _, code := range []string{"126", "127"} {
		out, status := x.run(t, "audit.sh", "LW_AUDIT_EXIT="+code, "PARAM_AUDIT_MODE=report")
		if status != map[string]int{"126": 126, "127": 127}[code] || !strings.Contains(out, "could not be run") {
			t.Errorf("exit %s of pip-audit in report mode became %d:\n%s", code, status, out)
		}
	}
	// A finding is still only reported in report mode.
	if out, status := x.run(t, "audit.sh", "LW_AUDIT_EXIT=1", "PARAM_AUDIT_MODE=report"); status != 0 {
		t.Errorf("a finding in report mode ended with %d:\n%s", status, out)
	}
}

// pip-audit keeps its cache in the workspace: the cache of the home directory is not writable in a restricted step,
// and an audit that dies for that reason must not be mistaken for a clean one.
func TestPythonAuditKeepsItsCacheInTheWorkspace(t *testing.T) {
	x := newPyFixture(t, "pip")
	if out, status := x.run(t, "setup.sh"); status != 0 {
		t.Fatalf("setup %d\n%s", status, out)
	}
	if out, status := x.run(t, "audit.sh"); status != 0 {
		t.Fatalf("audit %d\n%s", status, out)
	}
	want := "--cache-dir " + filepath.Join(x.proj, ".cache", "pip-audit")
	if !strings.Contains(x.calls(), want) {
		t.Errorf("pip-audit was not told to keep its cache in the workspace (want %q):\n%s", want, x.calls())
	}
}

// The package manager's audit of a project, when the manager is not installed, ends 127 in report mode as well.
func TestNodeAuditThatCannotBeRunIsNeverReportOnly(t *testing.T) {
	root := t.TempDir()
	proj, bin := filepath.Join(root, "project"), filepath.Join(root, "bin")
	for _, d := range []string{proj, bin} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(proj, "package-lock.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"common.sh", "node/audit.sh"} {
		b, err := os.ReadFile(filepath.Join("library", "scripts", name))
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(root, "scripts", name)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A PATH with the shell's tools and no npm.
	for _, tool := range []string{"sh", "dirname", "mkdir", "printf", "echo", "cat"} {
		if p, err := exec.LookPath(tool); err == nil {
			_ = os.Symlink(p, filepath.Join(bin, tool))
		}
	}
	cmd := exec.Command(filepath.Join(bin, "sh"), filepath.Join(root, "scripts", "node", "audit.sh"))
	cmd.Dir = proj
	cmd.Env = []string{"PATH=" + bin, "HOME=" + root, "PARAM_AUDIT_MODE=report"}
	out, err := cmd.CombinedOutput()
	var status int
	if ee, ok := err.(*exec.ExitError); ok {
		status = ee.ExitCode()
	}
	if status != 127 || !strings.Contains(string(out), "could not be run") {
		t.Errorf("a missing npm in report mode ended with %d:\n%s", status, out)
	}
}
