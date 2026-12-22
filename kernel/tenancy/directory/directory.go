// Package directory is the door of the identity part to the tables that belong to the installation and to no Organization: its
// operators, their passkeys and sessions, the codes the host issues, the passkey ceremonies under way, the feed of ended
// sessions and the keys that seal the identity part's values. Every transaction it opens is bound to no Organization (the
// database shows it no row of a walled table) and lasts at most MaxDuration. A change is either recorded in the installation's
// trail in its own transaction (Write) or is bookkeeping that the database holds to bookkeeping (Touch). An architecture rule
// (directory-door in quality/rules.json) keeps the importers of this package to the identity part and the server's wiring.
package directory

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/core"
)

// MaxDuration is the longest a transaction of the door may last; the database ends one that lasts longer.
const MaxDuration = core.DirectoryMaxDuration

// Entry is what a change records in the installation's trail: its kind, the operator who made it (the zero id for the host or
// the system) and operational facts (string, int64 and bool only, never a secret).
type Entry = core.DirectoryEntry

// Door opens the directory's transactions on one cell.
type Door struct{ cell *core.Cell }

// New makes the door of a cell. Only the server's wiring and the tests make one.
func New(cell *core.Cell) *Door { return &Door{cell: cell} }

// Write runs fn in a transaction bound to no Organization and records the entries fn returns (at least one) in the
// installation's trail in the same transaction.
func (d *Door) Write(ctx context.Context, fn func(ctx context.Context, tx core.Tx) ([]Entry, error)) error {
	return d.cell.DirectoryWrite(ctx, fn)
}

// Touch runs fn in a transaction bound to no Organization that records nothing; the database refuses in it every change that
// must be recorded.
func (d *Door) Touch(ctx context.Context, fn func(ctx context.Context, tx core.Tx) error) error {
	return d.cell.DirectoryTouch(ctx, fn)
}

// Read runs fn in a read-only REPEATABLE READ transaction bound to no Organization: every statement in it sees one snapshot, which
// holds every change committed before its first statement.
func (d *Door) Read(ctx context.Context, fn func(ctx context.Context, tx core.Tx) error) error {
	return d.cell.DirectoryRead(ctx, fn)
}

// Org runs fn in a transaction bound to the Organization with this id that lasts at most MaxDuration, for the identity part's work
// on the Organization's members and invitations; the global tables of people are reached in the same transaction, and fn records
// what it changes in the Organization's ledger with the Scope it is given. A read (readOnly) or a write is served while the
// Organization is active or suspended, and refused once its deletion has begun (tenancy.ErrGone). An architecture rule
// (directory-org in quality/rules.json) keeps its callers to the identity part. After a deadlock fn is run again only when the caller says
// that it is safe to (RunAgain).
func (d *Door) Org(ctx context.Context, org uuid.UUID, readOnly bool, fn func(ctx context.Context, tx core.Tx, scope core.Scope) error, how ...OrgOption) error {
	again := 0
	for _, o := range how {
		again = o.again
	}
	return d.cell.DirectoryOrg(ctx, org, readOnly, again, fn)
}

// OrgOption is how Org runs what it is given.
type OrgOption struct{ again int }

// RunAgain states that the function is safe to run again, whole and in a new transaction: it holds no state outside the transaction but what
// each run sets anew. The database may then end it for a deadlock up to n times before the caller is told.
func RunAgain(n int) OrgOption { return OrgOption{again: n} }

// ErrNoEntry is what Write returns when fn would record nothing: no entry, or one of no kind. Nothing is changed.
const ErrNoEntry = core.ErrNoReason

// TrailEntry is one entry of the installation's trail as it is read back.
type TrailEntry = core.TrailEntry

// Trail reads at most n entries of the installation's trail after the given one (the zero id starts at the beginning), oldest
// first: what the identity part recorded, and the rest of the installation's work, for an operator's tools.
func (d *Door) Trail(ctx context.Context, after uuid.UUID, n int32) ([]TrailEntry, error) {
	return d.cell.Trail(ctx, after, n)
}
