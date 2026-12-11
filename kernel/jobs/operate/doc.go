// Package operate is the whole of the kernel's background work, for the installation's operator: the server's wiring makes the
// Registry and the Queue here, starts and stops the queue, registers the schedules and singletons of the whole cell, sweeps the
// Organizations being deleted and reads the counts of the whole cell (Queue.OperatorView). A module imports none of it (a rule
// of quality/rules.json refuses the import); it uses kernel/jobs, which shows the part of a Registry and a Queue that is for it:
// registering a handler, enqueueing, cancelling and retrying for its own Organization, subscribing to its own schedule, and the
// lease. The rest of this comment is about the work itself.
//
// This is the kernel part for background work, and the only way any code does it: everything that happens outside
// a request is a job in the queue or a task the part runs for the cell (a schedule or a singleton); no other package starts
// a goroutine, a ticker or a retry loop of its own.
//
// # The shape
//
// A job is a row of the table kernel.jobs, behind the wall like every table of an Organization. Queue.Enqueue takes the
// caller's own transaction, so the job exists if and only if the caller's change committed. A server (Queue.Start) claims jobs
// a short transaction at a time and runs each handler inside a new transaction bound to the job's Organization; the handler's
// effects and the deletion of the job commit together, so a job that ran has run exactly once, and one that did not commit
// has left no trace.
//
// # Fairness
//
// The claim path never scans the queue. A small table, kernel.job_orgs, holds one row for each Organization that has work (and
// none for an idle one). Servers walk the ready Organizations in the order of their ids, each from where it stopped, so an
// Organization with a million jobs gets one turn in the round like every other (one with a larger limit of running jobs gets
// more), and a turn writes nothing. Inside the turn, the Organization's own index gives its next job by priority and age. docs/jobs.md has the
// whole picture.
//
// # What a handler may rely on
//
// Its lease has a fence that grows with every claim; Fenced says in the database, in the handler's own transaction, that the
// lease is still its own, and holds the job against a new claim until the transaction ends. A handler that panics or returns
// an error has failed: its effects are rolled back and it is tried again after a back-off, until its attempts are used up.
package operate
