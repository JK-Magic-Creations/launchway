package core

import "fmt"

// Err is the type of the errors of the tenancy part. They are constants, so a package can offer the same error under its own
// name (const ErrNotFound = core.ErrNotFound) without a package-level variable, and errors.Is finds it by value.
type Err string

// Error is the text for people; it is never read.
func (e Err) Error() string { return string(e) }

// The errors of the tenancy part. Callers match them with errors.Is; the text is for people and never read.
const (
	// ErrNotFound means no Organization has that id or slug.
	ErrNotFound Err = "tenancy: no such Organization"
	// ErrConflict means the change clashes with what exists: the slug is taken, or an idempotency key was used before
	// for a different Organization.
	ErrConflict Err = "tenancy: conflicts with an existing Organization"
	// ErrInvalidState means the Organization is in a state that does not allow the change (a lifecycle step that is
	// not on the line of states, a rename of an Organization being deleted).
	ErrInvalidState Err = "tenancy: the Organization is in a state that does not allow this"
	// ErrInvalidSlug means a slug does not follow the grammar.
	ErrInvalidSlug Err = "tenancy: invalid slug"
	// ErrReservedSlug means a slug is a name kept for the product's own addresses.
	ErrReservedSlug Err = "tenancy: reserved slug"
	// ErrInvalidKey means an idempotency key is shorter or longer than the limits.
	ErrInvalidKey Err = "tenancy: invalid idempotency key"

	// ErrNoScope means a transaction was asked for with a zero Scope: one that was not made from an Organization.
	ErrNoScope Err = "tenancy: no scope"
	// ErrSuspended means a write was asked for an Organization that is suspended. Reads are allowed.
	ErrSuspended Err = "tenancy: the Organization is suspended: it can be read, not written"
	// ErrGone means any access was asked for an Organization that is being deleted or is deleted.
	ErrGone Err = "tenancy: the Organization is being deleted or is deleted"
	// ErrNotHere means the Organization lives in another cell.
	ErrNotHere Err = "tenancy: the Organization lives in another cell"
	// ErrWrongOrganization means the transaction was bound to another Organization than its scope when it was about to
	// commit, so it was rolled back.
	ErrWrongOrganization Err = "tenancy: the transaction is bound to another Organization than its scope"

	// ErrNested means InOrg (or global work) was called inside a function InOrg is running.
	ErrNested Err = "tenancy: InOrg inside InOrg: do the work in one function, or in calls that follow each other"

	// ErrNoPool and ErrNoCell mean a Cell was configured without a part it cannot work without.
	ErrNoPool Err = "tenancy: no database pool"
	ErrNoCell Err = "tenancy: no cell name"
	// ErrNoClock means a Cell was configured without a clock.
	ErrNoClock Err = "tenancy: no clock"
	// ErrNoReason means global work was asked for without saying why.
	ErrNoReason Err = "tenancy: global work needs a reason"
	// ErrInvalidCellEntry means an entry of the installation's trail whose kind, actor or facts are not allowed.
	ErrInvalidCellEntry Err = "tenancy: the entry of the installation's trail is not allowed"
	// ErrInvalidTrailQuery means a read of the installation's trail with no window, or a page size out of bounds.
	ErrInvalidTrailQuery Err = "tenancy: the read of the installation's trail is not valid"
	// ErrNotOperator: an actor that is neither the system nor an operator asked for the installation's work.
	ErrNotOperator Err = "tenancy: only the system or an operator works on the installation"
	// ErrTrailHasNoMonth means no partition of the installation's trail takes an entry of this month: the months ahead ran out
	// and global work that records cannot run until months are added. It is the server's fault, never the caller's input.
	ErrTrailHasNoMonth Err = "tenancy: no partition of the installation's trail takes an entry of this month"
	// ErrNoErasePool means the sweep found rows of the Organization in the ledger and the cell has no pool on the erase login,
	// the only login that may delete them (Config.ErasePool); or the pool given as one does not connect as the erase login.
	ErrNoErasePool Err = "tenancy: the sweep needs the erase login to remove the ledger of the Organization"
	// ErrCannotSweep means a table holds rows of Organizations that the application login may not delete and that is not one
	// of the tables that only grow: the sweep could never empty it, so it refuses to start rather than leave rows behind.
	ErrCannotSweep Err = "tenancy: a table of Organizations cannot be swept"
)

// NotHereError is ErrNotHere with the name of the cell the Organization lives in, for a router that wants to send the
// caller there.
type NotHereError struct{ HomeCell string }

func (e *NotHereError) Error() string {
	return fmt.Sprintf("tenancy: the Organization lives in cell %s", e.HomeCell)
}

// Is makes errors.Is(err, ErrNotHere) true.
func (*NotHereError) Is(target error) bool { return target == ErrNotHere }
