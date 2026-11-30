package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Profiling is on by default and writes nothing into the pods' environment; the values that change it become
// the environment variables the server and the Runner read; a wrong value is refused by the schema.
func TestChartProfilingSettings(t *testing.T) {
	out, failed := helmOut(t, "")
	if failed {
		t.Fatal(out)
	}
	if strings.Contains(out, "LAUNCHWAY_PROFILING_") {
		t.Errorf("the default render sets profiling variables:\n%s", out)
	}
	out, failed = helmOut(t, "metrics: { profiling: { enabled: false, maxSeconds: 20, mutexFraction: 100, blockRate: 10000 } }\n")
	if failed {
		t.Fatal(out)
	}
	for _, want := range []string{"LAUNCHWAY_PROFILING_ENABLED", "LAUNCHWAY_PROFILING_MAX_SECONDS", "LAUNCHWAY_PROFILING_MUTEX_FRACTION", "LAUNCHWAY_PROFILING_BLOCK_RATE"} {
		if !strings.Contains(out, want) {
			t.Errorf("the render lacks %s", want)
		}
	}
	for _, bad := range []string{"maxSeconds: 0", "maxSeconds: 301", "mutexFraction: -1", "blockRate: -1", "enabled: maybe"} {
		if out, failed := helmOut(t, "metrics: { profiling: { "+bad+" } }\n"); !failed {
			t.Errorf("%s must be refused:\n%s", bad, out)
		}
	}
}

func TestRunnerChartProfilingSettings(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("needs helm")
	}
	render := func(values string) (string, bool) {
		vf := filepath.Join(t.TempDir(), "values.yaml")
		if err := os.WriteFile(vf, []byte(values), 0o600); err != nil {
			t.Fatal(err)
		}
		b, err := exec.Command("helm", "template", "t", "../../deploy/helm/launchway-runner", "-f", "../../deploy/helm/launchway-runner/examples/remote.yaml", "-f", vf).CombinedOutput()
		return string(b), err != nil
	}
	if out, failed := render(""); failed || strings.Contains(out, "LAUNCHWAY_PROFILING_") {
		t.Fatalf("default (failed %v):\n%s", failed, out)
	}
	out, failed := render("metrics: { profiling: { enabled: false, maxSeconds: 20, mutexFraction: 100, blockRate: 10000 } }\n")
	if failed {
		t.Fatal(out)
	}
	for _, want := range []string{"LAUNCHWAY_PROFILING_ENABLED", "LAUNCHWAY_PROFILING_MAX_SECONDS", "LAUNCHWAY_PROFILING_MUTEX_FRACTION", "LAUNCHWAY_PROFILING_BLOCK_RATE"} {
		if !strings.Contains(out, want) {
			t.Errorf("the render lacks %s", want)
		}
	}
	if out, failed := render("metrics: { profiling: { maxSeconds: 0 } }\n"); !failed {
		t.Errorf("maxSeconds: 0 must be refused:\n%s", out)
	}
}
