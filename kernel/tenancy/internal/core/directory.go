package core

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// DirectoryMaxDuration is the longest a transaction of the directory's door may last. The readers of the access feed rely on
// it: a row of the feed carries the database's time at the start of the transaction that wrote it, and a reader that reads
// again from its last read's time less more than this sees every row that committed since.
const DirectoryMaxDuration = 5 * time.Second

// DirectoryEntry is what the identity part records in the installation's trail for a change it makes: the kind of the change,
// the operator who made it (the zero id when the host or the system did), and operational facts. The identity part is the
// authority on who the operator is, so the actor is given here, not read from the context.
type DirectoryEntry struct {
	Kind     string
	Operator uuid.UUID
	Facts    map[string]any
}

// DirectoryWrite runs fn in a transaction bound to no Organization that lasts at most DirectoryMaxDuration, and records in the
// installation's trail, in the same transaction, the entries fn returns: at least one, so a change of the directory is never
// unrecorded, and the entries exist if and only if the change does. fn decides what to record because what happened (a sign-in
// or its refusal) is known only once it has looked.
func (c *Cell) DirectoryWrite(ctx context.Context, fn func(ctx context.Context, tx data.DBTX) ([]DirectoryEntry, error)) error {
	if c == nil {
		return ErrNoCell
	}
	if inside(ctx) {
		return ErrNested
	}
	return c.pool.InTx(ctx, data.TxOptions{Unbound: true, MaxDuration: DirectoryMaxDuration}, func(ctx context.Context, tx data.DBTX) error {
		entries, err := fn(markInside(ctx), tx)
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			return ErrNoReason
		}
		for _, e := range entries {
			if e.Kind == "" {
				return ErrNoReason
			}
			entry := c.entry(e.Kind, uuid.Nil, e.Facts)
			if e.Operator != uuid.Nil {
				entry.ActorKind, entry.OperatorRef = cellActorOperator, e.Operator
			}
			if err = c.recorder.RecordCell(ctx, tx, entry); err != nil {
				return err
			}
		}
		return nil
	})
}

// DirectoryTouch runs fn in a transaction bound to no Organization that lasts at most DirectoryMaxDuration and records nothing,
// marked as housekeeping: the database refuses under that mark every change that must be recorded (an operator, a passkey, a key
// of the directory), so only bookkeeping passes this way (a ceremony started, a session seen, a feed row aged out).
func (c *Cell) DirectoryTouch(ctx context.Context, fn func(ctx context.Context, tx data.DBTX) error) error {
	if c == nil {
		return ErrNoCell
	}
	if inside(ctx) {
		return ErrNested
	}
	return c.pool.InTx(ctx, data.TxOptions{Unbound: true, MaxDuration: DirectoryMaxDuration}, func(ctx context.Context, tx data.DBTX) error {
		if err := tenancydb.New(tx).MarkHousekeeping(ctx); err != nil {
			return err
		}
		return fn(markInside(ctx), tx)
	})
}

// DirectoryRead runs fn in a read-only transaction bound to no Organization on the write login's pool, so it sees every change
// committed before it began, whatever the read pool's lag.
func (c *Cell) DirectoryRead(ctx context.Context, fn func(ctx context.Context, tx data.DBTX) error) error {
	if c == nil {
		return ErrNoCell
	}
	if inside(ctx) {
		return ErrNested
	}
	return c.pool.InTx(ctx, data.TxOptions{Unbound: true, ReadOnly: true, MaxDuration: DirectoryMaxDuration}, func(ctx context.Context, tx data.DBTX) error {
		return fn(markInside(ctx), tx)
	})
}
