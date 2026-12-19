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

// flightMoves are the moves of a Flight. A queued Flight starts running when its first step begins, ends failed when its definition
// cannot be planned, and ends canceled when it is canceled before any step ran; a running Flight ends in any of the three. A
// Flight that is queued does not end succeeded: it runs first.
var flightMoves = map[Status][]Status{
	Queued:  {Running, Failed, Canceled},
	Running: {Succeeded, Failed, Canceled},
}

// stepMoves are the moves of a step attempt. A pending step waits for its needs: it is queued when they are met, skipped when they
// cannot be or its condition is false, failed when it cannot be made ready and canceled with its Flight. A queued step is claimed by
// a Station, and goes back to queued when the Station hands it back before it began. A claimed step begins running, ends when the
// Station reports its end before it began, or is canceled. A running step ends in any of the three.
var stepMoves = map[StepStatus][]StepStatus{
	StepPending: {StepQueued, StepSkipped, StepFailed, StepCanceled},
	StepQueued:  {StepClaimed, StepCanceled},
	StepClaimed: {StepRunning, StepQueued, StepSucceeded, StepFailed, StepCanceled},
	StepRunning: {StepSucceeded, StepFailed, StepCanceled},
}

// CanMove says a Flight may move from one status to another.
func CanMove(from, to Status) bool {
	for _, t := range flightMoves[from] {
		if t == to {
			return true
		}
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

// CanMoveStep says a step attempt may move from one status to another.
func CanMoveStep(from, to StepStatus) bool {
	for _, t := range stepMoves[from] {
		if t == to {
			return true
		}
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

// Outcome is what a Flight's steps say about the Flight: the status it ends in, and whether it ends at all. The latest attempt of
// each step is given. A step still open leaves the Flight open. Once every step has ended the Flight is failed if any step failed,
// else canceled if any was canceled, else succeeded. A skipped step counts as done. A Flight with no step has no outcome.
func Outcome(steps []StepStatus) (Status, bool) {
	if len(steps) == 0 {
		return "", false
	}
	failed, canceled := false, false
	for _, s := range steps {
		switch s {
		case StepSucceeded, StepSkipped:
		case StepFailed:
			failed = true
		case StepCanceled:
			canceled = true
		default:
			return "", false
		}
	}
	switch {
	case failed:
		return Failed, true
	case canceled:
		return Canceled, true
	}
	return Succeeded, true
}

// The reasons a queued Flight waits, as the code kept in its row.
const (
	// WaitDefinitionPending: a Station has not yet read the definition at the Flight's ref.
	WaitDefinitionPending = "definition_pending"
	// WaitNoStation: the steps are planned and no Station of the pool has claimed one.
	WaitNoStation = "no_station"
)

// WaitSentence says in words why a Flight waits, for a person who reads the API. An unknown code is returned as it is.
func WaitSentence(reason string) string {
	switch reason {
	case WaitDefinitionPending:
		return "Waiting for a Station of the pool to read the definition at the ref."
	case WaitNoStation:
		return "The steps are planned and wait for a Station of the pool to claim one."
	}
	return reason
}
