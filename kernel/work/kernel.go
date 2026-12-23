package work

// KernelBookkeeping is the bookkeeping of the kernel's own parts: the tables behind the wall whose rows change inside a unit of work as a
// side effect of it, and need no entry of their own. It is the kernel's manifest of them; no other place declares one, and a test
// pins the list.
func KernelBookkeeping() []Bookkeeping {
	return []Bookkeeping{
		{Table: "kernel.jobs", Reason: "a job's own row: enqueued by the work that needs it, held by the run's lease check and deleted when the run ends; what the job changes is recorded by its handler"},
		{Table: "kernel.idempotency_keys", Reason: "the stored answer of a request under an idempotency key, so a retry gets the same answer; the call itself is recorded"},
		{Table: "kernel.resource_days", Reason: "how many runs of a resource ended on each day: added up from runs that the unit of their module records, so it is never the only trace of a change"},
		{Table: "kernel.resource_reports", Reason: "what a module reported of a run and is not yet added up: written by the unit that records the start or end of the run, or by the recount, which changes no run"},
		{Table: "kernel.resource_work", Reason: "the newest run of a resource and whether it is failing: added up from recorded runs, and made anew from them by the recount"},
		{Table: "kernel.station_items", Reason: "only a Station's claim of an item (with the expiry and the loss of claims it finds) and the renewal of its lease go unrecorded: each Station makes them all the time, thousands a second in a cell. The hand-off of a lost item to its module's job (lost_notified_at) records no entry either: the job's own unit records what the module does with the loss. Every other write of a kernel kind records its entry in the queue's code, which a test pins: the queuing, the finish, the hand-back, the release of a revoked Station's items and the sweep of finished items. The queuing, the finish and the cancel of an item of a module's kind (stations.Units) record no entry here: the module's own operation records its entry in the same unit, and each module's tests check it. The commit-time check does not refuse a module's unit that changes an item and records nothing, because this table is bookkeeping"},
		{Table: "kernel.station_claim_assertions", Reason: "the signed claims of Stations a server accepted, written when a Station is authenticated and removed by the sweep once they could no longer be accepted: a record that a request was seen, not a change; what a claim does is the queue's"},
		{Table: "kernel.station_objects", Reason: "the note of which stored object a Station's write for an item belongs to, by the item, the name and the fence, made with its first part and marked when the object is committed, and swept with the item: a pointer, not a change; the commit of the object is recorded by the blob part, once however many parts it had"},
		{Table: "kernel.station_seen", Reason: "when a Station was last seen, written at most once a period by its requests: a note of liveness, not a change"},
	}
}
