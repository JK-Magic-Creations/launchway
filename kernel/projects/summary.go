package projects

import (
	"time"

	"github.com/google/uuid"
)

// The statuses a run ends in, as a report names them.
const (
	runSucceeded = "succeeded"
	runFailed    = "failed"
	runCanceled  = "canceled"
)

// Report is what a module says of one run of a resource: that it started (no status) or how it ended.
type Report struct {
	RunID  uuid.UUID
	Number int64
	// Status is empty while the run goes on. A run that was replaced by a newer one is reported canceled.
	Status string
	// OnDefaultBranch says the run was at the default branch: only those say whether the resource is failing.
	OnDefaultBranch bool
	// Tolerated says a step failed that the definition lets the run go on after.
	Tolerated bool
	At        time.Time
}

// workState is what a resource's reports add up to.
type workState struct {
	LastRunID     uuid.UUID
	LastRunNumber int64
	LastRunStatus string
	LastRunAt     time.Time
	// Decided is the number of the run that last said whether the default branch is failing.
	Decided      int64
	IsFailing    bool
	HasTolerated bool
}

// dayCount is what one report adds to the runs of its day.
type dayCount struct{ Runs, Failed int }

// after is the state with a report applied, and what the report adds to the day it ended. The number of a run orders the reports, so
// one that arrives late never replaces what a newer run said. A run that was canceled, or replaced, says nothing about whether the
// resource is failing: it neither marks it nor clears it.
func (s workState) after(r Report) (workState, dayCount) {
	// A run's start that is read after its end says nothing.
	late := r.Status == "" && r.Number == s.LastRunNumber && s.LastRunStatus != ""
	if r.Number >= s.LastRunNumber && !late {
		s.LastRunID, s.LastRunNumber, s.LastRunStatus, s.LastRunAt = r.RunID, r.Number, r.Status, r.At
	}
	if r.Status == "" {
		return s, dayCount{}
	}
	day := dayCount{Runs: 1}
	if r.Status == runFailed {
		day.Failed = 1
	}
	if r.OnDefaultBranch && r.Status != runCanceled && r.Number > s.Decided {
		s.Decided, s.IsFailing, s.HasTolerated = r.Number, r.Status == runFailed, r.Tolerated
	}
	return s, day
}
