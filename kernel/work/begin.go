package work

import (
	"context"
	"fmt"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Start is what a kernel path says about the unit it begins.
type Start struct {
	// Scope is the Organization, and Tx the transaction the path opened for it through the tenancy door, with the options of a
	// unit (Checker.Unit), in the context Begin is given.
	Scope tenancy.Scope
	Tx    tenancy.Tx
	// Module owns the work: the module of the operation or of the kind of job.
	Module string
	// ReadOnly makes a unit that only reads; Recorder and Checker may then be nil.
	ReadOnly bool
	// Recorder writes the unit's entries; Checker is the end check of the transaction. Both are required unless ReadOnly.
	Recorder entry.Recorder
	Checker  *Checker
	Clock    clock.Clock
	// MaxAfterCommit is the most after-commit functions the unit takes (default DefaultMaxAfterCommit).
	MaxAfterCommit int
	// Report is told of an after-commit function that panicked; nil drops the report.
	Report func(error)
}

// DefaultMaxAfterCommit is the most after-commit functions a unit takes when its Start says nothing.
const DefaultMaxAfterCommit = 8

// End is the kernel path's hold on a unit it began: the module never sees it. It keeps its own copy of whether the unit is
// read-only, so nothing done to the unit changes what the check does.
type End struct {
	u        *Unit
	checker  *Checker
	readOnly bool
	report   func(error)
}

// Begin makes the unit of the work of a kernel path (the API door, the stream door, the jobs server, and the test helpers that
// stand in for them: rule work-mint). The actor and the call are those the context carries, which only those paths set. It
// returns the context the module's code runs in (it counts the entries written in the unit's transaction), the unit, and the
// End the path closes the unit with.
func Begin(ctx context.Context, s Start) (context.Context, *Unit, *End, error) {
	switch {
	case s.Tx == nil, s.Scope.IsZero(), s.Module == "", s.Clock == nil:
		return ctx, nil, nil, ErrBadStart
	case !s.ReadOnly && (s.Recorder == nil || !s.Checker.made()):
		return ctx, nil, nil, ErrBadStart
	case entry.TallyFrom(ctx).Of(s.Tx):
		return ctx, nil, nil, ErrBadStart // a second unit in one transaction would count the entries of the first
	case !tenancy.CheckedUnit(ctx, s.Tx):
		return ctx, nil, nil, ErrBadStart // the database checks a unit's transaction at its commit only when bound for a unit
	}
	return begin(ctx, s)
}

func begin(ctx context.Context, s Start) (context.Context, *Unit, *End, error) {
	actor, _ := entry.ActorFrom(ctx)
	call, _ := entry.CallFrom(ctx)
	u := &Unit{
		scope: s.Scope, raw: s.Tx, rec: s.Recorder, clock: s.Clock, actor: actor, call: call,
		module: s.Module, readOnly: s.ReadOnly, maxHooks: s.MaxAfterCommit,
	}
	if u.maxHooks <= 0 {
		u.maxHooks = DefaultMaxAfterCommit
	}
	u.gate.done = ctx.Done()
	u.gate.open.Store(true)
	u.tx = tenancy.Guarded(s.Tx, &u.gate)
	tally := entry.NewTally(s.Recorder, s.Tx, u.tx, s.Scope.Organization().ID())
	u.tally = tally
	return entry.WithTally(ctx, tally), u, &End{u: u, checker: s.Checker, readOnly: s.ReadOnly, report: s.Report}, nil
}

// Close ends the unit: from now on it refuses every use, and every statement through its transaction's handle. The path closes
// it as soon as the module's code returns, before it checks, records the call and commits.
func (e *End) Close() {
	if e != nil && e.u != nil {
		e.u.gate.shut()
	}
}

// Check is the end of a unit that may write, run in its transaction before the commit, after Close. It says whether the
// transaction changed something (an entry was written, or a row of a table behind the wall), and refuses one that wrote a row of a
// table behind the wall that is not bookkeeping while it recorded nothing (an *UnrecordedError, which is ErrUnrecorded): the
// path must then roll the transaction back.
//
// It costs nothing when an entry was written, and one statement that reads one setting of the transaction when none was: the mark
// of the tables behind the wall the transaction wrote, which the database's triggers leave.
func (e *End) Check(ctx context.Context) (changed bool, err error) {
	if e == nil || e.u == nil {
		return false, ErrBadStart
	}
	if e.readOnly {
		return false, nil
	}
	if e.u.tally.Wrote() {
		return true, nil
	}
	return e.checker.check(ctx, e.u.raw)
}

// Committed runs the unit's after-commit functions, in the order they were registered, each to its end before the next. The kernel
// path calls it once its transaction's commit returned without an error, and never otherwise; a second call runs nothing. A
// function that panics is reported (Start.Report) and the others still run; nothing it does changes the outcome of the work.
func (e *End) Committed(ctx context.Context) {
	if e == nil || e.u == nil {
		return
	}
	e.u.gate.shut()
	hooks := e.u.hooks
	e.u.hooks = nil
	for _, fn := range hooks {
		err := spawn.Go(ctx, "work: after commit", func(context.Context) error {
			fn()
			return nil
		}).Wait(ctx)
		if err != nil && e.report != nil {
			e.report(fmt.Errorf("work: an after-commit function failed: %w", err))
		}
	}
}
