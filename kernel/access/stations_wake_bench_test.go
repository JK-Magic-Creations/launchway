package access_test

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// signalsOf opens a pool of its own for a server's signals, as a server process has.
func signalsOf(ctx context.Context, b *testing.B, w *world) *wall.Signals {
	b.Helper()
	return wall.NewSignals(ctx, b, w.url, stations.NotifyChannel)
}

// BenchmarkAWaitingStationIsWokenByWorkQueued measures the time from the commit of an item to its claim by one of 3,000 waiting
// Stations: queued on the server the Stations wait on (woken by the after-commit function of the item's transaction), and queued on
// another server (woken by that server's notifier, through the database's channel, after at most one period of 50 ms). The two
// servers are two queues, registries and pools of connections in one process, each with its own listener. Each item is queued
// once the one before was claimed. It reports the 50th and 99th percentiles in milliseconds.
func BenchmarkAWaitingStationIsWokenByWorkQueued(b *testing.B) {
	for _, mode := range []struct {
		name  string
		other bool
	}{{"same server", false}, {"another server", true}} {
		b.Run(mode.name, func(b *testing.B) { benchWake(b, mode.other) })
	}
}

// wakeRig is the two servers of the benchmark: the queue items are queued through, and the registry the Stations wait in, which
// is the queuing server's own or the other server's. Its tasks run until the context of the benchmark ends.
type wakeRig struct {
	q       *stations.Queue
	waiting *stations.Waiters
	tasks   []*spawn.Task
}

func newWakeRig(ctx context.Context, b *testing.B, w *world, other bool) *wakeRig {
	b.Helper()
	limits := stations.WaitLimits{MaxWait: time.Hour, SweepEvery: time.Hour}
	queuing := stations.NewWaiters(limits)
	waiting := queuing
	if other {
		waiting = stations.NewWaiters(limits)
	}
	sigQ, sigW := signalsOf(ctx, b, w), signalsOf(ctx, b, w)
	notQ, qerr := stations.NewNotifier(sigQ, queuing, stations.NotifyLimits{}, func(err error) { b.Error(err) })
	notW, werr := stations.NewNotifier(sigW, waiting, stations.NotifyLimits{}, func(err error) { b.Error(err) })
	q, err := stations.New(stations.Config{Clock: w.clk, Recorder: w.rec, Wake: func(org, pool uuid.UUID, labels []string) {
		queuing.Wake(org, pool, labels)
		notQ.Queued(org, pool, labels)
	}})
	if err = errors.Join(qerr, werr, err); err != nil {
		b.Fatal(err)
	}
	r := &wakeRig{q: q, waiting: waiting}
	r.tasks = append(r.tasks, spawn.Go(ctx, "queuing server's listener", notQ.Hear), spawn.Go(ctx, "other server's listener", notW.Hear),
		spawn.Go(ctx, "queuing server's notifier", func(ctx context.Context) error { return notQ.Send(ctx, wait.Real()) }))
	<-sigQ.Listening
	<-sigW.Listening
	return r
}

// stop waits for the rig's tasks, which end with the context of the benchmark.
func (r *wakeRig) stop(b *testing.B) {
	b.Helper()
	for _, t := range r.tasks {
		if err := t.Wait(context.Background()); err != nil && !errors.Is(err, context.Canceled) {
			b.Errorf("%s: %v", t.Name(), err)
		}
	}
}

func benchWake(b *testing.B, other bool) {
	const stationsWaiting, items = 3000, 200
	w := newWorldWith(b, wall.Pool{MaxConns: 32, AcquireTimeout: 10 * time.Minute})
	a := w.server()
	scope := a.org("bench")
	pool, ids := benchStations(b, a, scope, stationsWaiting)
	ctx, cancel := context.WithCancel(asMemberOf(b))
	defer cancel()
	r := newWakeRig(ctx, b, w, other)
	claimed := make(chan uuid.UUID, items)
	for _, st := range ids {
		want := stations.Want{Org: scope.Organization().ID(), Pool: pool, Station: st, Labels: []string{}}
		r.tasks = append(r.tasks, spawn.Go(ctx, "a waiting Station", func(ctx context.Context) error {
			return benchWaitLoop(ctx, scope, r.q, r.waiting, want, claimed)
		}))
	}
	for r.waiting.Waiting() < stationsWaiting {
		runtime.Gosched()
	}
	b.ResetTimer()
	for range b.N {
		lat := make([]time.Duration, 0, items)
		for range items {
			lat = append(lat, enqueueUntilClaimed(ctx, b, r.q, scope, pool, claimed))
		}
		slices.Sort(lat)
		b.ReportMetric(float64(lat[len(lat)/2].Microseconds())/1000, "p50-ms")
		b.ReportMetric(float64(lat[len(lat)*99/100].Microseconds())/1000, "p99-ms")
	}
	b.StopTimer()
	cancel()
	r.stop(b)
}

