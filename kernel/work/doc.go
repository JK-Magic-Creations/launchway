// Package work is the unit of work: the one handle through which a module changes an Organization's data.
//
// A module never holds the Organization's Scope and never opens a transaction. The kernel path that starts a piece of work (the
// API door for a request, the stream door for each step of a stream, the jobs server for a job) opens the transaction through
// the tenancy door, makes a Unit for it (Begin, rule work-mint), and hands the Unit to the module. The Unit carries the
// Organization, the actor and the call, the transaction and the recorder of the ledger, and nothing that names another
// Organization or opens another transaction.
//
// A Unit lives as long as the work it was made for. When the request, the step or the job ends, the kernel ends the Unit, and
// from then on every statement sent through the handle Unit.Tx gave, and every other use of the Unit, is refused with
// ErrUnitEnded. A Unit kept in a variable, a closure or another goroutine is therefore of no use after its work.
//
// Before the transaction of a Unit that may write commits, the kernel checks that it recorded what it changed (End.Check): a
// transaction that wrote a row of a table behind the wall, other than a table declared bookkeeping, and wrote no entry of the
// ledger is refused (ErrUnrecorded) and rolls back. The check costs nothing when an entry was written, one round trip when the
// transaction wrote nothing, and one more statement in the rare case between.
package work
