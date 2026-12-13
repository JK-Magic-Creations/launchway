package work

import (
	"context"
	"strings"
	"sync/atomic"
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
	// done is closed when the context of the work ends (the request is cancelled, the lease is lost).
	done <-chan struct{}
	live atomic.Bool
}

// alive says whether the unit may still be used: made by a kernel path, not ended, and its work's context not done.
func (u *Unit) alive() error {
	if u == nil || !u.live.Load() {
		return ErrUnitEnded
	}
	select {
	case <-u.done:
		return ErrUnitEnded
	default:
		return nil
	}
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
		return tenancy.Guarded(nil, func() error { return ErrUnitEnded })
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
// is bound to. Only the kernel parts a module calls with its unit take
// one (rule unit-kernel), and a module can hold no value of the type (rule scope-type: it carries a Scope).
type Kernel struct {
	Scope tenancy.Scope
	Tx    tenancy.Tx
}

// Kernel gives a part of the kernel the unit's Scope and transaction, with a context that counts the entries the part records in
// it, so that a facade of the kernel (blob storage, the job queue) works in the module's transaction and its entries are seen by
// the end of the unit. It refuses an ended unit.
func (u *Unit) Kernel(ctx context.Context) (context.Context, Kernel, error) {
	if err := u.alive(); err != nil {
		return ctx, Kernel{}, err
	}
	return entry.WithTally(ctx, u.tally), Kernel{Scope: u.scope, Tx: u.raw}, nil
}
