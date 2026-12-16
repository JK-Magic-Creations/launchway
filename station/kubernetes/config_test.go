package kubernetes

import (
	"errors"

	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

func TestAConfigThatCannotRunStepsIsRefused(t *testing.T) {
	good := Config{Station: "station-test", Namespace: "launch", MaxTimeout: time.Minute,
		Clock: clock.NewFake(time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)), Pacer: wait.NewFakePacer()}
	cases := map[string]func(c *Config){
		"no Station":                 func(c *Config) { c.Station = "" },
		"a Station that is no label": func(c *Config) { c.Station = "a/b" },
		"no namespace":               func(c *Config) { c.Namespace = "" },
		"no clock":                   func(c *Config) { c.Clock = nil },
		"no timeout cap":             func(c *Config) { c.MaxTimeout = 0 },
		"a cap over a day":           func(c *Config) { c.MaxTimeout = 25 * time.Hour },
		"a negative keep_failed":     func(c *Config) { c.KeepFailed = -time.Second },
		"a bad CPU request":          func(c *Config) { c.CPU = "lots" },
	}
	for name, mod := range cases {
		c := good
		mod(&c)
		// A quantity is read when the executor is built, so a bad one is refused there.
		if cfg, err := withDefaults(c); err == nil {
			if _, err := newExecutor(cfg, nil, nil); err == nil {
				t.Errorf("%s: accepted", name)
			}
		}
	}
	if _, err := withDefaults(good); err != nil {
		t.Fatalf("the good configuration: %v", err)
	}
}

func TestAStepThatIsNotWellFormedIsRefused(t *testing.T) {
	good := stepOf(t, "true")
	cases := map[string]func(s *agent.Step){
		"no commands":                       func(s *agent.Step) { s.Commands = nil },
		"a relative path":                   func(s *agent.Step) { s.Workspace = "rel" },
		"a bad env name":                    func(s *agent.Step) { s.Env = []string{"1X=y"} },
		"an env with no =":                  func(s *agent.Step) { s.Env = []string{"NOVALUE"} },
		"a workspace name that is no label": func(s *agent.Step) { s.Workspace = "/tmp/has space" },
	}
	for name, mod := range cases {
		s := good
		mod(&s)
		if err := checkStep(s); !errors.Is(err, ErrStep) {
			t.Errorf("%s: err %v, want ErrStep", name, err)
		}
	}
	if err := checkStep(good); err != nil {
		t.Fatalf("a well-formed step: %v", err)
	}
}
