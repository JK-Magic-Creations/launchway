// Package flight is the state machine of a Flight and of its steps: the statuses, the moves between them, the outcome a Flight takes
// from its steps and the reasons a Flight waits. It holds no state and reads nothing: every change of a status in the module goes
// through Move or MoveStep, so one place says which moves exist.
package flight

import (
	"errors"
	"fmt"
)

// Status is the status of a Flight.
type Status string

// The five statuses of a Flight. A Flight is queued until a step begins, running while any step is open, and ends in one of the
// three final statuses.
const (
	Queued    Status = "queued"
	Running   Status = "running"
	Succeeded Status = "succeeded"
	Failed    Status = "failed"
	Canceled  Status = "canceled"
)

// Statuses are the five statuses of a Flight.
func Statuses() []Status { return []Status{Queued, Running, Succeeded, Failed, Canceled} }

// Final says the Flight has ended. A final Flight leaves its status only through a resume, which the platform does not offer yet, so
// no move leaves it.
func (s Status) Final() bool { return s == Succeeded || s == Failed || s == Canceled }

// Open says the Flight has not ended.
func (s Status) Open() bool { return s == Queued || s == Running }

// Valid says s is one of the five statuses.
func (s Status) Valid() bool {
	switch s {
	case Queued, Running, Succeeded, Failed, Canceled:
		return true
	}
	return false
}

// StepStatus is the status of one attempt of a step.
type StepStatus string

// The eight statuses of a step attempt.
const (
	StepPending   StepStatus = "pending"
	StepQueued    StepStatus = "queued"
	StepClaimed   StepStatus = "claimed"
	StepRunning   StepStatus = "running"
	StepSucceeded StepStatus = "succeeded"
	StepFailed    StepStatus = "failed"
	StepSkipped   StepStatus = "skipped"
	StepCanceled  StepStatus = "canceled"
)

// StepStatuses are the eight statuses of a step attempt.
func StepStatuses() []StepStatus {
	return []StepStatus{StepPending, StepQueued, StepClaimed, StepRunning, StepSucceeded, StepFailed, StepSkipped, StepCanceled}
}

// Final says the attempt has ended: no move leaves a final status.
func (s StepStatus) Final() bool {
	return s == StepSucceeded || s == StepFailed || s == StepSkipped || s == StepCanceled
}

// Open says the attempt has not ended.
func (s StepStatus) Open() bool { return s.Valid() && !s.Final() }

// Valid says s is one of the eight statuses.
func (s StepStatus) Valid() bool {
	for _, v := range StepStatuses() {
		if s == v {
			return true
		}
	}
	return false
}

// ErrIllegal is wrapped by the refusal of a move the state machine does not have.
var ErrIllegal = errors.New("flight: the status cannot move that way")

// CanMove says a Flight may move from one status to another. A queued Flight starts running when its first step begins, ends failed
// when its definition cannot be planned, and ends canceled when it is canceled before any step ran, and ends succeeded
// at once when every step was skipped and none ever ran; a running Flight ends in any of the three. No move leaves a final status.
func CanMove(from, to Status) bool {
	switch from {
	case Queued:
		return to == Running || to == Succeeded || to == Failed || to == Canceled
	case Running:
		return to == Succeeded || to == Failed || to == Canceled
	}
	return false
}

// Move checks a move of a Flight and returns the status it ends in; an illegal move is an error that wraps ErrIllegal.
func Move(from, to Status) (Status, error) {
	if !from.Valid() || !to.Valid() || !CanMove(from, to) {
		return from, fmt.Errorf("%w: a Flight cannot go from %q to %q", ErrIllegal, from, to)
	}
	return to, nil
}

// CanMoveStep says a step attempt may move from one status to another. A pending step waits for its needs: it is queued when they are
// met, skipped when they cannot be or its condition is false, failed when it cannot be made ready and canceled with its Flight. A queued
// step is claimed by a Station, fails when it is refused before any claim (no Station can run it), or is canceled. A claimed step begins running, goes back to queued when the Station hands it back before
// it began, ends when the Station reports its end before it began, or is canceled. A running step ends in any of the three. No move
// leaves a final status.
func CanMoveStep(from, to StepStatus) bool {
	switch from {
	case StepPending:
		return to == StepQueued || to == StepSkipped || to == StepFailed || to == StepCanceled
	case StepQueued:
		return to == StepClaimed || to == StepFailed || to == StepCanceled
	case StepClaimed:
		return to == StepRunning || to == StepQueued || to.Final() && to != StepSkipped
	case StepRunning:
		return to == StepSucceeded || to == StepFailed || to == StepCanceled
	}
	return false
}

// MoveStep checks a move of a step attempt and returns the status it ends in; an illegal move is an error that wraps ErrIllegal.
func MoveStep(from, to StepStatus) (StepStatus, error) {
	if !from.Valid() || !to.Valid() || !CanMoveStep(from, to) {
		return from, fmt.Errorf("%w: a step cannot go from %q to %q", ErrIllegal, from, to)
	}
	return to, nil
}

// StepResult is what one step says of the Flight: the status of its latest attempt, and whether a failure of it is allowed (the step is
// declared to let the Flight go on when it fails).
type StepResult struct {
	Status         StepStatus
	AllowedFailure bool
}

// Outcome is what a Flight's steps say about the Flight: the status it ends in, and whether it ends at all. The latest attempt of
// each step is given. A step still open leaves the Flight open. Once every step has ended the Flight is canceled if a cancel
// ended any of them, else failed if any step failed whose failure is not allowed, else succeeded. A skipped step, and a failed step whose failure is
// allowed, count as done. A Flight with no step has no outcome.
func Outcome(steps []StepResult) (Status, bool) {
	if len(steps) == 0 {
		return "", false
	}
	failed, canceled := false, false
	for _, s := range steps {
		switch s.Status {
		case StepSucceeded, StepSkipped:
		case StepFailed:
			failed = failed || !s.AllowedFailure
		case StepCanceled:
			canceled = true
		default:
			return "", false
		}
	}
	switch {
	case canceled:
		return Canceled, true
	case failed:
		return Failed, true
	}
	return Succeeded, true
}

// The reasons a queued Flight waits, as the code kept in its row.
const (
	// WaitDefinitionPending: a Station has not yet read the definition at the Flight's ref.
	WaitDefinitionPending = "definition_pending"
	// WaitNoStation: the steps are planned and no Station of the pool has claimed one.
	WaitNoStation = "no_station"
	// WaitOlderStopping: the steps are planned, and the Flight of an older push that this one replaces has not ended.
	WaitOlderStopping = "older_stopping"
	// WaitGitServer: the Git server did not answer when a Station read the definition, which is read again after a pause.
	WaitGitServer = "git_unreachable"
	// WaitGitRef: the Git server did not say whether the commit is still on its ref when a Station read a step with secrets, which is held back.
	WaitGitRef = "git_unconfirmed"
)

// WaitSentence says in words why a Flight waits, for a person who reads the API. An unknown code is returned as it is.
func WaitSentence(reason string) string {
	switch reason {
	case WaitDefinitionPending:
		return "Waiting for a Station of the pool to read the definition at the ref."
	case WaitNoStation:
		return "The steps are planned and wait for a Station of the pool to claim one."
	case WaitGitServer:
		return "The Git server did not answer when a Station read the definition. It is read again after a pause."
	case WaitGitRef:
		return "The Git server did not say whether the commit is still on its ref, which decides whether a step may use secrets. The step is read again."
	case WaitOlderStopping:
		return "Waiting for the Flights of older pushes to this branch to end: this one replaces them, and does not run beside them."
	}
	return reason
}
