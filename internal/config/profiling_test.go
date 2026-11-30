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
	if err != nil || !s.Enabled || s.MaxSeconds != 60 || s.MutexFraction != 0 || s.BlockRate != 0 {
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
	for _, bad := range []string{"max_seconds: 0", "max_seconds: 301", "mutex_fraction: -1", "block_rate: -5"} {
		if _, err := loadYAML(t, "observability:\n  profiling:\n    "+bad+"\n"); err == nil || !strings.Contains(err.Error(), "observability.profiling") {
			t.Errorf("%s: err = %v, want a message naming observability.profiling", bad, err)
		}
	}
}
