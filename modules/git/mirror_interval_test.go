package git_test

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// runJobs has the module's jobs of mirrors added to the kernel's queue and run by it, on the world's clock.
func (w *mirrorWorld) runJobs(t *testing.T) *jobs.Queue {
	t.Helper()
	queue, start := w.queue(t, map[string]jobs.Handler{git.KindMirrorInterval: w.h.IntervalMirror, git.KindMirrorResync: w.h.ResyncMirror, git.KindMirrorRetry: w.h.RetryMirror})
	w.h.SetJobs(queue.Units())
	start()
	return queue
}

// waiting is how many jobs of the Organization are yet to be run or being run.
func (w *mirrorWorld) waiting(t *testing.T, queue *jobs.Queue) int {
	t.Helper()
	var n int
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		s, err := queue.Stats(ctx, u.Tx(), w.scope)
		n = int(s.Scheduled + s.Pending + s.Running + s.Failed + s.Parked)
		return err
	})
	return n
}

// until turns until the condition holds, for work the queue does beside the test.
func until(t *testing.T, what string, holds func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for !holds() {
		if ctx.Err() != nil {
			t.Fatalf("%s did not happen", what)
		}
		runtime.Gosched()
	}
}

func (w *mirrorWorld) pushNow(t *testing.T) {
	t.Helper()
	item, fence := w.claim(t)
	w.clk.Advance(3 * time.Second) // a push takes a while
	w.finish(t, item, fence, stations.OutcomeSucceeded, "ok")
}

// One mirror has one schedule: N intervals are N pushes and leave one job waiting, whatever pushes to the repository came between.
func TestIntervalsOfAMirrorGiveOnePushEachAndOneWaitingJob(t *testing.T) {
	w := newMirrorWorld(t)
	queue := w.runJobs(t)
	s := w.settings()
	s.IntervalSecs = 60
	m := w.create(t, s)
	w.pushNow(t)
	const intervals = 5
	for i := range intervals {
		w.clk.Advance(time.Minute)
		until(t, "the push of an interval", func() bool { return w.read(t, m.ID).State == git.MirrorQueued })
		w.pushNow(t)
		if got := w.read(t, m.ID); got.State != git.MirrorIdle {
			t.Fatalf("after the push of interval %d the mirror is %s", i+1, got.State)
		}
		if n := w.waiting(t, queue); n != 1 {
			t.Fatalf("after interval %d: %d jobs wait, want 1", i+1, n)
		}
	}
	// A push to the repository halfway is pushed at once, and the interval then counts from it.
	w.clk.Advance(30 * time.Second)
	w.push(t)
	w.pushNow(t)
	// A push to the repository queues jobs of other parts too, which this queue has no handler for: they wait beside the schedule.
	withOthers := w.waiting(t, queue)
	due := w.intervalDue(t, m.ID)
	w.clk.Advance(30 * time.Second)
	until(t, "the run that finds a recent push", func() bool { return !w.intervalDue(t, m.ID).Equal(due) })
	if got := w.read(t, m.ID); got.State != git.MirrorIdle {
		t.Fatalf("a mirror pushed 30 seconds ago was pushed again: %s", got.State)
	}
	w.clk.Advance(30 * time.Second)
	until(t, "the push an interval after the last", func() bool { return w.read(t, m.ID).State == git.MirrorQueued })
	if n := w.waiting(t, queue); n != withOthers {
		t.Errorf("%d jobs wait, want %d", n, withOthers)
	}
}

// The chains of jobs that the older build left behind end, and a mirror that had only such a chain gets its one schedule.
func TestTheChainsOfAnOlderBuildEndInOneSchedule(t *testing.T) {
	for name, forget := range map[string]bool{"beside a schedule": false, "with none yet": true} {
		t.Run(name, func(t *testing.T) {
			w := newMirrorWorld(t)
			s := w.settings()
			s.IntervalSecs = 60
			m := w.create(t, s)
			w.pushNow(t)
			queue := w.runJobs(t)
			if forget {
				w.do(t, func(ctx context.Context, u *work.Unit) error { return w.h.ForgetSchedule(ctx, u, m.ID) })
			}
			w.chains(t, queue, m.ID, 3)
			want := 0
			if forget {
				want = 1
			}
			until(t, "the end of the chains", func() bool { return w.waiting(t, queue) == want })
			if got := w.read(t, m.ID); got.State != git.MirrorIdle {
				t.Errorf("the chains pushed: the mirror is %s", got.State)
			}
		})
	}
}

// chains queues the jobs an older build left waiting for a mirror.
func (w *mirrorWorld) chains(t *testing.T, queue *jobs.Queue, id uuid.UUID, n int) {
	t.Helper()
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		for range n {
			if _, err := queue.Units().EnqueueFor(ctx, u, git.KindMirrorResync, json.RawMessage(`{"mirror":"`+id.String()+`"}`)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (w *mirrorWorld) intervalDue(t *testing.T, id uuid.UUID) time.Time {
	t.Helper()
	var at time.Time
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		at, err = w.h.IntervalDue(ctx, u, id)
		return err
	})
	return at
}

// The job of the interval is the mirror's only one, so it outlives an outage of many failures and not only the queue's usual five.
func TestTheJobOfAMirrorsIntervalIsNotLostAfterFiveFailures(t *testing.T) {
	w := newMirrorWorld(t)
	var tries atomic.Int32
	queue, start := w.queue(t, map[string]jobs.Handler{git.KindMirrorInterval: func(context.Context, *work.Unit, []byte) error {
		tries.Add(1)
		return errors.New("the database is away")
	}})
	w.h.SetJobs(queue.Units())
	start()
	s := w.settings()
	s.IntervalSecs = 60
	w.create(t, s)
	w.pushNow(t)
	for i := range int32(8) {
		// Longer than the interval and than the queue's longest wait between tries.
		w.clk.Advance(11 * time.Minute)
		until(t, "the next try", func() bool {
			var scheduled int64
			w.do(t, func(ctx context.Context, u *work.Unit) error {
				st, err := queue.Stats(ctx, u.Tx(), w.scope)
				if st.Failed > 0 {
					t.Fatalf("the job is failed after %d tries", tries.Load())
				}
				scheduled = st.Scheduled
				return err
			})
			return tries.Load() > i && scheduled == 1
		})
	}
}
