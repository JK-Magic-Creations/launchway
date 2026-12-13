package entry

import (
	"context"
	"reflect"
	"sync/atomic"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Tally says whether an entry was written in one transaction, by one Recorder, for one Organization: an entry of a declared kind
// other than the call's own (CallKind), which the door writes after the work and which says nothing of what the work changed.
// The kernel path that starts a unit of work makes one for the unit and puts it in the context (WithTally, rule entry-tally),
// and the unit's Recorder marks it after it has written an entry (Tallied). The end of the unit reads it: a unit that wrote an
// entry needs no other check, so the check costs nothing on the common path.
//
// Only an entry of the unit's own Recorder, in the unit's own transaction, for the unit's own Organization marks it: an entry
// another Recorder wrote, one written in another transaction (a context kept from an earlier unit on the same connection), or one
// of another Organization leaves the unit to the full check.
type Tally struct {
	rec    Recorder
	tx     tenancy.Tx
	handle tenancy.Tx
	org    uuid.UUID
	wrote  atomic.Bool
}

// NewTally makes the tally of the entries rec writes for the Organization org in the transaction tx, straight or through the
// unit's guarded handle on it (the form a kernel part is given).
func NewTally(rec Recorder, tx, handle tenancy.Tx, org uuid.UUID) *Tally {
	return &Tally{rec: rec, tx: tx, handle: handle, org: org}
}

// Wrote says whether an entry other than the call's own was written in the transaction.
func (t *Tally) Wrote() bool { return t != nil && t.wrote.Load() }

// Of says whether the tally is that of the transaction tx: a path asks it before it begins a second unit in a transaction.
func (t *Tally) Of(tx tenancy.Tx) bool {
	return t != nil && tx != nil && (same(t.tx, tx) || same(t.handle, tx))
}

type tallyKey struct{}

// WithTally returns a context that carries the tally of a unit's transaction. Only the kernel's unit of work calls it (rule
// entry-tally), so nothing else can make a transaction look recorded.
func WithTally(ctx context.Context, t *Tally) context.Context {
	return context.WithValue(ctx, tallyKey{}, t)
}

// TallyFrom returns the tally the context carries, or nil.
func TallyFrom(ctx context.Context) *Tally {
	if t, ok := ctx.Value(tallyKey{}).(*Tally); ok {
		return t
	}
	return nil
}

// Tallied marks the tally the context carries when the Recorder rec wrote an entry of kind k for the Organization org in the
// transaction tx. A Recorder calls it after the entry is written (rule entry-tally). It marks nothing for an entry of CallKind,
// a context with no tally, or an entry of another Recorder, transaction or Organization than the tally's.
func Tallied(ctx context.Context, rec Recorder, tx tenancy.Tx, org uuid.UUID, k Kind) {
	t := TallyFrom(ctx)
	if t == nil || k == CallKind || tx == nil || org != t.org || !t.Of(tx) || !same(t.rec, rec) {
		return
	}
	t.wrote.Store(true)
}

// same says whether a and b are the one value; values of a type that cannot be compared are never the same.
func same(a, b any) bool {
	if a == nil || b == nil {
		return false
	}
	ta, tb := reflect.TypeOf(a), reflect.TypeOf(b)
	return ta == tb && ta.Comparable() && a == b
}
