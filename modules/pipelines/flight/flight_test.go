package flight_test

import (
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

// allowedFlight lists every move a Flight has, and no other: the table is written out in full so a change of the machine shows here.
var allowedFlight = map[[2]flight.Status]bool{
	{flight.Queued, flight.Running}:    true,
	{flight.Queued, flight.Failed}:     true,
	{flight.Queued, flight.Canceled}:   true,
	{flight.Running, flight.Succeeded}: true,
	{flight.Running, flight.Failed}:    true,
	{flight.Running, flight.Canceled}:  true,
}

var allowedStep = map[[2]flight.StepStatus]bool{
	{flight.StepPending, flight.StepQueued}:    true,
	{flight.StepPending, flight.StepSkipped}:   true,
	{flight.StepPending, flight.StepFailed}:    true,
	{flight.StepPending, flight.StepCanceled}:  true,
	{flight.StepQueued, flight.StepClaimed}:    true,
	{flight.StepQueued, flight.StepCanceled}:   true,
	{flight.StepClaimed, flight.StepRunning}:   true,
	{flight.StepClaimed, flight.StepQueued}:    true,
	{flight.StepClaimed, flight.StepSucceeded}: true,
	{flight.StepClaimed, flight.StepFailed}:    true,
	{flight.StepClaimed, flight.StepCanceled}:  true,
	{flight.StepRunning, flight.StepSucceeded}: true,
	{flight.StepRunning, flight.StepFailed}:    true,
	{flight.StepRunning, flight.StepCanceled}:  true,
}

// Every pair of statuses is tried: the moves the table names are made, every other pair is refused with ErrIllegal and leaves the status
// where it was. A final status leaves through no move, not to itself either.
func TestTheStateMachineAllowsOnlyItsTransitions(t *testing.T) {
	for _, from := range flight.Statuses() {
		for _, to := range flight.Statuses() {
			got, err := flight.Move(from, to)
			if allowedFlight[[2]flight.Status{from, to}] {
				if err != nil || got != to {
					t.Errorf("%s to %s: %v, %v", from, to, got, err)
				}
				continue
			}
			if !errors.Is(err, flight.ErrIllegal) || got != from {
				t.Errorf("%s to %s should be refused: %v, %v", from, to, got, err)
			}
			if flight.CanMove(from, to) {
				t.Errorf("CanMove says %s to %s is allowed", from, to)
			}
		}
	}
}

// A final status leaves through no move and is not open; every other status is open.
func TestAFinalFlightLeavesThroughNoMove(t *testing.T) {
	for _, s := range flight.Statuses() {
		if s.Final() == s.Open() {
			t.Errorf("%s is final and open together or neither", s)
		}
		if s.Final() {
			for _, to := range flight.Statuses() {
				if flight.CanMove(s, to) {
					t.Errorf("a final Flight %s leaves to %s", s, to)
				}
			}
		}
	}
}

// A status the machine does not know is refused as a start and as an end.
func TestAnUnknownFlightStatusIsRefused(t *testing.T) {
	if _, err := flight.Move("paused", flight.Running); !errors.Is(err, flight.ErrIllegal) {
		t.Errorf("an unknown status: %v", err)
	}
	if _, err := flight.Move(flight.Queued, "paused"); !errors.Is(err, flight.ErrIllegal) {
		t.Errorf("a move to an unknown status: %v", err)
	}
}

// The same for the steps: every pair of the eight statuses, and no final status leaves.
func TestTheStepStateMachineAllowsOnlyItsTransitions(t *testing.T) {
	for _, from := range flight.StepStatuses() {
		for _, to := range flight.StepStatuses() {
			got, err := flight.MoveStep(from, to)
			if allowedStep[[2]flight.StepStatus{from, to}] {
				if err != nil || got != to {
					t.Errorf("%s to %s: %v, %v", from, to, got, err)
				}
				continue
			}
			if !errors.Is(err, flight.ErrIllegal) || got != from {
				t.Errorf("%s to %s should be refused: %v, %v", from, to, got, err)
			}
		}
		if from.Final() {
			for _, to := range flight.StepStatuses() {
				if flight.CanMoveStep(from, to) {
					t.Errorf("a final step %s leaves to %s", from, to)
				}
			}
		}
	}
	if _, err := flight.MoveStep("waiting", flight.StepQueued); !errors.Is(err, flight.ErrIllegal) {
		t.Errorf("an unknown status: %v", err)
	}
}

// The outcome of the steps is failed when any failed, else canceled when any was canceled, else succeeded, and a Flight with a step
// still open or with no step has none yet. A skipped step is done.
func TestTheFlightOutcomeIsFailedThenCanceledThenSucceeded(t *testing.T) {
	const (
		ok, bad, stop, skip = flight.StepSucceeded, flight.StepFailed, flight.StepCanceled, flight.StepSkipped
	)
	for _, c := range []struct {
		name  string
		steps []flight.StepStatus
		want  flight.Status
		done  bool
	}{
		{"all succeeded", []flight.StepStatus{ok, ok}, flight.Succeeded, true},
		{"a skipped step is done", []flight.StepStatus{ok, skip}, flight.Succeeded, true},
		{"only skipped", []flight.StepStatus{skip}, flight.Succeeded, true},
		{"one failed", []flight.StepStatus{ok, bad, ok}, flight.Failed, true},
		{"one canceled", []flight.StepStatus{ok, stop}, flight.Canceled, true},
		{"failed beats canceled", []flight.StepStatus{stop, bad, ok}, flight.Failed, true},
		{"failed with a skipped downstream", []flight.StepStatus{bad, skip}, flight.Failed, true},
		{"a pending step", []flight.StepStatus{ok, flight.StepPending}, "", false},
		{"a queued step", []flight.StepStatus{bad, flight.StepQueued}, "", false},
		{"a claimed step", []flight.StepStatus{stop, flight.StepClaimed}, "", false},
		{"a running step", []flight.StepStatus{ok, flight.StepRunning}, "", false},
		{"no steps", nil, "", false},
		{"an unknown status", []flight.StepStatus{ok, "waiting"}, "", false},
	} {
		got, done := flight.Outcome(c.steps)
		if got != c.want || done != c.done {
			t.Errorf("%s: %q, %v, want %q, %v", c.name, got, done, c.want, c.done)
		}
	}
}

// Every reason has a sentence, and a code that is not one is given back as it was.
func TestEveryWaitReasonHasASentence(t *testing.T) {
	for _, r := range []string{flight.WaitDefinitionPending, flight.WaitNoStation} {
		if s := flight.WaitSentence(r); s == r || s == "" {
			t.Errorf("%s has no sentence: %q", r, s)
		}
	}
	if got := flight.WaitSentence("unknown_reason"); got != "unknown_reason" {
		t.Errorf("an unknown code: %q", got)
	}
}
