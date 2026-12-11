package tenancy

import (
	"errors"
	"fmt"
)

// The errors of the tenancy part. Callers match them with errors.Is; the text is for people and never read.
var (
	// ErrNotFound means no Organization has that id or slug.
	ErrNotFound = errors.New("tenancy: no such Organization")
	// ErrConflict means the change clashes with what exists: the slug is taken, or an idempotency key was used before
	// for a different Organization.
	ErrConflict = errors.New("tenancy: conflicts with an existing Organization")
	// ErrInvalidState means the Organization is in a state that does not allow the change (a lifecycle step that is
	// not on the line of states, a rename of an Organization being deleted).
	ErrInvalidState = errors.New("tenancy: the Organization is in a state that does not allow this")
	// ErrInvalidSlug means a slug does not follow the grammar.
	ErrInvalidSlug = errors.New("tenancy: invalid slug")
	// ErrReservedSlug means a slug is a name kept for the product's own addresses.
	ErrReservedSlug = errors.New("tenancy: reserved slug")
	// ErrInvalidName means a display name is empty, padded or too long.
	ErrInvalidName = errors.New("tenancy: invalid name")
	// ErrInvalidKey means an idempotency key is shorter or longer than the limits.
	ErrInvalidKey = errors.New("tenancy: invalid idempotency key")

	// ErrNoScope means a transaction was asked for with a zero Scope: one that was not made from an Organization.
	ErrNoScope = errors.New("tenancy: no scope")
	// ErrSuspended means a write was asked for an Organization that is suspended. Reads are allowed.
	ErrSuspended = errors.New("tenancy: the Organization is suspended: it can be read, not written")
	// ErrGone means any access was asked for an Organization that is being deleted or is deleted.
	ErrGone = errors.New("tenancy: the Organization is being deleted or is deleted")
	// ErrNotHere means the Organization lives in another cell.
	ErrNotHere = errors.New("tenancy: the Organization lives in another cell")
	// ErrWrongOrganization means the transaction was bound to another Organization than its scope when it was about to
	// commit, so it was rolled back.
	ErrWrongOrganization = errors.New("tenancy: the transaction is bound to another Organization than its scope")

	// ErrNoRecorder, ErrNoPool and ErrNoCell mean a Cell was configured without a part it cannot work without.
	ErrNoRecorder = errors.New("tenancy: no recorder for global work")
	ErrNoPool     = errors.New("tenancy: no database pool")
	ErrNoCell     = errors.New("tenancy: no cell name")
	// ErrNoReason means global work was asked for without saying why.
	ErrNoReason = errors.New("tenancy: global work needs a reason")
)

// NotHereError is ErrNotHere with the name of the cell the Organization lives in, for a router that wants to send the
// caller there.
type NotHereError struct{ HomeCell string }

func (e *NotHereError) Error() string {
	return fmt.Sprintf("tenancy: the Organization lives in cell %s", e.HomeCell)
}

// Is makes errors.Is(err, ErrNotHere) true.
func (*NotHereError) Is(target error) bool { return target == ErrNotHere }
