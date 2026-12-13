package work

// KernelBookkeeping is the bookkeeping of the kernel's own parts: the tables behind the wall whose rows change inside a unit of work as a
// side effect of it, and need no entry of their own. It is the kernel's manifest of them; no other place declares one, and a test
// pins the list.
func KernelBookkeeping() []Bookkeeping {
	return []Bookkeeping{
		{Table: "kernel.jobs", Reason: "a job's own row: enqueued by the work that needs it, held by the run's lease check and deleted when the run ends; what the job changes is recorded by its handler"},
		{Table: "kernel.idempotency_keys", Reason: "the stored answer of a request under an idempotency key, so a retry gets the same answer; the call itself is recorded"},
		{Table: "kernel.org_keys", Reason: "an Organization's data key, made on the first sealed value; the change that sealed it is recorded"},
		{Table: "kernel.record_entries", Reason: "the ledger itself: an entry is the record"},
		{Table: "kernel.record_private", Reason: "the sealed facts of an entry of the ledger, written with it"},
	}
}
