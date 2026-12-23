// Package records writes the ledger of an Organization: one entry for each fact that was recorded (a change, a denial, an
// audited read), in the same transaction as the change it records, so that the entry exists if and only if the change does.
//
// Other parts do not import this package. They hold an entry.Recorder (package kernel/records/entry), declare the kinds they
// write in an entry.Registry, and the server's wiring hands them a Recorder made here. What a Recorder does is in docs/records.md.
package records

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// ErrNoRegistry means a Recorder was asked for without the catalogue of kinds it writes against.
var ErrNoRegistry = errors.New("records: no registry of kinds")

// Recorder is the entry.Recorder that writes the ledger of an Organization to kernel.record_entries.
type Recorder struct {
	maker   entry.Maker
	clock   clock.Clock
	catalog Catalog
	horizon atomic.Pointer[Horizon]
}

// Catalog runs fn in a transaction in which the catalogue of the database can be read: the program's wiring gives one, a door of
// the tenancy part (admin.Housekeep, whose function has the same type). The recorder reads through it only where the months of the
// tables that only grow end (CheckHorizon), never a row.
type Catalog func(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error

// ErrNoCatalog means New was given no way to read the catalogue, so it could not check the months ahead.
var ErrNoCatalog = errors.New("records: no catalogue to check the months ahead")

// ErrNoClock means New was given no clock.
var ErrNoClock = errors.New("records: no clock")

// ErrNoPartition means the ledger has no partition for the month the transaction began in: its months ran out. It is a fault of
// the installation, never of the caller's input (it does not match tenancy.IsRefusedValue), and the check of the months ahead (New,
// CheckHorizon) exists so that it is seen months before it can happen.
var ErrNoPartition = errors.New("records: the ledger has no partition for this month")

// ErrNotRecorded means the database refused an entry the writer had already checked: a fault of the records part or of the
// database, never of the caller's input (it does not match tenancy.IsRefusedValue).
var ErrNotRecorded = errors.New("records: the ledger refused the entry")

var _ entry.Recorder = (*Recorder)(nil)

// New makes a Recorder over the catalogue of kinds and freezes the catalogue: the kinds declared by then, when the program starts,
// are the kinds that can be written, and the catalogue is read without a lock from then on. The options say the clock and the
// source of ids (entry.WithClock, entry.WithIDs); the clock is required (ErrNoClock), because only the program's wiring may choose
// the real one.
//
// Every server gets its Recorder here, so here is where the months ahead are checked, through catalog, at the clock's time
// (CheckHorizon): with fewer than ReadyMonths left New returns ErrHorizon and no Recorder, so the server cannot start; with fewer
// than WarnMonths it returns the Recorder, and Horizon says Warn. The records part has no log or metrics of its own, so the
// program's wiring must report a warning it reads from Horizon after New, and call CheckHorizon again once a day while it runs.
func New(ctx context.Context, reg *entry.Registry, catalog Catalog, opts ...entry.Option) (*Recorder, error) {
	if reg == nil {
		return nil, ErrNoRegistry
	}
	if catalog == nil {
		return nil, ErrNoCatalog
	}
	s := entry.Resolve(append(opts, entry.WithRegistry(reg))...)
	if s.Clock == nil {
		return nil, ErrNoClock
	}
	r := &Recorder{maker: s.Maker(), clock: s.Clock, catalog: catalog}
	if _, err := r.CheckHorizon(ctx); err != nil {
		return nil, err
	}
	reg.Freeze()
	return r, nil
}

// Horizon is where the months ahead ended at the last check, by New or CheckHorizon.
func (r *Recorder) Horizon() Horizon { return *r.horizon.Load() }

// CheckHorizon checks the months ahead again, at the clock's time, through the recorder's catalogue, keeps the answer for Horizon
// and returns it: ErrHorizon with fewer than ReadyMonths left, Warn with fewer than WarnMonths. The program's wiring calls it once
// a day while the server runs and reports a warning or a refusal.
func (r *Recorder) CheckHorizon(ctx context.Context) (Horizon, error) {
	var h Horizon
	var herr error
	err := r.catalog(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		h, herr = CheckHorizon(ctx, tx, r.clock.Now())
		return nil
	})
	if err != nil {
		return Horizon{}, err
	}
	r.horizon.Store(&h)
	return h, herr
}

