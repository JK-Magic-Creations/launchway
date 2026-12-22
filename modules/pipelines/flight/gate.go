package flight

// Gate is what the steps a pending step needs say about it: whether it must go on waiting, may be queued, or can never run.
type Gate int

// The three gates of a pending step.
const (
	// GateWait: a step it needs has not ended, so it waits.
	GateWait Gate = iota
	// GateOpen: every step it needs succeeded, or failed and is allowed to, so it may be queued once its own condition holds.
	GateOpen
	// GateBlocked: a step it needs ended without succeeding (failed, skipped or canceled), so it will never run and is skipped.
	GateBlocked
)

// GateOf decides a pending step from how the latest attempts stand of the steps it needs. A step that needs nothing is open. A
// need that has not ended makes the step wait, whatever the others say, unless another need already ended without succeeding: that
// step is blocked at once and need not wait for the rest.
func GateOf(needs []StepResult) Gate {
	waiting := false
	for _, s := range needs {
		switch s.Status {
		case StepSucceeded:
		case StepFailed:
			if !s.AllowedFailure {
				return GateBlocked
			}
		case StepSkipped, StepCanceled:
			return GateBlocked
		default:
			waiting = true
		}
	}
	if waiting {
		return GateWait
	}
	return GateOpen
}
