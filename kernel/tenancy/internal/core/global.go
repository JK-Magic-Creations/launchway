package core

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/canon"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// Global runs fn in a transaction that is bound to no Organization and records why, in the same transaction. It is for the
// few kernel operations that belong to the installation as a whole: making an Organization, listing them for an operator,
// sweeping the rows of a deleted one. It can neither read nor write a walled table (the database shows it none of their
// rows), so it cannot be used to reach an Organization's data; what it can reach is the table of Organizations and the
// catalogue.
//
// The entry of the installation's trail is written before fn runs and commits with it: when the work fails or is rolled back
// the entry goes too, and when it commits the entry is there, so no failure of a recorder can leave a committed change
// reported as an error. The reason becomes the kind of the entry: lower-case words joined by dots. An
// architecture rule allows the call only in a short pinned list of kernel packages (see quality/rules.json, rule
// global-work). reason must be a constant that names the operation, not text built from input.
func Global(ctx context.Context, cell *Cell, reason string, fn func(ctx context.Context, tx data.DBTX) error) error {
	return cell.global(ctx, reason, uuid.Nil, fn)
}

// ReadGlobal runs fn in a read-only transaction that is bound to no Organization and records nothing. It is for the one kind of
// work that must look across Organizations without changing anything and must cost nothing when there is nothing to do: the
// jobs part asks it whether any Organization has work before it takes a turn. Like Global it can read no row of a walled table
// (the database shows an unbound transaction none) and an architecture rule keeps it to the same few kernel packages; unlike
// Global it leaves no entry, because a read changes nothing to account for and an idle cell that polled would otherwise write
// to the trail for every poll. It runs on the read login's pool when the cell has one.
func ReadGlobal(ctx context.Context, cell *Cell, fn func(ctx context.Context, tx data.DBTX) error) error {
	if cell == nil {
		return ErrNoCell
	}
	if inside(ctx) {
		return ErrNested
	}
	return cell.poolFor(ctx, true).InTx(ctx, data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
		return fn(markInside(ctx), tx)
	})
}

// Housekeep runs fn in a transaction that is bound to no Organization, like Global, and records nothing. It is for the
// installation's own bookkeeping that changes nobody's state an auditor asks about and runs over and over: a server saying it
// is alive, the jobs part taking turns round the Organizations, firing a schedule, holding and handing back a singleton,
// clearing expired idempotency keys. Recorded, each run would add an entry the trail keeps for good, thousands a day for a
// cell that does nothing; the trail is for changes (an Organization made, suspended, deleted; a schedule registered), and the
// work those runs set going records its own changes. It runs on the write pool, can read no row of a walled table, and the
// same architecture rule as Global keeps it to the same few kernel packages. The database holds it to bookkeeping: the
// transaction is marked as housekeeping, and a change that must be recorded (to an Organization, its limits, the reserved
// words) is refused under the mark (kernel.refuse_unrecorded), as a lack of privilege.
func Housekeep(ctx context.Context, cell *Cell, fn func(ctx context.Context, tx data.DBTX) error) error {
	if cell == nil {
		return ErrNoCell
	}
	return cell.housekeep(ctx, false, fn)
}

// housekeep is Housekeep, read-only when asked: a read of the catalogue or of the table of Organizations that must be judged
// with the write login's rights.
func (c *Cell) housekeep(ctx context.Context, readOnly bool, fn func(ctx context.Context, tx data.DBTX) error) error {
	if inside(ctx) {
		return ErrNested
	}
	return c.pool.InTx(ctx, data.TxOptions{Unbound: true, ReadOnly: readOnly}, func(ctx context.Context, tx data.DBTX) error {
		if err := tenancydb.New(tx).MarkHousekeeping(ctx); err != nil {
			return err
		}
		return fn(markInside(ctx), tx)
	})
}

// global is Global with the Organization the work is about.
func (c *Cell) global(ctx context.Context, reason string, subject uuid.UUID, fn func(ctx context.Context, tx data.DBTX) error) error {
	if c == nil {
		return ErrNoCell
	}
	if inside(ctx) {
		return ErrNested
	}
	if reason == "" {
		return ErrNoReason
	}
	return c.pool.InTx(ctx, data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		e, err := cellEntryFor(ctx, c.entry(reason, subject, nil))
		if err != nil {
			return err
		}
		if err = c.recorder.RecordCell(ctx, tx, e); err != nil {
			return err
		}
		return fn(markInside(ctx), tx)
	})
}

// entry is the record of one piece of the cell's work, by the cell's own authority; cellEntryFor names the caller.
func (c *Cell) entry(kind string, subject uuid.UUID, facts map[string]any) CellEntry {
	return CellEntry{At: c.clock.Now(), Cell: c.name, Kind: kind, ActorKind: cellActorSystem, SubjectOrg: subject, Facts: facts}
}

// TrailEntry is one record of the installation's trail as it is read back.
type TrailEntry struct {
	// ID is a UUIDv7: entries come out in the order they were made.
	ID uuid.UUID
	// TxnAt is the database's time at the start of the transaction that wrote it.
	TxnAt time.Time
	// At is the time on the cell's clock.
	At          time.Time
	Cell        string
	Kind        string
	ActorKind   string
	OperatorRef uuid.UUID
	// SubjectOrg is the Organization the work was about, the zero id when it was about none.
	SubjectOrg uuid.UUID
	// Facts is the canonical JSON of the facts.
	Facts []byte
	// Sum is the SHA-256 of the canonical entry.
	Sum []byte
}

// Trail returns at most n entries of the installation's trail with an id after the given one (the zero id starts at the
// beginning), oldest first. It is for an operator's tools; no Organization's route reads it.
func (c *Cell) Trail(ctx context.Context, after uuid.UUID, n int32) ([]TrailEntry, error) {
	n = min(max(n, 1), MaxPageSize)
	var rows []tenancydb.ListCellEntriesRow
	err := c.unbound(ctx, true, func(ctx context.Context, q *tenancydb.Queries) (err error) {
		rows, err = q.ListCellEntries(ctx, tenancydb.ListCellEntriesParams{AfterID: after, PageSize: n})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]TrailEntry, 0, len(rows))
	for _, r := range rows {
		e := TrailEntry{ID: r.ID, TxnAt: r.TxnAt, At: r.HappenedAt, Cell: r.Cell, Kind: r.Topic, ActorKind: r.ActorKind, Sum: r.EntrySum}
		facts, ferr := canon.FromJSON([]byte(r.Facts))
		if ferr != nil {
			return nil, ferr
		}
		e.Facts = facts
		if r.OperatorRef != nil {
			e.OperatorRef = *r.OperatorRef
		}
		if r.SubjectOrgID != nil {
			e.SubjectOrg = *r.SubjectOrgID
		}
		out = append(out, e)
	}
	return out, nil
}
