package flight

// Gate is what the steps before a pending step say about it.
type Gate int

// The gates of a pending step.
const (
	// GateWait: something it waits for has not ended.
	GateWait Gate = iota
	// GateOpen: it may be queued once its own condition holds.
	GateOpen
	// GateBlocked: a step it needs ended without succeeding, or something before that one did, so it will never run and is skipped.
	GateBlocked
	// GateIdle: it runs only after a failure, and nothing before it failed, so it is skipped.
	GateIdle
)

// The words for what a step runs after, when that is not the success of everything before it.
const (
	AfterFailed = "failed"
	AfterAlways = "always"
)

// Standing is how a step and everything before it stand, as a step that needs it sees them.
type Standing struct {
	// Final says the step has ended, and Ended that everything before it has too: a step is skipped as soon as one of its needs did not
	// succeed, while others may still run.
	Final, Ended bool
	// Failed says that it or something before it failed, with leave or without.
	Failed bool
	// Passed says that what needs it may run.
	Passed bool
}

// StandingOf is how a step stands that runs after what is said (empty for success), from its own latest attempt and from how the steps it needs
// stand. A failure that is allowed passes. A step that runs after a failure, or always, stands for what is before it as well: it passes only
// when that did, so a clean-up that succeeded opens nothing behind a failure; and when it was skipped it had nothing to do, which stops nothing.
func StandingOf(after string, r StepResult, needs []Standing) Standing {
	s := Standing{Final: r.Status.Final(), Failed: r.Status == StepFailed, Passed: r.Status == StepSucceeded || r.Status == StepFailed && r.AllowedFailure}
	s.Ended = s.Final
	if after != "" && r.Status == StepSkipped {
		s.Passed = true
	}
	for _, n := range needs {
		s.Ended = s.Ended && n.Ended
		s.Failed = s.Failed || n.Failed
		s.Passed = s.Passed && (after == "" || n.Passed)
	}
	return s
}

// GateOf decides a pending step from how the steps it needs stand. One that needs nothing is open. A step that waits for success is blocked as
// soon as one need ended without passing and need not wait for the rest. One that runs after a failure, or always, waits until everything before
// it has ended, so that a clean-up never runs beside what it cleans up after.
func GateOf(after string, needs []Standing) Gate {
	waiting, failed := false, false
	for _, n := range needs {
		switch {
		case after == "" && n.Final && !n.Passed:
			return GateBlocked
		case after == "" && !n.Final, after != "" && !n.Ended:
			waiting = true
		}
		failed = failed || n.Failed
	}
	switch {
	case waiting:
		return GateWait
	case after == AfterFailed && !failed:
		return GateIdle
	}
	return GateOpen
}
