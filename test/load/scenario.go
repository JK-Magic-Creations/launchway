package load

import (
	"fmt"
	"time"
)

// Scenario says what load to make.
type Scenario struct {
	Name     string        `json:"name"`
	Stations int           `json:"stations"`         // fake Stations polling for work
	Runs     int           `json:"runs"`             // runs to start; for steady, the most to start (0: no limit)
	Steps    int           `json:"steps"`            // steps in the pipeline, one after the other
	Rate     float64       `json:"rate_per_second"`  // runs started per second; 0 starts them all at once
	Lines    int           `json:"lines_per_second"` // log lines each running step emits per second
	StepTime time.Duration `json:"step_duration"`    // how long a step "runs"
	Duration time.Duration `json:"duration"`         // idle-stations and steady: how long to hold the load
	PollWait time.Duration `json:"poll_wait"`        // how long a lease call waits at the server; the real Station asks 25s
	Timeout  time.Duration `json:"timeout"`          // the longest to wait for the runs to finish after the last was started
	// Images is how many different images the steps use (0 or 1: all steps use one); WarmEvery is how often each
	// Station asks the server for the images to keep ready, as a Station with warm.images on does (0: never).
	Images    int           `json:"images"`
	WarmEvery time.Duration `json:"warm_every"`
}

// Presets are the named scenarios. Flags override any of their values.
func Presets() map[string]Scenario {
	return map[string]Scenario{
		// Stations with no work: only the poll load of the long polls and nothing else.
		"idle-stations": {Name: "idle-stations", Stations: 50, Steps: 1, Duration: 30 * time.Second, PollWait: 25 * time.Second},
		// Every run starts at once.
		"burst": {Name: "burst", Stations: 50, Runs: 100, Steps: 3, Lines: 1, StepTime: 2 * time.Second, PollWait: 25 * time.Second, Timeout: 5 * time.Minute},
		// Steps that write much output.
		"log-heavy": {Name: "log-heavy", Stations: 50, Runs: 50, Steps: 3, Lines: 200, StepTime: 10 * time.Second, PollWait: 25 * time.Second, Timeout: 5 * time.Minute},
		// A rate of new runs for a time.
		"steady": {Name: "steady", Stations: 50, Runs: 0, Steps: 3, Rate: 5, Lines: 5, StepTime: 5 * time.Second, Duration: time.Minute, PollWait: 25 * time.Second, Timeout: 2 * time.Minute},
	}
}

// Validate checks that the scenario can be run.
func (s Scenario) Validate() error {
	switch {
	case s.Stations < 1:
		return fmt.Errorf("stations must be at least 1")
	case s.Name == "idle-stations":
		if s.Duration <= 0 {
			return fmt.Errorf("idle-stations needs a duration")
		}
		return nil
	case s.Steps < 1:
		return fmt.Errorf("steps must be at least 1")
	case s.Name == "steady" && (s.Rate <= 0 || s.Duration <= 0):
		return fmt.Errorf("steady needs a rate and a duration")
	case s.Name != "steady" && s.Runs < 1:
		return fmt.Errorf("runs must be at least 1")
	case s.PollWait <= 0:
		return fmt.Errorf("poll wait must be positive")
	}
	return nil
}

// Pipeline is the pipeline file the harness's local project has: Steps steps
// that run one after the other. The Stations run none of it.
func (s Scenario) Pipeline() string {
	out := "pipeline: load\non:\n  push: { branches: [main] }\nsteps:\n"
	for i := 1; i <= max(s.Steps, 1); i++ {
		out += fmt.Sprintf("  step%d:\n    image: docker.io/library/alpine:3.%d\n    run: echo load\n", i, 22+(i-1)%max(s.Images, 1))
		if i > 1 {
			out += fmt.Sprintf("    needs: step%d\n", i-1)
		}
	}
	return out
}
