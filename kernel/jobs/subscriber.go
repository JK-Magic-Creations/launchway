package jobs

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// EnqueueSubscriber adds, through j, a job of another module's kind to the queue of the unit's Organization, in the unit's transaction. It is
// the one way a job is queued for a kind that is not the unit's own module's: the kernel's signal delivery (module.Signals) uses it,
// after it has checked that the kind is the handler a module declared for the signal. It is not given to modules.
func EnqueueSubscriber(ctx context.Context, j *Units, u *work.Unit, kind string, payload any, opts ...Option) (JobID, error) {
	q, err := j.queue()
	if err != nil {
		return JobID{}, err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return JobID{}, err
	}
	return q.q.Enqueue(ctx, k.Tx, k.Scope, kind, payload, opts...)
}
