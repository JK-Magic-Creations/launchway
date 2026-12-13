package work

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Participant is a module's part in the deletion of an Organization, in the module's terms: it never holds a Scope or opens the
// tenancy door. The kernel adapts it into the tenancy part's participant (Participate) and places it in the cell's order: after
// the keys (crypt is always first), dependents before what they need.
type Participant interface {
	// Refuse is asked before the deletion begins, with a read-only unit: it returns Refused(reason) to stop the deletion, or nil.
	// Any other error is a failure to answer, and the deletion does not begin either.
	Refuse(ctx context.Context, u *Unit) error
	// Erase removes a bounded amount of what the module keeps of the Organization being deleted and says whether none is left.
	// It is called again until it says done, from any server, also after done; erasing what is gone is not an error. It erases
	// without the Organization's keys, which are destroyed first.
	Erase(ctx context.Context, e *Erasure) (done bool, err error)
}

// Refused is how Participant.Refuse refuses a deletion, with the reason.
func Refused(reason error) error { return tenancy.Refused(reason) }

// Erasure is a module's door to the rows of an Organization being deleted: it opens on that Organization only, and only while
// it is being deleted. A module must not add rows through it.
type Erasure struct {
	e     *tenancy.Erasure
	clock clock.Clock
}

// Organization is the id of the Organization being deleted.
func (e *Erasure) Organization() uuid.UUID {
	if e == nil {
		return uuid.Nil
	}
	return e.e.Organization()
}

// Now is the time on the kernel's clock.
func (e *Erasure) Now() time.Time {
	if e == nil || e.clock == nil {
		return time.Time{}
	}
	return e.clock.Now()
}

// Do runs fn in a transaction bound to the Organization being deleted. The handle fn is given refuses every statement after fn
// returns.
func (e *Erasure) Do(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	if e == nil || e.e == nil {
		return ErrBadStart
	}
	return e.e.InOrg(ctx, tenancy.Options{}, func(ctx context.Context, raw tenancy.Tx) error {
		var live atomic.Bool
		live.Store(true)
		defer live.Store(false)
		return fn(ctx, tenancy.Guarded(raw, func() error {
			if !live.Load() {
				return ErrUnitEnded
			}
			return nil
		}))
	})
}

// Participate adapts a module's participant into the tenancy part's, under the module's name.
func Participate(module string, p Participant, clk clock.Clock) tenancy.Participant {
	return participant{module: module, p: p, clock: clk}
}

type participant struct {
	module string
	p      Participant
	clock  clock.Clock
}

func (a participant) Name() string { return a.module }

// Refuse opens the Organization read-only, through the door the tenancy part lets a participant read through while a deletion
// starts, and asks the module with a read-only unit that ends when it answers.
func (a participant) Refuse(ctx context.Context, scope tenancy.Scope) error {
	var answer error
	err := tenancy.InOrg(ctx, scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		ctx, u, end, err := begin(ctx, Start{Scope: scope, Tx: tx, Module: a.module, ReadOnly: true, Clock: a.clock})
		if err != nil {
			return err
		}
		defer end.Close()
		answer = a.p.Refuse(ctx, u)
		return nil
	})
	if err != nil {
		return err
	}
	return answer
}

func (a participant) Erase(ctx context.Context, e *tenancy.Erasure) (bool, error) {
	return a.p.Erase(ctx, &Erasure{e: e, clock: a.clock})
}
