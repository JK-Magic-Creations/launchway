// Package jobs is what a module uses for background work: register a handler for a kind of job, enqueue jobs for its own
// Organization in the transaction that makes the change they follow, cancel and retry them, subscribe the Organization to a
// schedule of its own, and take the lease a handler is given. Nothing here can start or stop the queue, register a schedule or a
// singleton of the whole cell, sweep an Organization that is being deleted or read the counts of the whole cell: that work
// belongs to the installation and is in kernel/jobs/operate, which a module may not import (a rule of quality/rules.json
// refuses it, and the pinned list in this package's test names every exported name that may be here).
//
// A Registry and a Queue are made by the operator (see kernel/jobs/operate) and handed over with RegistryOf and QueueOf; they are
// the same registry and queue, seen through the part of them a module may use. docs/jobs.md has the whole picture.
package jobs
