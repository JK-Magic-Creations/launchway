package agent

import (
	"context"
	"errors"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// CodeCanceled is the result code of a step that was stopped because the server asked for it, before it ended by itself.
const CodeCanceled = "canceled"

// IsStopped says whether the server asked for the item to be stopped.
func (w Work) IsStopped() bool {
	select {
	case <-w.Stopped:
		return true
	default:
		return false
	}
}

// IsLost says whether the Station no longer holds the item.
func (w Work) IsLost() bool {
	select {
	case <-w.Lost:
		return true
	default:
		return false
	}
}

// OnStop calls do once stop closes, unless ctx ends first. It returns what ends the watch and waits for it, which the caller defers: after
// it, do is not called any more. A nil channel never closes.
func OnStop(ctx context.Context, name string, stop <-chan struct{}, do func()) (end func()) {
	watching, cancel := context.WithCancel(ctx)
	watch := spawn.Go(watching, "stop of "+name, func(c context.Context) error {
		select {
		case <-stop:
			do()
			return nil
		case <-c.Done():
			return c.Err()
		}
	})
	return func() {
		cancel()
		if err := watch.Wait(ctx); err != nil && !errors.Is(err, context.Canceled) {
			return // ctx ended, which ends the watch too
		}
	}
}

// UntilStopped is ctx, which also ends when the server asks for the item to be stopped: for the work before a step runs (a clone, an image),
// which has nothing to clean up. The caller defers end.
func UntilStopped(ctx context.Context, w Work) (stopping context.Context, end func()) {
	stopping, cancel := context.WithCancel(ctx)
	watched := OnStop(stopping, w.Item.String(), w.Stopped, cancel)
	return stopping, func() { watched(); cancel() }
}
