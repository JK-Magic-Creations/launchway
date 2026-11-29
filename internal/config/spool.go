package config

import (
	"errors"
	"fmt"
	"github.com/jk-magic-creations/launchway/internal/executor"
	"time"
)

// Defaults of the runner's spool (see internal/runner/spool.go).
const (
	DefaultSpoolMiB = 256
	DefaultSpoolAge = 15 * time.Minute
)

// SpoolConfig bounds what a runner keeps on its own disk while the server
// cannot be reached (see internal/runner/spool.go). Zero means the default.
type SpoolConfig struct {
	MaxMiB int    `yaml:"max_mib"` // MiB of log lines kept per step; the oldest are dropped, with a marker; default 256
	MaxAge string `yaml:"max_age"` // how old a spooled log line may be; default 15m
}

// Check reports a setting that cannot be used.
func (s SpoolConfig) Check() error {
	if s.MaxMiB < 0 || s.MaxMiB > 1<<20 {
		return errors.New("spool.max_mib must be between 0 and 1048576")
	}
	if _, err := s.age(); err != nil {
		return err
	}
	return nil
}

func (s SpoolConfig) age() (time.Duration, error) {
	if s.MaxAge == "" {
		return DefaultSpoolAge, nil
	}
	d, err := time.ParseDuration(s.MaxAge)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("spool.max_age: %q is not a duration such as 15m", s.MaxAge)
	}
	return d, nil
}

// Bytes is the size bound in bytes.
func (s SpoolConfig) Bytes() int64 {
	if s.MaxMiB <= 0 {
		return DefaultSpoolMiB << 20
	}
	return int64(s.MaxMiB) << 20
}

// Age is the age bound; the default if the setting is unusable (Check says so).
func (s SpoolConfig) Age() time.Duration {
	d, err := s.age()
	if err != nil {
		return DefaultSpoolAge
	}
	return d
}

// CheckLimits checks the limits a runner is configured with.
func (s RunnerSettings) CheckLimits() error {
	_, err := s.Reports.Limits()
	if err != nil {
		err = fmt.Errorf("runner.%w", err)
	}
	return errors.Join(err, s.Spool.Check(), s.CheckTools())
}

// CheckTools checks the tools a runner is configured to place: known names, listed once, and not on the host
// executor or with one pod for a whole run, which cannot end a step's processes with the step.
func (s RunnerSettings) CheckTools() error {
	if len(s.Tools) == 0 {
		return nil
	}
	if err := executor.CheckToolNames(s.Tools); err != nil {
		return err
	}
	switch {
	case s.Executor == "host":
		return errors.New("tools cannot be placed by the host executor: it runs steps as processes of the runner, with no container")
	case (s.Executor == "kubernetes" || s.Executor == "k8s") && s.Kubernetes.Pod == executor.PodPerRun:
		return errors.New("tools need kubernetes.pod: per-step (with per-run, a step's processes outlive the step in the Flight's pod)")
	}
	return nil
}