// Record writes the entry in tx, which must be the transaction of the scope's Organization. The actor and the call come from the
// context, the time from the clock, the id and the Organization from the recorder and the scope: the caller cannot say them.
// An error means nothing was written and the caller must fail its transaction. Private fields, a subject, and kinds under
// change control are refused for now (entry.ErrPrivateNotAvailable, entry.ErrControlledNotAvailable).
//
// It is one statement: the INSERT. That the transaction is bound to the scope's Organization is checked by the insert itself, by
// the wall's check of the new row (entry.ErrWrongOrganization), and not by a read before it; such a refusal, like every other
// refusal of the insert, leaves the transaction failed. A month with no partition is ErrNoPartition, any other refusal of the
// database ErrNotRecorded: neither is reported as a value the caller got wrong.
func (r *Recorder) Record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e entry.Entry) error {
	switch {
	case tx == nil:
		return entry.ErrNotInTx
	case scope.IsZero():
		return entry.ErrWrongOrganization
	}
	row, err := r.maker.Row(ctx, scope.Organization().ID(), e)
	if err != nil {
		return err
	}
	err = insertError(recordsdb.New(tx).InsertEntry(ctx, recordsdb.InsertEntryParams{
		OrgID: row.OrgID, ID: row.ID, HappenedAt: row.At, Topic: string(row.Kind), Outcome: string(row.Outcome),
		ActorKind: string(row.Actor.Kind), ActorRef: optionalID(row.Actor.Ref), OnBehalfRef: optionalID(row.Actor.OnBehalfOf),
		Via: row.Actor.Via, TokenRef: optionalID(row.Actor.TokenRef), DelegationRef: optionalID(row.Actor.Delegation), Operation: optionalText(row.Operation), Request: optionalText(row.Request),
		TargetTopic: row.Target.Kind, TargetID: row.Target.ID, Facts: row.Facts, EntrySum: row.Sum,
	}))
	if err != nil {
		return err
	}
	entry.Tallied(ctx, r, tx, row.OrgID, row.Kind)
	return nil
}

// insertError says why the database refused an entry, in the words of this part.
func insertError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case !tenancy.IsViolation(err):
		return err
	case tenancy.IsWallViolation(err):
		return refusal{word: entry.ErrWrongOrganization, cause: err}
	case tenancy.IsNoPartition(err):
		return refusal{word: ErrNoPartition, cause: err}
	}
	return refusal{word: ErrNotRecorded, cause: err}
}

// refusal is a refusal of the database told in the words of this part: errors.Is matches the word, and the database's error is
// kept for a person to read but is not unwrapped, so a caller that asks whether its own input was refused (a check, a NOT NULL,
// tenancy.IsRefusedValue) is told no.
type refusal struct{ word, cause error }

func (r refusal) Error() string { return r.word.Error() + ": " + r.cause.Error() }

// Is matches the word of the refusal.
func (r refusal) Is(target error) bool { return target == r.word }

// EndCall writes one api.call entry about the Organization, from the call in the context. A context with no call, or a call with
// no operation, is entry.ErrNoCall: the entry would not say what was done.
func (r *Recorder) EndCall(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
	if c, ok := entry.CallFrom(ctx); !ok || c.Operation == "" {
		return entry.ErrNoCall
	}
	return r.Record(ctx, tx, scope, entry.Entry{Kind: entry.CallKind, Target: entry.TargetOfCall(scope.Organization().ID())})
}

func optionalID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func optionalText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
