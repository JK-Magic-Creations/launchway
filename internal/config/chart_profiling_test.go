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
	if out, failed := render("profiling: { listen: '0.0.0.0:9103' }\n"); !failed || !strings.Contains(out, "profiling.token.existingSecret") {
		t.Errorf("an open address with no token must fail the render (failed %v):\n%s", failed, out)
	}
	if out, failed := render("profiling: { maxSeconds: 0 }\n"); !failed {
		t.Errorf("maxSeconds: 0 must be refused:\n%s", out)
	}
}

// A listen address that is not loopback with no Secret for a token cannot start in the pod, so the chart
// refuses to render it, with a message saying what to do.
func TestChartRefusesAnOpenProfilingListenerWithoutAToken(t *testing.T) {
	out, failed := helmOut(t, "profiling: { listen: '0.0.0.0:9103' }\n")
	if !failed || !strings.Contains(out, "profiling.token.existingSecret") || !strings.Contains(out, "loopback") {
		t.Fatalf("an open address with no token must fail the render with a clear message (failed %v):\n%s", failed, out)
	}
	for _, listen := range []string{":9103", "10.0.0.5:9103", "[::]:9103"} {
		if _, failed := helmOut(t, "profiling: { listen: '"+listen+"' }\n"); !failed {
			t.Errorf("%s with no token must fail", listen)
		}
	}
	for name, v := range map[string]string{
		"with a token":         "profiling: { listen: '0.0.0.0:9103', token: { existingSecret: prof } }\n",
		"loopback, other port": "profiling: { listen: '127.0.0.1:9200' }\n",
		"switched off":         "profiling: { enabled: false, listen: '0.0.0.0:9103' }\n",
		"default":              "",
	} {
		if out, failed := helmOut(t, v); failed {
			t.Errorf("%s must render:\n%s", name, out)
		}
	}
}
