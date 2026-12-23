package agent

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// What an earlier run of the program kept is sent beside the claims, for as long as anything is kept: the server may be in trouble for longer
// than one call is tried. Meanwhile the leases of those items are renewed, as the leases of items that run are.

const (
	redeliverLimit = 5 * time.Minute // the longest wait between two tries to send what is kept
	holdEvery      = 10 * time.Second
	holdSlowest    = 30 * time.Second
)

// startDelivery sends what an earlier run of the program kept and tells the server that the run ended. With nothing kept both happen before
// the first claim. With something kept the leases are renewed first, so that the claim does not take it back, and both happen in a task of
// their own, so that new work is not held up.
func (r *run) startDelivery(ctx context.Context) error {
	if !r.anyKept() {
		r.deliver() // nothing to send: the handlers tidy what they left
		if ended(ctx) {
			return nil
		}
		return r.sayStarted(ctx)
	}
	period := r.holdKept(ctx)
	r.delivery = spawn.Go(ctx, "deliver what was kept", func(c context.Context) error {
		r.redeliver(c, period)
		return nil
	})
	return nil
}

// endDelivery waits for the task of startDelivery, once the loop stops.
func (r *run) endDelivery(ctx context.Context) {
	r.stopCancel()
	if r.delivery == nil {
		return
	}
	if err := r.delivery.Wait(ctx); err != nil && !errors.Is(err, context.Canceled) {
		r.a.cfg.Log.Warn("the sending of what was kept ended with an error", "error", err)
	}
}

// redeliver tries to send what is kept until nothing is, with a growing wait, and then tells the server that the earlier run ended: before
// that, the server would call the kept work lost. The other items of that run are lost when their leases end.
func (r *run) redeliver(ctx context.Context, period time.Duration) {
	hctx, cancel := context.WithCancel(ctx)
	holder := spawn.Go(hctx, "hold what is kept", func(c context.Context) error {
		return wait.EveryOn(c, r.a.cfg.Pacer, period, func(c context.Context) { r.holdKept(c) })
	})
	defer func() {
		cancel()
		if err := holder.Wait(r.root); err != nil && !errors.Is(err, context.Canceled) {
			r.a.cfg.Log.Warn("the renewals of what is kept ended with an error", "error", err)
		}
	}()
	for attempt := 1; !ended(ctx); attempt++ {
		r.deliver()
		if ended(ctx) {
			return
		}
		next := min(r.a.cfg.Jitter(wait.Backoff(attempt, backoffFirst, redeliverLimit)), redeliverLimit)
		if !r.anyKept() {
			again, err := r.tellStarted(ctx, attempt)
			if err != nil {
				r.fail(err)
			}
			if !again {
				return
			}
			next = r.backoff(attempt)
		}
		if r.a.cfg.Wait(ctx, "the next try to send what was kept", next) != nil {
			return
		}
	}
}

// deliver has each handler send what it kept, once.
func (r *run) deliver() {
	for kind, h := range r.a.handlers {
		d, ok := h.(Deliverer)
		if !ok || ended(r.stopCtx) {
			continue
		}
		w := Work{Kind: kind, Client: r.a.cfg.Client, Retry: r.again, Stopping: r.stopCtx.Done(), Clock: r.a.cfg.Clock}
		if err := d.Deliver(r.stopCtx, w); err != nil && !ended(r.stopCtx) {
			r.a.cfg.Log.Warn("what an earlier run of the program finished was not all sent", "kind", kind, "error", err)
		}
	}
}

func (r *run) kept() []KeptItem {
	var kept []KeptItem
	for _, h := range r.a.handlers {
		if d, is := h.(Deliverer); is {
			kept = append(kept, d.Kept()...)
		}
	}
	return kept
}

func (r *run) anyKept() bool { return len(r.kept()) > 0 }

// holdKept renews the lease of each kept item once, and returns how long until the next renewal. A renewal that is refused or not answered
// changes nothing here: the sending of the result finds what the server says.
func (r *run) holdKept(ctx context.Context) time.Duration {
	period := holdSlowest
	for _, k := range r.kept() {
		if k.Item == uuid.Nil {
			continue
		}
		lease, err := r.a.cfg.Server.Renew(ctx, k.Item, k.Fence)
		if err != nil {
			r.a.cfg.Log.Debug("the lease of a kept item was not renewed", "item", k.Item.String(), "error", err)
		}
		every := time.Duration(lease.RenewInSeconds) * time.Second
		if every <= 0 {
			every = holdEvery
		}
		period = min(period, max(every, minRenewPeriod))
	}
	return period
}

// sayStarted tells the server, before the first claim, that nothing runs of what an earlier run of the program held: those items are lost now and
// not when their leases end. It is tried again until the server answers.
func (r *run) sayStarted(ctx context.Context) error {
	for attempt := 1; ; attempt++ {
		again, err := r.tellStarted(ctx, attempt)
		if !again {
			return err
		}
		if !r.pause("the server to answer", r.backoff(attempt)) {
			return nil
		}
	}
}

// tellStarted says it once. again says that the server did not answer; an error is the server's refusal of the Station. A server that does
// not know the call finds the items lost by their leases.
func (r *run) tellStarted(ctx context.Context, attempt int) (again bool, err error) {
	err = r.a.cfg.Server.DropEarlier(ctx, false)
	switch {
	case err == nil, ended(ctx):
		return false, nil
	case errors.Is(err, client.ErrRefused):
		return false, err
	case !client.MayTryAgain(err):
		r.a.cfg.Log.Warn("the server did not take the word that an earlier run ended; what it held is lost when its leases end", "error", err)
		return false, nil
	}
	r.a.cfg.Log.Warn("the server did not answer the word that an earlier run ended; trying again", "error", err, "attempt", attempt)
	return true, nil
}