// enqueueUntilClaimed queues one item, runs its after-commit functions once its transaction committed, and returns the time from
// the commit to its claim.
func enqueueUntilClaimed(ctx context.Context, b *testing.B, q *stations.Queue, scope tenancy.Scope, pool uuid.UUID, claimed <-chan uuid.UUID) time.Duration {
	b.Helper()
	var after []func()
	var item uuid.UUID
	err := wall.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		var eerr error
		item, eerr = q.Enqueue(ctx, tx, scope, stations.Item{Pool: pool, Kind: "bench.step", Subject: uuid.New()},
			func(fn func()) error { after = append(after, fn); return nil })
		return eerr
	})
	if err != nil {
		b.Fatal(err)
	}
	committed := time.Now()
	for _, fn := range after {
		fn()
	}
	if got := <-claimed; got != item {
		b.Fatalf("claimed %v, queued %v", got, item)
	}
	return time.Since(committed)
}

// benchWaitLoop waits for work as a Station does, and tells claimed of each item it takes, until ctx ends.
func benchWaitLoop(ctx context.Context, scope tenancy.Scope, q *stations.Queue, w *stations.Waiters, want stations.Want, claimed chan<- uuid.UUID) error {
	claim := func(ctx context.Context) (got []stations.Claim, err error) {
		err = wall.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			got, err = q.Claim(ctx, tx, scope, stations.Claimer{Station: want.Station}, 1)
			return err
		})
		return got, err
	}
	for {
		got, err := w.Wait(ctx, want, time.Hour, claim)
		if err != nil {
			return err
		}
		for _, c := range got {
			claimed <- c.Item
		}
	}
}

// BenchmarkEnqueueWithAndWithoutTheNotifier measures the items 32 writers queue a second, one to a transaction, with no wake and
// with the wake of a server (its waiters and its notifier, sending every 50 ms): the notifier must not slow the queuing.
func BenchmarkEnqueueWithAndWithoutTheNotifier(b *testing.B) {
	for _, mode := range []struct {
		name     string
		notifier bool
	}{{"no wake", false}, {"notifier", true}} {
		b.Run(mode.name, func(b *testing.B) { benchEnqueueRate(b, mode.notifier) })
	}
}

func benchEnqueueRate(b *testing.B, notifier bool) {
	const writers, perWriter = 32, 300
	w := newWorldWith(b, wall.Pool{MaxConns: 32, AcquireTimeout: 10 * time.Minute})
	a := w.server()
	scope := a.org("bench")
	pool, _ := benchStations(b, a, scope, 1)
	ctx, cancel := context.WithCancel(asMemberOf(b))
	defer cancel()
	cfg := stations.Config{Clock: w.clk, Recorder: w.rec}
	if notifier {
		here := stations.NewWaiters(stations.WaitLimits{})
		sig := signalsOf(ctx, b, w)
		n, err := stations.NewNotifier(sig, here, stations.NotifyLimits{}, func(err error) { b.Error(err) })
		if err != nil {
			b.Fatal(err)
		}
		hear := spawn.Go(ctx, "listener", n.Hear)
		send := spawn.Go(ctx, "notifier", func(ctx context.Context) error { return n.Send(ctx, wait.Real()) })
		defer func() {
			cancel()
			for _, t := range []*spawn.Task{hear, send} {
				if err := t.Wait(context.Background()); err != nil && !errors.Is(err, context.Canceled) {
					b.Errorf("%s: %v", t.Name(), err)
				}
			}
		}()
		<-sig.Listening
		cfg.Wake = func(org, pool uuid.UUID, labels []string) { here.Wake(org, pool, labels); n.Queued(org, pool, labels) }
	}
	q, err := stations.New(cfg)
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for range b.N {
		start := time.Now()
		var wg sync.WaitGroup
		for range writers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for range perWriter {
					var after []func()
					if werr := wall.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
						_, eerr := q.Enqueue(ctx, tx, scope, stations.Item{Pool: pool, Kind: "bench.step", Subject: uuid.New()},
							func(fn func()) error { after = append(after, fn); return nil })
						return eerr
					}); werr != nil {
						b.Error(werr)
						return
					}
					for _, fn := range after {
						fn()
					}
				}
			}()
		}
		wg.Wait()
		b.ReportMetric(float64(writers*perWriter)/time.Since(start).Seconds(), "enqueues/s")
	}
}
