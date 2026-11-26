package load

import (
	"sync"
	"sync/atomic"
	"time"
)

// Tracker follows runs from the moment the harness asked for them to the
// moment a Station finished their last step. It is shared by the starter and
// every Station.
type Tracker struct {
	// FirstLease is the time from asking for a run to its first step being leased.
	FirstLease Samples
	// QueueWait is, for each step after the first, the time from the step before it finishing to
	// this one being leased: the wait of a step that is ready and has a Station free.
	QueueWait Samples
	// LogBatch is how long the server took to take a batch of log lines.
	LogBatch Samples

	StepsLeased   atomic.Int64
	StepsFinished atomic.Int64
	LinesSent     atomic.Int64
	LeaseLost     atomic.Int64
	StepFailures  atomic.Int64

	mu   sync.Mutex
	runs map[string]*runTimes
}

type runTimes struct {
	asked      time.Time // the request to start the run was sent
	firstLease time.Time
	lastFinish time.Time
	leased     int
}

// NewTracker makes an empty tracker.
func NewTracker() *Tracker { return &Tracker{runs: map[string]*runTimes{}} }

func (t *Tracker) run(id string) *runTimes {
	r := t.runs[id]
	if r == nil {
		r = &runTimes{}
		t.runs[id] = r
	}
	return r
}

// Asked records when the request to start a run was sent. It may come after
// the first lease, when a Station is quick and the answer to the request slow.
func (t *Tracker) Asked(runID string, at time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	r := t.run(runID)
	r.asked = at
	if !r.firstLease.IsZero() {
		t.FirstLease.Add(r.firstLease.Sub(r.asked))
	}
}

// Leased records a Station taking a step of a run.
func (t *Tracker) Leased(runID string, at time.Time) {
	t.StepsLeased.Add(1)
	t.mu.Lock()
	defer t.mu.Unlock()
	r := t.run(runID)
	r.leased++
	if r.leased == 1 {
		r.firstLease = at
		if !r.asked.IsZero() {
			t.FirstLease.Add(at.Sub(r.asked))
		}
		return
	}
	if !r.lastFinish.IsZero() {
		t.QueueWait.Add(at.Sub(r.lastFinish))
	}
}

// Finished records a Station finishing a step.
func (t *Tracker) Finished(runID string, at time.Time) {
	t.StepsFinished.Add(1)
	t.mu.Lock()
	t.run(runID).lastFinish = at
	t.mu.Unlock()
}
