package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// roomRig is a step handler whose executor has no room for the first tries of a step, and whose waits move a clock and end at once.
type roomRig struct {
	h     *StepHandler
	ex    *fakeExecutor
	clk   *clock.Fake
	runs  int
	waits []time.Duration
	told  []string
}

func newRoomRig(t *testing.T, full int, err error) *roomRig {
	t.Helper()
	r := &roomRig{ex: newFakeExecutor(), clk: clock.NewFake(time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC))}
	r.ex.script = func(io.Writer, io.Writer) error {
		if r.runs++; r.runs <= full {
			return err
		}
		return nil
	}
	r.h = stepHandler(t, r.ex)
	r.h.Wait = func(ctx context.Context, _ string, d time.Duration) error {
		r.waits = append(r.waits, d)
		r.clk.Advance(d)
		return ctx.Err()
	}
	r.h.Waiting = func(_ Work, why error) {
		if errors.Is(why, ErrNoRoom) {
			r.told = append(r.told, "no room")
		}
	}
	return r
}

// work is an item with the rig's clock.
func (r *roomRig) work() Work { return Work{Item: uuid.New(), Clock: r.clk} }

func (r *roomRig) log(t *testing.T, w Work) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.h.LogDir, w.Item.String()+".log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

var errFull = fmt.Errorf("%w: the quota is full", ErrNoRoom)

func TestAStepWithNoRoomIsTriedAgainUntilThereIsRoom(t *testing.T) {
	r := newRoomRig(t, 3, errFull)
	w := r.work()
	res, err := r.h.Handle(t.Context(), w)
	if err != nil || res.Outcome != "succeeded" || r.runs != 4 {
		t.Fatalf("%+v, %v, after %d runs", res, err, r.runs)
	}
	if want := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second}; fmt.Sprint(r.waits) != fmt.Sprint(want) {
		t.Errorf("waited %v", r.waits)
	}
	if log := r.log(t, w); strings.Count(log, `msg="the step waits for room" for_at_most=30m0s`) != 1 || !strings.Contains(log, "the quota is full") || len(r.told) != 1 {
		t.Errorf("the log says %q and the Station was told %v", log, r.told)
	}
}

func TestAStepThatFindsNoRoomFailsAfterTheBoundAndSaysSo(t *testing.T) {
	r := newRoomRig(t, 1000, errFull)
	r.h.RoomWait = 3 * time.Minute
	w := r.work()
	_, err := r.h.Handle(t.Context(), w)
	if !errors.Is(err, ErrNoRoom) || r.runs != 7 {
		t.Fatalf("%v after %d runs and waits %v", err, r.runs, r.waits)
	}
	if log := r.log(t, w); !strings.Contains(log, `msg="the step could not run" reason="agent: no room for the step after 3m0s`) {
		t.Errorf("the log says %q", log)
	}
}

func TestOnlyALackOfRoomIsTriedAgainAndTheReasonIsSaidMasked(t *testing.T) {
	const secret = "s3cret-value-of-a-step"
	r := newRoomRig(t, 1000, errors.New("ImagePullBackOff for the image of "+secret))
	r.h.Plan = func(Work) (Step, error) {
		return Step{Image: "docker.io/library/alpine:3.20", Secrets: []string{secret}}, nil
	}
	w := r.work()
	_, err := r.h.Handle(t.Context(), w)
	log := r.log(t, w)
	if err == nil || r.runs != 1 || len(r.waits) != 0 {
		t.Fatalf("%v after %d runs", err, r.runs)
	}
	if !strings.Contains(log, `reason="ImagePullBackOff`) || strings.Contains(log, secret) {
		t.Errorf("the log says %q", log)
	}
}

// failingPull is an executor that cannot resolve the image.
type failingPull struct{ *fakeExecutor }

func (failingPull) Pull(context.Context, string) (string, error) {
	return "", errors.New("no such image in the registry")
}

