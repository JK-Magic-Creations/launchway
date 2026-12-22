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

// runWhenRoom runs the step, and while the executor has no room for it, waits and runs it again, for at most RoomWait. The wait ends at
// once when the item is cancelled (ctx ends) or the Station begins to stop. said is told once why the step waits, and for how long.
func (h *StepHandler) runWhenRoom(ctx context.Context, w Work, stdout, stderr io.Writer, s Step, said func(bound time.Duration, why error)) (out Outcome, err error) {
	out, err = h.Exec.Run(ctx, stdout, stderr, s)
	// Work with no clock cannot bound a wait, so it makes none.
	if !errors.Is(err, ErrNoRoom) || w.Clock == nil {
		return out, err
	}
	bound, pause := h.RoomWait, h.Wait
	if bound <= 0 {
		bound = DefaultRoomWait
	}
	if pause == nil {
		pause = wait.For
	}
	waiting, cancel := context.WithCancel(ctx)
	watch := spawn.Go(waiting, "stop watch "+w.Item.String(), func(c context.Context) error {
		select {
		case <-w.Stopping:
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
	start := w.Clock.Now()
	for attempt := 1; errors.Is(err, ErrNoRoom); attempt++ {
		if w.Clock.Since(start) >= bound {
			return out, fmt.Errorf("agent: no room for the step after %s: %w", bound, err)
		}
		if waitErr := pause(waiting, "room for the step", wait.Backoff(attempt, roomFirst, roomLimit)); waitErr != nil {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			return out, fmt.Errorf("agent: the Station is stopping while the step waits for room: %w", err)
		}
		out, err = h.Exec.Run(ctx, stdout, stderr, s)
	}
	return out, err
}
