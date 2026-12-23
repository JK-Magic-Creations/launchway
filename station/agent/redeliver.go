package agent

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// What a Deliverer keeps, from an earlier run of the program or from a step of this one whose result the server did not take, is sent beside the
// claims for as long as it is kept: the server may be in trouble for longer than one call is tried. Meanwhile the leases of those items are
// renewed, as the leases of items that run are.

const (
	redeliverLimit = 5 * time.Minute // the longest wait between two tries to send what is kept
	holdEvery      = 10 * time.Second
)

// startDelivery sends what an earlier run of the program kept, tells the server that the run ended, and starts the task that sends what is kept
// from then on. With no result waiting the word is said before the first claim. With one waiting the leases are renewed first, so that the
// claim does not take it back, and the task says the word, so that new work is not held up.
func (r *run) startDelivery(ctx context.Context) error {
	isTold := !isAwaited(r.kept())
	if isTold {
		r.deliver() // nothing to send: the handlers tidy what they left
		if ended(ctx) {
			return nil
		}
		if err := r.sayStarted(ctx); err != nil {
			return err
		}
	} else {
		r.holdKept(ctx)
	}
	if r.hasDeliverer() {
		r.delivery = spawn.Go(ctx, "deliver what is kept", func(c context.Context) error {
			r.redeliver(c, isTold)
			return nil
		})
	}
	return nil
}

// wake tells the task of startDelivery that something may be kept now.
func (r *run) wake() {
	select {
	case r.woken <- struct{}{}:
	default:
	}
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

// redeliver sends what is kept, with a growing wait between two tries, and waits to be woken while nothing is. Unless it was said already,
// it tells the server that the earlier run ended once no result waits: before that, the server would call the kept work lost. The other
// items of that run are lost when their leases end.
func (r *run) redeliver(ctx context.Context, isTold bool) {
	end := r.holding(ctx)
	defer end()
	for attempt := 1; !ended(ctx); attempt++ {
		if isTold && isNone(r.kept()) {
			select {
			case <-r.woken:
				attempt = 0
			case <-ctx.Done():
			}
			continue
		}
		if !isNone(r.kept()) {
			r.holdKept(ctx) // before each try: the step's own renewals have ended, and a long wait may have passed
			r.deliver()
		}
		next := min(r.a.cfg.Jitter(wait.Backoff(attempt, backoffFirst, redeliverLimit)), redeliverLimit)
		if !isTold && !isAwaited(r.kept()) && !ended(ctx) {
			again, err := r.tellStarted(ctx, attempt)
			if err != nil {
				r.fail(err)
				return
			}
			if isTold = !again; again {
				next = r.backoff(attempt)
			}
		}
		if isTold && isNone(r.kept()) {
			continue
		}
		if r.a.cfg.Wait(ctx, "the next try to send what was kept", next) != nil {
			return
		}
	}
}

// holding renews the leases of what is kept on the beat of the renewals, until what it returns is called.
func (r *run) holding(ctx context.Context) (end func()) {
	hctx, cancel := context.WithCancel(ctx)
	holder := spawn.Go(hctx, "hold what is kept", func(c context.Context) error {
		return wait.EveryOn(c, r.a.cfg.Pacer, holdEvery, func(c context.Context) { r.holdKept(c) })
	})
	return func() {
		cancel()
		if err := holder.Wait(r.root); err != nil && !errors.Is(err, context.Canceled) {
			r.a.cfg.Log.Warn("the renewals of what is kept ended with an error", "error", err)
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
		w := Work{Kind: kind, Client: r.a.cfg.Client, Retry: r.again, Stopping: r.stopCtx.Done(), Clock: r.a.cfg.Clock, Renew: r.renewOnce}
		if err := d.Deliver(r.stopCtx, w); err != nil && !ended(r.stopCtx) {
			r.a.cfg.Log.Warn("what an earlier run of the program finished was not all sent", "kind", kind, "error", err)
		}
	}
}

// kept is what the handlers keep, with an error when one of them cannot say.
func (r *run) kept() ([]KeptItem, error) {
	var kept []KeptItem
	var failed []error
	for _, h := range r.a.handlers {
		if d, is := h.(Deliverer); is {
			more, err := d.Kept()
			kept, failed = append(kept, more...), append(failed, err)
		}
	}
	return kept, errors.Join(failed...)
}

func (r *run) hasDeliverer() bool {
	for _, h := range r.a.handlers {
		if _, is := h.(Deliverer); is {
			return true
		}
	}
	return false
}

// isNone says that nothing is kept at all.
func isNone(kept []KeptItem, err error) bool { return err == nil && len(kept) == 0 }

// isAwaited says whether a result may wait for the server.
func isAwaited(kept []KeptItem, err error) bool {
	return err != nil || slices.ContainsFunc(kept, func(k KeptItem) bool { return k.Item != uuid.Nil })
}

// renewOnce is the Renew of a Work.
func (r *run) renewOnce(ctx context.Context, item uuid.UUID, fence int64) error {
	_, err := r.a.cfg.Server.Renew(ctx, item, fence)
	return err
}

// holdKept renews the lease of each kept item once. A renewal that is refused or not answered changes nothing here: the sending of the
// result finds what the server says.
func (r *run) holdKept(ctx context.Context) {
	kept, err := r.kept()
	if err != nil {
		r.a.cfg.Log.Warn("what is kept could not be listed", "error", err)
	}
	for _, k := range kept {
		if k.Item == uuid.Nil {
			continue
		}
		if err := r.renewOnce(ctx, k.Item, k.Fence); err != nil {
			r.a.cfg.Log.Debug("the lease of a kept item was not renewed", "item", k.Item.String(), "error", err)
		}
	}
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
