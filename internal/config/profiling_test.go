package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadYAML(t *testing.T, extra string) (*Config, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "launchway.yaml")
	if err := os.WriteFile(p, []byte("listen: 127.0.0.1:0\n"+extra), 0o600); err != nil {
		t.Fatal(err)
	}
	return Load(p)
}

func TestProfilingDefaultsAreOnAndSamplingIsOff(t *testing.T) {
	c, err := loadYAML(t, "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Observability.Profiling.Resolve()
	if err != nil || !s.Enabled || s.MaxSeconds != 60 || s.MutexFraction != 0 || s.BlockRate != 0 || s.MinIntervalSeconds != 5 || s.Listen != "127.0.0.1:9103" {
		t.Fatalf("defaults: %+v, %v", s, err)
	}
}

func TestProfilingSettingsFromFileWinOverEnvironment(t *testing.T) {
	t.Setenv("LAUNCHWAY_PROFILING_MAX_SECONDS", "10")
	t.Setenv("LAUNCHWAY_PROFILING_BLOCK_RATE", "5000")
	c, err := loadYAML(t, "observability:\n  profiling:\n    enabled: false\n    max_seconds: 20\n    mutex_fraction: 100\n")
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Observability.Profiling.Resolve()
	if err != nil || s.Enabled || s.MaxSeconds != 20 || s.MutexFraction != 100 || s.BlockRate != 5000 {
		t.Fatalf("file over environment: %+v, %v", s, err)
	}
}

func TestProfilingSettingsAreValidated(t *testing.T) {
	for _, bad := range []string{"max_seconds: 0", "max_seconds: 301", "mutex_fraction: -1", "block_rate: -5", "min_interval_seconds: -1", "min_interval_seconds: 4000"} {
		if _, err := loadYAML(t, "observability:\n  profiling:\n    "+bad+"\n"); err == nil || !strings.Contains(err.Error(), "observability.profiling") {
			t.Errorf("%s: err = %v, want a message naming observability.profiling", bad, err)
		}
	}
}

// The profiling token is its own: not the metrics token, read from an environment variable, never from the file.
func TestProfilingTokenIsItsOwnVariable(t *testing.T) {
	t.Setenv("LAUNCHWAY_METRICS_TOKEN", "metrics-secret")
	c, err := loadYAML(t, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Observability.Profiling.Token(); got != "" {
		t.Fatalf("with only a metrics token set, the profiling token is %q, want none", got)
	}
	t.Setenv("LAUNCHWAY_PROFILING_TOKEN", "profile-secret")
	if got := c.Observability.Profiling.Token(); got != "profile-secret" {
		t.Errorf("profiling token = %q", got)
	}
	t.Setenv("MY_PROFILE_TOKEN", "named")
	c, err = loadYAML(t, "observability:\n  profiling:\n    token_env: MY_PROFILE_TOKEN\n")
	if err != nil || c.Observability.Profiling.Token() != "named" {
		t.Errorf("token_env: %v, %q", err, c.Observability.Profiling.Token())
	}
	if _, err := loadYAML(t, "observability:\n  profiling:\n    token: literal\n"); err == nil {
		t.Error("a token written in the file must be refused as an unknown key")
	}
}

// A bad LAUNCHWAY_PROFILING_* value stops the server from starting, with a message naming the variable.
func TestBadProfilingEnvironmentRefusesTheServer(t *testing.T) {
	t.Setenv("LAUNCHWAY_PROFILING_MAX_SECONDS", "banana")
	_, err := loadYAML(t, "")
	if err == nil || !strings.Contains(err.Error(), "LAUNCHWAY_PROFILING_MAX_SECONDS") {
		t.Fatalf("err = %v, want a refusal naming the variable", err)
	}
}

// The profiling listener is loopback by default; a non-loopback address is refused at load unless a token is set.
func TestProfilingListenerSettings(t *testing.T) {
	t.Setenv("LAUNCHWAY_PROFILING_TOKEN", "")
	_, err := loadYAML(t, "observability:\n  profiling:\n    listen: 0.0.0.0:9103\n")
	if err == nil || !strings.Contains(err.Error(), "observability.profiling.listen") || !strings.Contains(err.Error(), "loopback") {
		t.Fatalf("open address without a token: err = %v", err)
	}
	t.Setenv("LAUNCHWAY_PROFILING_LISTEN", ":9103")
	if _, err := loadYAML(t, ""); err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Errorf("the environment's open address without a token: err = %v", err)
	}
	t.Setenv("LAUNCHWAY_PROFILING_TOKEN", "tok")
	c, err := loadYAML(t, "")
	if err != nil {
		t.Fatalf("open address with a token: %v", err)
	}
	if s, _ := c.Observability.Profiling.Resolve(); s.Listen != ":9103" {
		t.Errorf("listen = %q", s.Listen)
	}
	if _, err := loadYAML(t, "observability:\n  profiling:\n    listen: nonsense\n"); err == nil {
		t.Error("an address that is not host:port must be refused")
	}
	// Switched off, nothing is listened on, so nothing is refused.
	t.Setenv("LAUNCHWAY_PROFILING_TOKEN", "")
	if _, err := loadYAML(t, "observability:\n  profiling:\n    enabled: false\n    listen: 0.0.0.0:9103\n"); err != nil {
		t.Errorf("profiling off: %v", err)
	}
}

// A token of only blanks is no token: an open address with one still refuses to start.
func TestBlankProfilingTokenIsNoToken(t *testing.T) {
	for _, blank := range []string{" ", "\n", " \t "} {
		t.Setenv("LAUNCHWAY_PROFILING_TOKEN", blank)
		c, err := loadYAML(t, "")
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Observability.Profiling.Token(); got != "" {
			t.Errorf("token %q reads as %q, want none", blank, got)
		}
		_, err = loadYAML(t, "observability:\n  profiling:\n    listen: 0.0.0.0:9103\n")
		if err == nil || !strings.Contains(err.Error(), "loopback") {
			t.Errorf("token %q with an open address: err = %v, want a refusal", blank, err)
		}
	}
	t.Setenv("LAUNCHWAY_PROFILING_TOKEN", " real \n")
	c, _ := loadYAML(t, "")
	if c.Observability.Profiling.Token() != "real" {
		t.Errorf("a token's surrounding blanks are not part of it: %q", c.Observability.Profiling.Token())
	}
}
