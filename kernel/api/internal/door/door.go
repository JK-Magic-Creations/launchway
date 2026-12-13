// Package door is the one place the API part opens a transaction for work a request asked for, and the one place it says who is
// acting. Before a transaction opens, the door puts the caller (entry.WithActor) and the request (entry.WithCall) in the context,
// so every entry a handler records is written in that name and no handler can write in another's. A change made through it
// leaves its ledger entry in the same transaction (entry.Recorder.EndCall), so a change exists if and only if its entry does, and
// no handler (of a request, a stream or a global route) can make one without it. Only this package of the API part sets the actor
// (quality/rules.json, rule actor-context); global work goes through the recorded door of the tenancy part (admin.Global), which
// writes the entry of the installation's trail in its own transaction.
package door

import (
	"context"
	"errors"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// ErrNoRecorder means a door was asked for a change with no Recorder to write its entry.
var ErrNoRecorder = errors.New("door: no recorder")

// Caller is who asked and through what: the actor as the ledger names it, and the call (operation, method, request id).
type Caller struct {
	Actor entry.Actor
	Call  entry.Call
}

// As returns the context of the work of a request: it carries the caller and the call, for every entry written in it.
func As(ctx context.Context, c Caller) context.Context {
	return entry.WithCall(entry.WithActor(ctx, c.Actor), c.Call)
}

// Org runs fn in a transaction bound to the Organization of the scope (read-only when asked), in the caller's name. When the work
// is not read-only, the door ends the call with exactly one rec.EndCall, after fn and before the commit, with fn's own word on
// whether it changed something: the entry and the change commit together or not at all. Work that fails ends no call. A nil c is
// work of the server's own that no request asked for, and ends none.
func Org(ctx context.Context, scope tenancy.Scope, readOnly bool, rec entry.Recorder, c *Caller, fn func(ctx context.Context, tx tenancy.Tx) (changed bool, err error)) error {
	ending := c != nil && !readOnly
	if ending && rec == nil {
		return ErrNoRecorder
	}
	if c != nil {
		ctx = As(ctx, *c)
	}
	return inOrg(rec)(ctx, scope, tenancy.Options{ReadOnly: readOnly}, func(ctx context.Context, tx tenancy.Tx) error {
		changed, err := fn(ctx, tx)
		if err != nil || !ending {
			return err
		}
		return rec.EndCall(ctx, tx, scope, changed)
	})
}

// Record writes one entry in a transaction of its own, bound to the Organization of the scope, in the caller's name: the record of
// something that changed nothing (a denial), which has no transaction of a change to ride in. It opens the door as Read does, so
// an Organization that is suspended keeps the record; one being deleted takes none (tenancy.ErrGone).
func Record(ctx context.Context, scope tenancy.Scope, rec entry.Recorder, c Caller, e entry.Entry) error {
	if rec == nil {
		return ErrNoRecorder
	}
	return Read(ctx, scope, rec, c, func(ctx context.Context, tx tenancy.Tx) error {
		return rec.Record(ctx, tx, scope, e)
	})
}

// Read runs fn, a read whose record is written in the same transaction, for the caller. The transaction is read-write, so the
// record can ride in it, and goes through the ordinary door of the Organization (the recorder's InOrg, as Org does), with no power
// beyond what any write of an active Organization has. Only when that door refuses the Organization as suspended, before fn ran,
// is fn run through the narrow mode that may write while it is suspended (admin.Operate), for that one Organization's record:
// a suspended Organization's members may still read, and the record of their read must still be kept. An Organization being
// deleted is refused by both.
func Read(ctx context.Context, scope tenancy.Scope, rec entry.Recorder, c Caller, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	if rec == nil {
		return ErrNoRecorder
	}
	ctx = As(ctx, c)
	ran := false
	err := inOrg(rec)(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		ran = true
		return fn(ctx, tx)
	})
	if ran || !errors.Is(err, tenancy.ErrSuspended) {
		return err
	}
	if a, ok := rec.(around); ok {
		return a.Around(ctx, admin.Operate, scope, tenancy.Options{}, fn)
	}
	return admin.Operate(ctx, scope, tenancy.Options{}, fn)
}

// around is a Recorder that opens the transactions it records in through a door it is given (entry.MemoryRecorder).
type around interface {
	Around(ctx context.Context, open entry.Opener, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error
}

// opener is a Recorder that must see how the transactions it records in end, and so opens them itself through tenancy.InOrg: the
// recorder of the tests (entry.MemoryRecorder), which keeps the entries of a transaction that committed and drops the others.
type opener interface {
	InOrg(ctx context.Context, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error
}

// inOrg is how the door opens a transaction of an Organization: tenancy.InOrg, or the recorder's own when it opens them.
func inOrg(rec entry.Recorder) func(ctx context.Context, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	if o, ok := rec.(opener); ok {
		return o.InOrg
	}
	return tenancy.InOrg
}

// Global runs fn in a transaction bound to no Organization through the tenancy part's recorded door: the entry of the installation's
// trail, of the kind given, is written in the same transaction, so the work and its entry commit together. The caller and the call
// are in the context of fn.
func Global(ctx context.Context, cell *admin.Cell, kind string, c Caller, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	return admin.Global(As(ctx, c), cell, kind, fn)
}
