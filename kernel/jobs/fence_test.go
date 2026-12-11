package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// A singleton whose run is told to stop when its context ends.
func singletonWorld(t *testing.T, started chan<- int64) (*world, *Queue) {
	t.Helper()
	w := newWorld(t, func(w *world) {
		if err := w.reg.Singleton("sweeper", func(ctx context.Context, lease Lease) error {
			started <- lease.Fence
			<-ctx.Done()
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}, func(c *Config) { c.Lease = 30 * time.Second })
	return w, w.another("second", func(c *Config) { c.Lease = 30 * time.Second })
}

func TestATakeoverOfASingletonWaitsForTheWriterUnderTheOldFence(t *testing.T) {
	started := make(chan int64, 4)
	w, second := singletonWorld(t, started)
	r1, r2 := w.runner(w.q), w.runner(second)
	ctx := t.Context()
	s := w.reg.singletons[0]
	if err := r1.mind(ctx, ctx, ctx, s, false); err != nil {
		t.Fatal(err)
	}
	old := Lease{Name: "sweeper", Fence: <-started, kind: leaseSingleton, queue: w.q}
	takeover := make(chan error, 1)
	outer := t.Context()
	var tasks []*spawn.Task
	err := testGlobal(t, w, func(ctx context.Context, tx tenancy.Tx) error {
		if err := old.Fenced(ctx, tx); err != nil {
			return err
		}
		// The lease ends while the old holder's transaction is open, and another server tries to take over.
		w.clock.Advance(31 * time.Second)
		task := spawn.Go(outer, "takeover", func(c context.Context) error {
			takeover <- r2.mind(c, c, c, s, false)
			return nil
		})
		tasks = append(tasks, task)
		if werr := wait.For(ctx, "the takeover to try the lock", 300*time.Millisecond); werr != nil {
			return werr
		}
		select {
		case terr := <-takeover:
			return errors.Join(errors.New("the takeover went on while the old holder's transaction was open"), terr)
		default:
			return nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		if err = task.Wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err = <-takeover; err != nil {
		t.Fatal(err)
	}
	if fence := <-started; fence != 2 {
		t.Errorf("the new holder has fence %d, want 2", fence)
	}
	r1.drop("sweeper")
	r2.drop("sweeper")
	r1.settle(t)
	r2.settle(t)
}

func TestARunWhoseLeaseCannotBeRenewedIsCancelledBeforeTheLeaseEnds(t *testing.T) {
	started := make(chan int64, 4)
	w, _ := singletonWorld(t, started)
	r1 := w.runner(w.q)
	ctx := t.Context()
	s := w.reg.singletons[0]
	if err := r1.mind(ctx, ctx, ctx, s, false); err != nil {
		t.Fatal(err)
	}
	<-started
	h := r1.held["sweeper"]
	// The database cannot be reached for the renewals: each look at the singleton fails.
	broken, cancel := context.WithCancel(ctx)
	cancel()
	w.clock.Advance(10 * time.Second)
	if err := r1.mind(broken, ctx, ctx, s, true); err == nil {
		t.Fatal("a renewal on a dead context did not fail")
	}
	if ctx.Err() != nil || r1.held["sweeper"] != h {
		t.Fatal("the run was cancelled too early")
	}
	w.clock.Advance(11 * time.Second)
	if err := r1.mind(broken, ctx, ctx, s, true); err == nil {
		t.Fatal("a renewal on a dead context did not fail")
	}
	if r1.held["sweeper"] != nil {
		t.Error("the run is still held after two thirds of the lease without a renewal")
	}
	r1.settle(t)
}

func TestAScheduleIsNotFiredAgainWhileTheOldRunHoldsItsFence(t *testing.T) {
	fences := make(chan int64, 8)
	w := newWorld(t, func(w *world) {
		if err := w.reg.Every("tick", time.Minute, func(_ context.Context, lease Lease) error {
			fences <- lease.Fence
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}, nil)
	r := w.runner(w.q)
	ctx := t.Context()
	outer := ctx
	w.clock.Advance(61 * time.Second)
	if err := r.fireSchedules(ctx, ctx, ctx); err != nil {
		t.Fatal(err)
	}
	r.settle(t)
	old := Lease{Name: "tick", Fence: <-fences, kind: leaseSchedule, queue: w.q}
	var tasks []*spawn.Task
	err := testGlobal(t, w, func(ctx context.Context, tx tenancy.Tx) error {
		if err := old.Fenced(ctx, tx); err != nil {
			return err
		}
		w.clock.Advance(2 * time.Minute)
		tasks = append(tasks, spawn.Go(outer, "fire", func(c context.Context) error { return r.fireSchedules(c, c, c) }))
		if werr := wait.For(ctx, "the schedule to try to fire", 300*time.Millisecond); werr != nil {
			return werr
		}
		if len(fences) != 0 {
			return errors.New("the schedule fired a new run while the old run held its fence")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range tasks {
		if err = task.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	// The old run's turn is over; the next firing is skipped once, and then the schedule fires.
	if err = r.fireSchedules(ctx, ctx, ctx); err != nil {
		t.Fatal(err)
	}
	r.settle(t)
	if fence := <-fences; fence != 2 {
		t.Errorf("the next run has fence %d, want 2", fence)
	}
}
