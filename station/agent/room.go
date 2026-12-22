package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// ErrNoRoom is matched by an executor's error when a step could not start for lack of room that may come back: a full quota, or a
// cluster with no node free. The step is tried again; no other error is.
var ErrNoRoom = errors.New("agent: there is no room to start the step yet")

// DefaultRoomWait is how long a step waits for room before it fails.
const DefaultRoomWait = 30 * time.Minute

// The delays between two tries to start a step that has no room.
const (
	roomFirst = 5 * time.Second
	roomLimit = time.Minute
)

// runWhenRoom runs the step, and while the executor has no room for it, waits and runs it again. The whole of it, the time the
// executor waits inside a try included, is bounded by RoomWait; the step's own timeout starts when it runs. The wait ends at once when
// the item is cancelled (ctx ends) or stopped, or the Station begins to stop. said is told once why the step waits, and for how long.
func (h *StepHandler) runWhenRoom(ctx context.Context, w Work, stdout, stderr io.Writer, s Step, said func(bound time.Duration, why error)) (out Outcome, err error) {
	// Work with no clock cannot bound a wait, so it makes none.
	if w.Clock == nil {
		return h.Exec.Run(ctx, stdout, stderr, s)
	}
	bound := h.RoomWait
	if bound <= 0 {
		bound = DefaultRoomWait
	}
	start := w.Clock.Now()
	s.RoomLeft = bound
	out, err = h.Exec.Run(ctx, stdout, stderr, s)
	if !errors.Is(err, ErrNoRoom) {
		return out, err
	}
	waiting, cancel := context.WithCancel(ctx)
	watch := spawn.Go(waiting, "stop watch "+w.Item.String(), func(c context.Context) error {
		select {
		case <-w.Stopping:
			cancel()
		case <-w.Stopped:
			cancel()
		case <-c.Done():
		}
		return nil
	})
	defer func() {
		cancel()
		if werr := watch.Wait(ctx); werr != nil && ctx.Err() == nil {
			err = errors.Join(err, werr)
		}
	}()
	said(bound, err)
	return h.tryForRoom(ctx, waiting, w, stdout, stderr, s, start, bound, err)
}

// tryForRoom runs a step that had no room again, at growing intervals, until it has room, the bound that began at start is over, or
// waiting ends.
func (h *StepHandler) tryForRoom(ctx, waiting context.Context, w Work, stdout, stderr io.Writer, s Step, start time.Time, bound time.Duration, err error) (Outcome, error) {
	pause := h.Wait
	if pause == nil {
		pause = wait.For
	}
	var out Outcome
	for attempt := 1; errors.Is(err, ErrNoRoom); attempt++ {
		left := bound - w.Clock.Since(start)
		if left <= 0 {
			return out, fmt.Errorf("agent: no room for the step after %s: %w", bound, err)
		}
		if waitErr := pause(waiting, "room for the step", min(left, wait.Backoff(attempt, roomFirst, roomLimit))); waitErr != nil {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			return out, fmt.Errorf("agent: the Station is stopping while the step waits for room: %w", err)
		}
		// the last try is made with nothing left, which the executor takes as no wait at all, not as its own
		s.RoomLeft = max(bound-w.Clock.Since(start), time.Nanosecond)
		out, err = h.Exec.Run(ctx, stdout, stderr, s)
	}
	return out, err
}