func TestAnImageThatCannotBeResolvedIsSaidInTheStepsLog(t *testing.T) {
	r := newRoomRig(t, 0, nil)
	r.h.Exec = failingPull{r.ex}
	w := r.work()
	if _, err := r.h.Handle(t.Context(), w); err == nil {
		t.Fatal("the step ran")
	}
	if log := r.log(t, w); !strings.Contains(log, `msg="the step could not run" reason="no such image in the registry"`) {
		t.Errorf("the log says %q", log)
	}
}

func TestACancelledItemStopsWaitingForRoomAtOnce(t *testing.T) {
	r := newRoomRig(t, 1000, errFull)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r.h.Wait = func(c context.Context, _ string, _ time.Duration) error {
		cancel()
		return c.Err()
	}
	w := r.work()
	_, err := r.h.Handle(ctx, w)
	if !errors.Is(err, context.Canceled) || r.runs != 1 {
		t.Fatalf("%v after %d runs", err, r.runs)
	}
	if log := r.log(t, w); strings.Contains(log, "could not run") {
		t.Errorf("a cancel is said as a failure: %q", log)
	}
}

func TestAStoppedItemStopsWaitingForRoomAtOnce(t *testing.T) {
	r := newRoomRig(t, 100, errFull)
	w, stopped := r.work(), make(chan struct{})
	w.Stopped = stopped
	r.h.Wait = func(ctx context.Context, _ string, _ time.Duration) error {
		close(stopped)
		<-ctx.Done()
		return ctx.Err()
	}
	if res, err := r.h.Handle(t.Context(), w); err != nil || res.Code != CodeCanceled || r.runs != 1 {
		t.Errorf("the step ended with %+v, %v after %d tries", res, err, r.runs)
	}
}

func TestAStationThatStopsEndsTheWaitForRoomAtOnce(t *testing.T) {
	r := newRoomRig(t, 1000, errFull)
	// the real wait, which only the stop can end before its five seconds are over
	r.h.Wait = nil
	stopping := make(chan struct{})
	close(stopping)
	w := r.work()
	w.Stopping = stopping
	_, err := r.h.Handle(t.Context(), w)
	if !errors.Is(err, ErrNoRoom) || r.runs != 1 {
		t.Fatalf("%v after %d runs", err, r.runs)
	}
	if log := r.log(t, w); !strings.Contains(log, "the Station is stopping") {
		t.Errorf("the log says %q", log)
	}
}

func TestWorkWithNoClockMakesNoWait(t *testing.T) {
	r := newRoomRig(t, 1000, errFull)
	if _, err := r.h.Handle(t.Context(), Work{Item: uuid.New()}); !errors.Is(err, ErrNoRoom) || r.runs != 1 || len(r.waits) != 0 {
		t.Fatalf("%v after %d runs", err, r.runs)
	}
}

// The thirty minutes are the whole wait: the time the executor spends inside a try counts, and each try is told what is left.
func TestTheTimeInsideATryCountsAgainstTheWait(t *testing.T) {
	r := newRoomRig(t, 1000, errFull)
	var left []time.Duration
	r.ex.script = func(io.Writer, io.Writer) error {
		r.runs++
		s := r.ex.steps[len(r.ex.steps)-1]
		left = append(left, s.RoomLeft)
		// an executor that waits for a node for ten minutes, or for what is left when that is less
		r.clk.Advance(min(10*time.Minute, s.RoomLeft))
		return errFull
	}
	start := r.clk.Now()
	_, err := r.h.Handle(t.Context(), r.work())
	waited := r.clk.Since(start)
	if !errors.Is(err, ErrNoRoom) || waited < 30*time.Minute || waited > 30*time.Minute+time.Second {
		t.Fatalf("%v after %v and %d runs", err, waited, r.runs)
	}
	if len(left) != 3 || left[0] != 30*time.Minute || left[1] != 20*time.Minute-5*time.Second || left[2] != 10*time.Minute-15*time.Second {
		t.Errorf("each try was told %v was left", left)
	}
}
