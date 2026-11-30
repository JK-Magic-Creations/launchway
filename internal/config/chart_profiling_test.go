package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Profiling is on by default, on the pod's loopback address: the default render exposes nothing new (no variable,
// no port 9103, no Service or NetworkPolicy change) and carries no profiling token. The values that change it
// become the environment variables the server and the Runner read, the token only from a Secret; a wrong value
// is refused by the schema.
func TestChartProfilingSettings(t *testing.T) {
	out, failed := helmOut(t, "")
	if failed {
		t.Fatal(out)
	}
	for _, no := range []string{"LAUNCHWAY_PROFILING_", "9103", "profiling"} {
		if strings.Contains(strings.ToLower(out), strings.ToLower(no)) {
			t.Errorf("the default render mentions %q:\n%s", no, out)
		}
	}
	out, failed = helmOut(t, "profiling: { enabled: false, listen: '0.0.0.0:9103', maxSeconds: 20, mutexFraction: 100, blockRate: 10000, minIntervalSeconds: 9, token: { existingSecret: prof-token, existingSecretKey: k } }\n")
	if failed {
		t.Fatal(out)
	}
	for _, want := range []string{"LAUNCHWAY_PROFILING_ENABLED", "LAUNCHWAY_PROFILING_LISTEN", "LAUNCHWAY_PROFILING_MAX_SECONDS", "LAUNCHWAY_PROFILING_MUTEX_FRACTION", "LAUNCHWAY_PROFILING_BLOCK_RATE", "LAUNCHWAY_PROFILING_MIN_INTERVAL_SECONDS", "name: LAUNCHWAY_PROFILING_TOKEN", "name: prof-token", "key: k"} {
		if !strings.Contains(out, want) {
			t.Errorf("the render lacks %s", want)
		}
	}
	for _, bad := range []string{"maxSeconds: 0", "maxSeconds: 301", "mutexFraction: -1", "blockRate: -1", "enabled: maybe", "minIntervalSeconds: 4000", "token: { existingSecretKey: '' }"} {
		if out, failed := helmOut(t, "profiling: { "+bad+" }\n"); !failed {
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
	if out, failed := render(""); failed || strings.Contains(out, "LAUNCHWAY_PROFILING_") || strings.Contains(out, "9103") {
		t.Fatalf("default (failed %v):\n%s", failed, out)
	}
	out, failed := render("profiling: { enabled: false, listen: '0.0.0.0:9103', maxSeconds: 20, mutexFraction: 100, blockRate: 10000, minIntervalSeconds: 9, token: { existingSecret: prof-token } }\n")
	if failed {
		t.Fatal(out)
	}
	for _, want := range []string{"LAUNCHWAY_PROFILING_ENABLED", "LAUNCHWAY_PROFILING_LISTEN", "LAUNCHWAY_PROFILING_MAX_SECONDS", "LAUNCHWAY_PROFILING_MUTEX_FRACTION", "LAUNCHWAY_PROFILING_BLOCK_RATE", "LAUNCHWAY_PROFILING_MIN_INTERVAL_SECONDS", "name: LAUNCHWAY_PROFILING_TOKEN", "name: prof-token"} {
		if !strings.Contains(out, want) {
			t.Errorf("the render lacks %s", want)
		}
	}
	if out, failed := render("profiling: { maxSeconds: 0 }\n"); !failed {
		t.Errorf("maxSeconds: 0 must be refused:\n%s", out)
	}
}
