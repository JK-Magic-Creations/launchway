package operate

import "time"

// Outcome says how one run of a job ended.
type Outcome string

// The outcomes.
const (
	// Succeeded: the handler returned nil and the job is gone.
	Succeeded Outcome = "succeeded"
	// Retried: the handler failed, its effects were rolled back, and the job will run again after a delay.
	Retried Outcome = "retried"
	// Failed: the handler failed and no attempt is left; the job waits for a person.
	Failed Outcome = "failed"
	// Parked: the kind or the version of the payload is not known to this server.
	Parked Outcome = "parked"
	// LeaseLost: another server took the job; nothing this run did was kept.
	LeaseLost Outcome = "lease_lost"
	// Held: the Organization is suspended or being deleted, so the run could not start; the job keeps its lease and is looked at
	// again when the lease ends.
	Held Outcome = "held"
	// Released: the server stopped, and the job was handed back as it was.
	Released Outcome = "released"
)

// Observer is told what the part does, so a metrics library, a log or a test can count it. It is a plain interface: the part
// depends on no metrics package, and a nil Observer is silent. Its methods are called from many goroutines at once and must
// not block.
type Observer interface {
	// Round is called for each trip the part makes to the database on its own account, not for the work of a handler: a look
	// for work ("peek"), a visit to the round ("take_turns"), a claim ("claim"), a heartbeat ("heartbeat"), and so on.
	// An idle cell makes one "peek" and one "schedules" round for each poll, whatever the number of Organizations.
	Round(name string)
	// Claimed is called when a job is claimed, with how long it was ready before it was (the age of the oldest ready job is
	// the largest of these).
	Claimed(kind string, waited time.Duration)
	// Finished is called when a run ends, with how long the handler ran.
	Finished(kind string, outcome Outcome, took time.Duration)
	// Error is called when the part could not do something it will try again (a database that did not answer, a claim that was
	// refused); op says what it was doing. It is where a log line belongs.
	Error(op string, err error)
	// Late is called when a schedule fired late, with how late and why: "server_down" or "queue_backed_up".
	Late(name string, late time.Duration, reason string)
	// Leaked is called when the number of runs of a kind's handler that ignored their cancellation and have not ended changes.
	// At Config.MaxLeaked the kind is parked.
	Leaked(kind string, running int)
	// Counts is called every Config.ViewEvery by each server with the cell's jobs by state and the age of the oldest ready one.
	Counts(view View)
	// Backlog is called every Config.ViewEvery by each server with how many changes of the counts wait to be folded (counted up to
	// a bound), how long the oldest has waited, and how many wakes wait to be applied (counted up to a bound).
	Backlog(changes int64, oldest time.Duration, wakes int64)
}

type silent struct{}

func (silent) Round(string)                            {}
func (silent) Claimed(string, time.Duration)           {}
func (silent) Finished(string, Outcome, time.Duration) {}
func (silent) Error(string, error)                     {}
func (silent) Late(string, time.Duration, string)      {}
func (silent) Leaked(string, int)                      {}
func (silent) Counts(View)                             {}
func (silent) Backlog(int64, time.Duration, int64)     {}
