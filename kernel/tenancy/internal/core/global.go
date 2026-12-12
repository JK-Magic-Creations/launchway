package core

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// Event is the record of one use of global work, shaped for the audit trail the events part will keep: when, where, why,
// about whom. It is written to the outbox table by the transaction of the work itself, so it exists if and only if the
// work committed. A piece of work that failed leaves no event; the caller that saw the error is the record of that.
type Event struct {
	// ID is a UUIDv7: events come out of the outbox in the order they were made.
	ID uuid.UUID
	// At is the time on the cell's clock.
	At time.Time
	// Cell is the name of the cell that did the work.
	Cell string
	// Reason is the one constant string the caller gave for the work, such as "organization.create".
	Reason string
	// Subject is the Organization the work is about, the zero id when it is about none (a listing).
	Subject uuid.UUID
}

// Outbox is what the events part reads: the events of global work, oldest first, and a way to remove those it has taken over.
// A Cell implements it.
type Outbox interface {
	// Pending returns at most n events with an id after the given one (the zero id starts at the beginning).
	Pending(ctx context.Context, after uuid.UUID, n int32) ([]Event, error)
	// Trim removes at most batch events up to and including upTo, and says how many it removed; the caller repeats it until
	// it returns less than batch.
	Trim(ctx context.Context, upTo uuid.UUID, batch int32) (int64, error)
}

// Global runs fn in a transaction that is bound to no Organization and records why, in the same transaction. It is for the
// few kernel operations that belong to the installation as a whole: making an Organization, listing them for an operator,
// sweeping the rows of a deleted one. It can neither read nor write a walled table (the database shows it none of their
// rows), so it cannot be used to reach an Organization's data; what it can reach is the table of Organizations and the
// catalogue.
//
// The event is written before fn runs and commits with it: when the work fails or is rolled back the event goes too, and
// when it commits the event is there, so no failure of a recorder can leave a committed change reported as an error. An
// architecture rule allows the call only in a short pinned list of kernel packages (see quality/rules.json, rule
// global-work). reason must be a constant that names the operation, not text built from input.
func Global(ctx context.Context, cell *Cell, reason string, fn func(ctx context.Context, tx data.DBTX) error) error {
	return cell.global(ctx, reason, uuid.Nil, fn)
}

// ReadGlobal runs fn in a read-only transaction that is bound to no Organization and records nothing. It is for the one kind of
// work that must look across Organizations without changing anything and must cost nothing when there is nothing to do: the
// jobs part asks it whether any Organization has work before it takes a turn. Like Global it can read no row of a walled table
// (the database shows an unbound transaction none) and an architecture rule keeps it to the same few kernel packages; unlike
// Global it leaves no event, because a read changes nothing to account for and an idle cell that polled would otherwise write
// to the outbox for every poll. It runs on the read login's pool when the cell has one.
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
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return c.pool.InTx(ctx, data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		var subj *uuid.UUID
		if subject != uuid.Nil {
			subj = &subject
		}
		if err := tenancydb.New(tx).InsertOutboxEvent(ctx, tenancydb.InsertOutboxEventParams{ID: id, RecordedAt: c.clock.Now(), Cell: c.name, Reason: reason, SubjectID: subj}); err != nil {
			return err
		}
		return fn(markInside(ctx), tx)
	})
}

// Pending returns the events of global work after the given id, oldest first. See Outbox.
func (c *Cell) Pending(ctx context.Context, after uuid.UUID, n int32) ([]Event, error) {
	n = min(max(n, 1), MaxPageSize)
	var rows []tenancydb.KernelAuditOutbox
	err := c.unbound(ctx, true, func(ctx context.Context, q *tenancydb.Queries) (err error) {
		rows, err = q.PendingOutboxEvents(ctx, tenancydb.PendingOutboxEventsParams{AfterID: after, PageSize: n})
		return err
	})
	if err != nil {
		return nil, err
	}
	out := make([]Event, 0, len(rows))
	for _, r := range rows {
		e := Event{ID: r.ID, At: r.RecordedAt, Cell: r.Cell, Reason: r.Reason}
		if r.SubjectID != nil {
			e.Subject = *r.SubjectID
		}
		out = append(out, e)
	}
	return out, nil
}

// Trim removes events the events part has taken over. See Outbox.
func (c *Cell) Trim(ctx context.Context, upTo uuid.UUID, batch int32) (int64, error) {
	batch = min(max(batch, 1), MaxPageSize)
	var removed int64
	err := c.global(ctx, reasonTrimOutbox, uuid.Nil, func(ctx context.Context, tx data.DBTX) (err error) {
		removed, err = tenancydb.New(tx).TrimOutbox(ctx, tenancydb.TrimOutboxParams{UpTo: upTo, BatchSize: batch})
		return err
	})
	return removed, err
}
