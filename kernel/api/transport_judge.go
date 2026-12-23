package api

import (
	"context"
	"errors"
	"sync"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/door"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// RefChange is one ref a push asks to move: the object ids it is to move from and to, all zeros standing for none, so a make has a zero
// Old and a delete a zero New.
type RefChange struct{ Ref, Old, New string }

// RefBypass is a rule a push bypassed: the rule, what it forbade, its pattern and the reason those who bypass it were given.
type RefBypass struct {
	Rule    uuid.UUID
	Kind    string
	Pattern string
	Reason  string
}

// RefPlan is what the judge of a module says of a push it did not refuse.
type RefPlan struct {
	// DenyNonFastForward says Git must refuse every update of the push that is not a fast-forward, because a rule that covers a ref of the
	// push forbids it and the pusher cannot bypass the rule.
	DenyNonFastForward bool
	// Bypassed are the rules the push bypasses, by ref; the record of the push carries them for the refs Git acknowledges.
	Bypassed map[string][]RefBypass
}

// RefusedPush is the judge's refusal of a push, in words the pusher is shown. Record, when set, is the entry of the refusal: the door
// writes it on the trail, in the name of the pusher, in a unit of its own (the judge's own unit reads only), and a push is refused
// whether or not that succeeds. Answer, when set, is what the caller of an operation that moves a ref is told instead of the message (a merge
// says everything it waits for).
type RefusedPush struct {
	Message string
	Record  *entry.Entry
	Answer  error
}

// Error is the message.
func (e *RefusedPush) Error() string { return e.Message }

// TransportJudge judges the refs of a push before Git runs. The unit is read-only and acts in the name of the pusher. An error that is a
// *RefusedPush refuses the push with its message; any other error refuses it without one, because the rules could not be read.
type TransportJudge func(ctx context.Context, u *work.Unit, repository uuid.UUID, changes []RefChange) (RefPlan, error)

// judgement keeps what the judge said of a request until the push is recorded.
type judgement struct {
	mu   sync.Mutex
	plan RefPlan
	// told says that the refusal of the push is on the trail, or on its way there: the push is judged again while its pack comes in, and one
	// refusal has one entry.
	told bool
}

// tellOnce says whether the refusal is to be written, which it is once.
func (j *judgement) tellOnce() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	first := !j.told
	j.told = true
	return first
}

func (j *judgement) keep(p RefPlan) {
	j.mu.Lock()
	j.plan = p
	j.mu.Unlock()
}

func (j *judgement) bypassedOf(ref string) []RefBypass {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]RefBypass(nil), j.plan.Bypassed[ref]...)
}

// judgeFunc closes over values, never the decide unit. The role calls it once the commands of a push are read, again while the pack comes in,
// and before Git starts. Each time is a short read-only unit of its own, so a right that ended and a rule that was made hold at once.
func (d *transportDoor) judgeFunc(org tenancy.Organization, repository uuid.UUID, caller door.Caller, judged *judgement) func(context.Context, []RefChange) (RefPlan, error) {
	return func(request context.Context, changes []RefChange) (RefPlan, error) {
		ctx, cancel := context.WithTimeout(request, d.cfg.DecideTimeout)
		defer cancel()
		var plan RefPlan
		err := door.Org(ctx, d.cfg.Organizations.Scope(org), true, d.cfg.Recorder, door.Unit{Module: d.cfg.Module, Checker: d.cfg.Units, Clock: d.cfg.Clock}, &caller,
			func(ctx context.Context, _ tenancy.Tx, u *work.Unit) (bool, error) {
				var err error
				plan, err = d.cfg.Judge(ctx, u, repository, changes)
				return false, err
			})
		if err != nil {
			var refused *RefusedPush
			if errors.As(err, &refused) {
				if judged.tellOnce() {
					// Whoever asked may give up on the answer, or be ended by it: the entry is written all the same.
					kept, done := tenancy.Cleanup(request)
					d.recordRefusal(kept, org, caller, refused)
					done()
				}
				return RefPlan{}, refused
			}
			return RefPlan{}, err
		}
		judged.keep(plan)
		return plan, nil
	}
}

// recordRefusal writes the entry of a refused push, when the judge gave one. It has its own deadline, because the judge's may be spent,
// and a failure to write is logged and changes nothing about the refusal.
func (d *transportDoor) recordRefusal(ctx context.Context, org tenancy.Organization, caller door.Caller, refused *RefusedPush) {
	if refused.Record == nil || d.cfg.Recorder == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, d.cfg.RecordTimeout)
	defer cancel()
	if err := door.Record(ctx, d.cfg.Organizations.Scope(org), d.cfg.Recorder, caller, *refused.Record); err != nil && d.cfg.Logger != nil {
		d.cfg.Logger.ErrorContext(ctx, "the refusal of a push was not recorded", "module", d.cfg.Module, "error", err)
	}
}
