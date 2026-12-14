// Package door is the one place the API part opens a transaction for work a request asked for, and the one place it says who is
// acting. Before a transaction opens, the door puts the caller (entry.WithActor) and the request (entry.WithCall) in the context,
// so every entry a handler records is written in that name and no handler can write in another's. A change made through it
// leaves its ledger entry in the same transaction (entry.Recorder.EndCall), so a change exists if and only if its entry does, and
// no handler (of a request, a stream or a global route) can make one without it. A handler inside an Organization is given the
// unit of work of its module (kernel/work), which the door begins and ends; it never holds the Organization's scope. Only this package of the API part sets the actor
// (quality/rules.json, rule actor-context); global work goes through the recorded door of the tenancy part (admin.Global), which
// writes the entry of the installation's trail in its own transaction.
package door

import (
	"context"
	"errors"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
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

// Unit is what the door needs to begin the unit of work a handler is given: the module that owns the operation, the end check
// of the transaction and the kernel's clock.
type Unit struct {
	Module  string
	Checker *work.Checker
	Clock   clock.Clock
	// Report is told of an after-commit function of a unit that failed (work.Start.Report).
	Report func(error)
}

// Org runs fn in a transaction bound to the Organization of the scope (read-only when asked), in the caller's name, and hands it
// the unit of work of the module (work.Begin): fn gives the module the unit, never the scope. When fn returns, the unit ends. When
// the work is not read-only, the door then checks the transaction (work.End.Check): one that wrote a row behind the wall that is
// not bookkeeping and recorded nothing is refused and rolls back (work.ErrUnrecorded), and the database refuses the commit of one
// that wrote such a row past the check (work.AtCommit gives the same error); one that changed something is ended with
// exactly one rec.EndCall before the commit, unless fn says it only replayed a stored answer. Whether something changed is the
// kernel's finding, never the handler's word: the entry and the change commit together or not at all. Work that fails ends no
// call. A nil c is work of the server's own that no request asked for, and ends none.
func Org(ctx context.Context, scope tenancy.Scope, readOnly bool, rec entry.Recorder, unit Unit, c *Caller, fn func(ctx context.Context, tx tenancy.Tx, u *work.Unit) (replayed bool, err error)) error {
	ending := c != nil && !readOnly
	if ending && rec == nil {
		return ErrNoRecorder
	}
	if c != nil {
		ctx = As(ctx, *c)
	}
	var last *work.End // the unit of the attempt that committed: an attempt tried again rolled back, and its functions with it
	err := work.AtCommit(inOrg(rec)(ctx, scope, unit.Checker.Unit(tenancy.Options{ReadOnly: readOnly}), func(ctx context.Context, tx tenancy.Tx) error {
		uctx, u, end, err := work.Begin(ctx, work.Start{
			Scope: scope, Tx: tx, Module: unit.Module, ReadOnly: readOnly, Recorder: rec, Checker: unit.Checker, Clock: unit.Clock, Report: unit.Report,
		})
		if err != nil {
			return err
		}
		last = end
		replayed, err := fn(uctx, tx, u)
		end.Close()
		if err != nil || readOnly {
			return err
		}
		changed, err := end.Check(ctx)
		if err != nil || !changed || replayed || !ending {
			return err
		}
		return rec.EndCall(ctx, tx, scope)
	}))
	if err == nil {
		last.Committed(ctx)
	}
	return err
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
	return readOn(ctx, scope, rec, c, tenancy.Options{}, fn)
}

// ErrReadChanged means the handler of a recorded read changed something: it wrote a row or recorded an entry of its own. A read
// changes nothing; the read is refused and rolls back.
var ErrReadChanged = errors.New("door: a recorded read changed something")

// ReadUnit is Read for the handler of a recorded read, which is given the unit of work of the module that owns the operation
// (work.Begin) on a transaction bound for a unit, so the database checks it at its commit like any unit's. read runs the
// handler; when it returns, the unit ends and its end check runs, before the read's entry is written: a read that wrote a row
// behind the wall that needs an entry is refused (work.ErrUnrecorded), and one that wrote any other row or recorded an entry of
// its own is refused as a change (ErrReadChanged). Only then does record write the read's entry, in the same transaction. That
// entry is a record of the ledger, which would clear the check at commit for any write in the transaction; the end check before
// it is what keeps it from clearing a write of the handler. A read whose entry is not written (record writes none, as the
// windowed count of a minute does) wrote nothing behind the wall, and commits with nothing to check.
func ReadUnit(ctx context.Context, scope tenancy.Scope, rec entry.Recorder, unit Unit, c Caller, read func(ctx context.Context, u *work.Unit) error,
	record func(ctx context.Context, tx tenancy.Tx) error) error {
	return work.AtCommit(readOn(ctx, scope, rec, c, unit.Checker.Unit(tenancy.Options{}), func(ctx context.Context, tx tenancy.Tx) error {
		uctx, u, end, err := work.Begin(ctx, work.Start{Scope: scope, Tx: tx, Module: unit.Module, Recorder: rec, Checker: unit.Checker, Clock: unit.Clock})
		if err != nil {
			return err
		}
		err = read(uctx, u)
		end.Close()
		if err != nil {
			return err
		}
		changed, err := end.Check(ctx)
		switch {
		case err != nil:
			return err
		case changed:
			return ErrReadChanged
		}
		return record(ctx, tx)
	}))
}

// readOn is Read with the options of the transaction.
func readOn(ctx context.Context, scope tenancy.Scope, rec entry.Recorder, c Caller, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	if rec == nil {
		return ErrNoRecorder
	}
	ctx = As(ctx, c)
	ran := false
	err := inOrg(rec)(ctx, scope, opts, func(ctx context.Context, tx tenancy.Tx) error {
		ran = true
		return fn(ctx, tx)
	})
	if ran || !errors.Is(err, tenancy.ErrSuspended) {
		return err
	}
	if a, ok := rec.(around); ok {
		return a.Around(ctx, admin.Operate, scope, opts, fn)
	}
	return admin.Operate(ctx, scope, opts, fn)
}

// opener opens a transaction of an Organization: tenancy.InOrg, or another door of the kernel with the same shape.
type opener = func(ctx context.Context, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error

// around is a Recorder that opens the transactions it records in through a door it is given (the test double of the recorder,
// internal/testlib/recordtest).
type around interface {
	Around(ctx context.Context, open opener, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error
}

// selfOpener is a Recorder that must see how the transactions it records in end, and so opens them itself through tenancy.InOrg:
// the test double of the recorder, which keeps the entries of a transaction that committed and drops the others.
type selfOpener interface {
	InOrg(ctx context.Context, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error
}

// inOrg is how the door opens a transaction of an Organization: tenancy.InOrg, or the recorder's own when it opens them.
func inOrg(rec entry.Recorder) func(ctx context.Context, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	if o, ok := rec.(selfOpener); ok {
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
