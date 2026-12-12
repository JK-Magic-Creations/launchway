// Package records writes the ledger of an Organization: one entry for each fact that was recorded (a change, a denial, an
// audited read), in the same transaction as the change it records, so that the entry exists if and only if the change does.
//
// Other parts do not import this package. They hold an entry.Recorder (package kernel/records/entry), declare the kinds they
// write in an entry.Registry, and the server's wiring hands them a Recorder made here. What a Recorder does is in docs/records.md.
package records

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// ErrNoRegistry means a Recorder was asked for without the catalogue of kinds it writes against.
var ErrNoRegistry = errors.New("records: no registry of kinds")

// Recorder is the entry.Recorder that writes the ledger of an Organization to kernel.record_entries.
type Recorder struct {
	maker entry.Maker
}

// ErrNoClock means New was given no clock.
var ErrNoClock = errors.New("records: no clock")

var _ entry.Recorder = (*Recorder)(nil)

// New makes a Recorder over the catalogue of kinds. The registry is frozen when the first entry is recorded: the kinds that are
// declared by then are the kinds that can be written. The options say the clock and the source of ids (entry.WithClock,
// entry.WithIDs); the clock is required (ErrNoClock), because only the program's wiring may choose the real one.
func New(reg *entry.Registry, opts ...entry.Option) (*Recorder, error) {
	if reg == nil {
		return nil, ErrNoRegistry
	}
	s := entry.Resolve(append(opts, entry.WithRegistry(reg))...)
	if s.Clock == nil {
		return nil, ErrNoClock
	}
	return &Recorder{maker: s.Maker()}, nil
}

// Record writes the entry in tx, which must be the transaction of the scope's Organization. The actor and the call come from the
// context, the time from the clock, the id and the Organization from the recorder and the scope: the caller cannot say them.
// An error means nothing was written and the caller must fail its transaction. Private fields, a subject, and kinds under
// change control are refused for now (entry.ErrPrivateNotAvailable, entry.ErrControlledNotAvailable).
func (r *Recorder) Record(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e entry.Entry) error {
	if err := entry.InTransaction(ctx, tx, scope); err != nil {
		return err
	}
	row, err := r.maker.Row(ctx, scope.Organization().ID(), e)
	if err != nil {
		return err
	}
	return recordsdb.New(tx).InsertEntry(ctx, recordsdb.InsertEntryParams{
		OrgID: row.OrgID, ID: row.ID, HappenedAt: row.At, Topic: string(row.Kind), Outcome: string(row.Outcome),
		ActorKind: string(row.Actor.Kind), ActorRef: optionalID(row.Actor.Ref), OnBehalfRef: optionalID(row.Actor.OnBehalfOf),
		Via: row.Actor.Via, TokenRef: optionalID(row.Actor.TokenRef), Operation: optionalText(row.Operation), Request: optionalText(row.Request),
		TargetTopic: row.Target.Kind, TargetID: row.Target.ID, Facts: row.Facts, EntrySum: row.Sum,
	})
}

// EndCall writes one api.call entry when changed is true, about the Organization, from the call in the context, and nothing when
// it is false.
func (r *Recorder) EndCall(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, changed bool) error {
	if !changed {
		return nil
	}
	if _, ok := entry.CallFrom(ctx); !ok {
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
