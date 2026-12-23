package work

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Unit is one piece of work for one Organization, in one transaction: what a module is handed by the API door, the stream door
// and the jobs server instead of the Organization's Scope. Only those kernel paths make one (Begin, rule work-mint); the zero
// Unit is ended from the start. Every method is safe to call after the work ended and then refuses (ErrUnitEnded) or returns
// zero values.
type Unit struct {
	scope    tenancy.Scope
	raw      tenancy.Tx
	tx       tenancy.Tx
	rec      entry.Recorder
	tally    *entry.Tally
	clock    clock.Clock
	actor    entry.Actor
	call     entry.Call
	module   string
	readOnly bool
	// hooks run after the unit's transaction committed (AfterCommit), at most maxHooks of them.
	hooks    []func()
	maxHooks int
	// gate is open while the unit may be used: from Begin until its end closes it or the context of its work ends (the request is
	// cancelled, the lease is lost). Every statement through the unit's handle passes it.
	gate gate
}

// alive says whether the unit may still be used: made by a kernel path, not ended, and its work's context not done.
func (u *Unit) alive() error {
	if u == nil {
		return ErrUnitEnded
	}
	return u.gate.err()
}

// Err returns nil while the unit may be used, and ErrUnitEnded after its work ended.
func (u *Unit) Err() error { return u.alive() }

// Organization is the id of the Organization the unit works for.
func (u *Unit) Organization() uuid.UUID {
	if u == nil {
		return uuid.Nil
	}
	return u.scope.Organization().ID()
}

// Slug is the slug of the Organization the unit works for.
func (u *Unit) Slug() string {
	if u == nil {
		return ""
	}
	return u.scope.Organization().Slug()
}

// Tx is the transaction of the unit, bound to its Organization, for the module's own generated queries. Every statement sent
// through it after the unit ended is refused with ErrUnitEnded, whoever kept it. It is read-only when the unit is.
func (u *Unit) Tx() tenancy.Tx {
	if u == nil || u.tx == nil {
		return tenancy.Guarded(nil, new(gate))
	}
	return u.tx
}

// ReadOnly says whether the unit may only read.
func (u *Unit) ReadOnly() bool { return u == nil || u.readOnly }

// Actor is who the work is done for, as the ledger names them.
func (u *Unit) Actor() entry.Actor {
	if u == nil {
		return entry.Actor{}
	}
	return u.actor
}

// Call is the request (or the job) the work belongs to: its operation and its id.
func (u *Unit) Call() entry.Call {
	if u == nil {
		return entry.Call{}
	}
	return u.call
}

// Module is the name of the module the work is for: the owner of the operation or of the kind of job.
func (u *Unit) Module() string {
	if u == nil {
		return ""
	}
	return u.module
}

// Now is the time on the kernel's clock.
func (u *Unit) Now() time.Time {
	if u == nil || u.clock == nil {
		return time.Time{}
	}
	return u.clock.Now()
}

// Record writes an entry of the ledger in the unit's transaction, in the name of the unit's actor and call. The kind must be one
// the unit's module declares (it starts with the module's name and a dot): ErrNotYourKind otherwise. A read-only unit records
// nothing (ErrReadOnly). An error means nothing was written, and the work must fail: a change and its entry commit together.
func (u *Unit) Record(ctx context.Context, e entry.Entry) error {
	if err := u.alive(); err != nil {
		return err
	}
	if u.readOnly {
		return ErrReadOnly
	}
	if !strings.HasPrefix(string(e.Kind), u.module+".") {
		return ErrNotYourKind
	}
	return u.rec.Record(entry.WithTally(ctx, u.tally), u.raw, u.scope, e)
}

// Kernel is what a part of the kernel needs to do work for a module inside the module's unit: the Scope and the transaction it
// is bound to. Only the kernel parts a module calls with its unit take one (KernelOf, rule unit-kernel): a function, not a method,
// so no interface or constraint of a generic reaches it from a module's code, and rule scope-type refuses a module's code that
// names the type. The rules hold reviewed code to the interface; what a unit commits is held by the database's check at commit.
type Kernel struct {
	Scope tenancy.Scope
	Tx    tenancy.Tx
}

// KernelOf gives a part of the kernel the unit's Scope and transaction, with a context that counts the entries the part records in
// it, so that a facade of the kernel (blob storage, the job queue) works in the module's transaction and its entries are seen by
// the end of the unit. It refuses an ended unit. It is a function, not a method of the unit: a module that is handed a unit can
// reach its methods without naming them (through a constraint of a generic, or an interface of its own), and it cannot reach a
// function it does not name, which the rule unit-kernel keeps to the kernel parts a module calls with its unit.
func KernelOf(ctx context.Context, u *Unit) (context.Context, Kernel, error) {
	if err := u.alive(); err != nil {
		return ctx, Kernel{}, err
	}
	return entry.WithTally(ctx, u.tally), Kernel{Scope: u.scope, Tx: u.raw}, nil
}

// OrganizationOf is the Organization a unit works for, for a part of the kernel that is asked about it inside the unit. It refuses an
// ended unit. It is a function, not a method, for the reason KernelOf is one.
func OrganizationOf(u *Unit) (tenancy.Organization, error) {
	if err := u.alive(); err != nil {
		return tenancy.Organization{}, err
	}
	return u.scope.Organization(), nil
}

// OrganizationSetting reads the Organization's own value for a setting of the unit's module, in the unit's transaction (one
// statement on a unique index): the value and true if the operator gave one, else false. The module is the unit's, so the work of
// one module never reads another's. It is the kernel's: a module reads its settings typed and checked, through module.Settings.
func OrganizationSetting(ctx context.Context, u *Unit, name string) (string, bool, error) {
	if err := u.alive(); err != nil {
		return "", false, err
	}
	return tenancy.ModuleSetting(ctx, u.Tx(), u.scope, u.module, name)
}

// AfterCommit registers fn to run once the unit's transaction has committed: never when it rolls back or its commit is refused,
// never inside the transaction, and only after the commit returned. It is for a kernel part to tell what is waiting in memory
// that a change is now visible (a Station waiting for work). A module may not register one: it is a function of the package, not
// a method of the unit, so a module cannot reach it through the unit, and it is not on the module's surface. fn takes nothing and
// must not use the unit, which has ended when it runs, nor write to the database. A panic in fn is contained and reported; it
// cannot change the outcome of the work. A unit takes at most Start.MaxAfterCommit of them (ErrTooManyHooks).
func AfterCommit(u *Unit, fn func()) error {
	if err := u.alive(); err != nil {
		return err
	}
	if fn == nil || len(u.hooks) >= u.maxHooks {
		return ErrTooManyHooks
	}
	u.hooks = append(u.hooks, fn)
	return nil
}
