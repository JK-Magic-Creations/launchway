package operate

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/organizationsfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// A server says it is saturated once every worker was busy at two samples in a row, and says it is not once one was free at two in a
// row: one sample the other way changes nothing, so it does not flap.
func TestAServerIsSaturatedAfterTwoFullSamplesAndFreeAfterTwoFreeOnes(t *testing.T) {
	w := newWorld(t, nil, nil)
	r := bareServer(w.q)
	workers := clamp32(w.q.cfg.Concurrency)
	steps := []struct {
		busy bool
		want bool
	}{{true, false}, {true, true}, {false, true}, {true, true}, {false, true}, {false, false}, {true, false}, {true, true}}
	for i, s := range steps {
		r.slots.Store(workers - 1)
		if s.busy {
			r.slots.Store(workers)
		}
		if got := r.saturated(); got != s.want {
			t.Errorf("sample %d (busy %v): saturated %v, want %v", i, s.busy, got, s.want)
		}
	}
}

// The servers that are not saturated share the round, as if the saturated one were dead; when all are saturated, all share it.
func TestTheRoundIsSharedByTheServersThatAreNotSaturated(t *testing.T) {
	w := newWorld(t, nil, nil)
	ctx := t.Context()
	busy, free := w.q, w.another("zz-free", nil)
	for _, step := range []struct {
		busy, free   bool
		busyP, busyN int32
		freeP, freeN int32
	}{{true, false, 0, 1, 0, 1}, {true, true, 0, 2, 1, 2}, {false, false, 0, 2, 1, 2}} {
		if err := busy.refreshPeers(ctx, step.busy); err != nil {
			t.Fatal(err)
		}
		if err := free.refreshPeers(ctx, step.free); err != nil {
			t.Fatal(err)
		}
		if err := busy.refreshPeers(ctx, step.busy); err != nil {
			t.Fatal(err)
		}
		if busy.share != (share{step.busyP, step.busyN}) || free.share != (share{step.freeP, step.freeN}) {
			t.Errorf("saturated %v and %v: shares %v and %v, want %v/%v and %v/%v", step.busy, step.free, busy.share, free.share, step.busyP, step.busyN, step.freeP, step.freeN)
		}
	}
}

// Ten thousand Organizations are ready in the part of a server that is saturated by long jobs. The other server, which is idle, reaches
// every one of them in the number of batches the round needs at its ordinary rate (eight to a batch, no batch lost to anything else):
// the time to serve them is the idle server's, and the saturated server's part is shared out within three periods of its saying so.
func TestTenThousandReadyOrganizationsOfASaturatedServerAreServedAtTheIdleServersOrdinaryRate(t *testing.T) {
	w := newWorld(t, nil, nil)
	ctx := t.Context()
	const ready = 10000
	if err := organizationsfix.New(testlib.OwnerHandle(t, w.url)).SeedOrganizations(ctx,
		organizationsfix.SeedOrganizationsParams{HomeCell: w.cell.Name(), Count: ready}); err != nil {
		t.Fatal(err)
	}
	seedReady(t, w, ready)
	saturated, idle := w.q, w.another("zz-idle", nil)
	for _, step := range []struct {
		q    *Queue
		busy bool
	}{{saturated, true}, {idle, false}} {
		if err := step.q.refreshPeers(ctx, step.busy); err != nil {
			t.Fatal(err)
		}
	}
	if idle.share != (share{0, 1}) {
		t.Fatalf("the idle server's share is %v, want the whole round", idle.share)
	}
	seen := map[uuid.UUID]bool{}
	batches := 0
	for ; len(seen) < ready && batches < ready; batches++ {
		orgs, err := idle.takeTurns(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range orgs {
			seen[o] = true
		}
	}
	// Eight Organizations to a batch is the most a read gives; the wrap of the round at its end may repeat a few.
	if limit := ready/batchSize + 5; batches > limit {
		t.Errorf("the idle server needed %d batches to reach %d Organizations, more than %d: it was held back by something other than the batch", batches, len(seen), limit)
	}
	if len(seen) != ready {
		t.Errorf("the idle server reached %d of %d Organizations", len(seen), ready)
	}
}

// A wake that came due before the place a walk of the old wakes has reached (a flow of Organizations ahead of it, so the walk does not
// come to an end) waits at most staleRestart sweeps: every staleRestart-th sweep starts again at the beginning.
func TestAnOldWakeBehindTheWalkOfOldWakesWaitsForAtMostAFewSweeps(t *testing.T) {
	w := newWorld(t, nil, nil)
	ctx := t.Context()
	const orgs = 1300 // five walks and a part of a sixth
	if err := organizationsfix.New(testlib.OwnerHandle(t, w.url)).SeedOrganizations(ctx,
		organizationsfix.SeedOrganizationsParams{HomeCell: w.cell.Name(), Count: 2 * orgs}); err != nil {
		t.Fatal(err)
	}
	other := w.another("other", nil)
	other.useShare(1, 2) // its own buckets are the odd ones: the Organizations here are all even
	seedWakesOf(t, w, []int{2}, 1)
	w.clock.Advance(15 * time.Millisecond)
	var rest []int
	for n := 4; n <= 2*orgs; n += 2 {
		rest = append(rest, n)
	}
	seedWakesOf(t, w, rest, 1)
	sweeps := 0
	sweep := func() {
		sweeps++
		if _, err := other.sweepWakes(ctx); err != nil {
			t.Fatal(err)
		}
	}
	w.clock.Advance(time.Millisecond)
	sweep() // nothing is old yet: the walk goes on to the 256th Organization
	w.clock.Advance(5 * time.Millisecond)
	for sweeps < staleRestart && jobOrgRows(t, w) == 0 {
		sweep()
	}
	if got := jobOrgRows(t, w); got != 1 {
		t.Errorf("%d Organizations in the round after %d sweeps, want only the one whose wake was old", got, sweeps)
	}
}

// A hundred thousand old wakes of an Organization whose row is held cost one probe: the walk goes on to the next Organization, whose old
// wake is applied by the first sweep.
func TestAHundredThousandHeldWakesDoNotKeepAnotherOrganizationsOldWakeFromBeingApplied(t *testing.T) {
	var ran atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "quick", noteless(&ran), KindOptions{}) }, nil)
	ctx := t.Context()
	other := w.another("other", nil)
	other.useShare(1, 2)
	hog := w.orgInPart(0, 2, "hog")
	victim := w.orgInPart(0, 2, "victim")
	w.enqueue(hog, "quick", "first")
	// The wakes are written before the row is held. A held transaction is idle while the test works in Go, and the pool ends one that
	// sits idle too long (data.DefaultIdleInTxTimeout): a hundred thousand round trips on a loaded machine outlast it. A wake takes no
	// lock and waits for none, so what the sweep meets, old wakes of an Organization whose row is held, is the same.
	// Each transaction writes a batch, so that none lasts as long as the pool lets a transaction last (data.LongestTransaction).
	const held, writers, batch = 100000, 4, 1000
	var writing []*spawn.Task
	for range writers {
		writing = append(writing, spawn.Go(ctx, "wakes of the hog", func(ctx context.Context) error {
			for range held / writers / batch {
				err := tenancy.InOrg(ctx, hog, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
					for range batch {
						if err := w.q.touch(ctx, jobsdb.New(tx), hog.Organization().ID(), "note", options{}); err != nil {
							return err
						}
					}
					return nil
				})
				if err != nil {
					return err
				}
			}
			return nil
		}))
	}
	for _, task := range writing {
		if err := task.Wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
	locked, release := make(chan struct{}), make(chan struct{})
	holder := spawn.Go(ctx, "holds the row", func(ctx context.Context) error {
		return tenancy.InOrg(ctx, hog, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			if _, err := jobsdb.New(tx).LockOrganization(ctx, hog.Organization().ID()); err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	})
	<-locked
	w.enqueueQuietly(victim, "quick", "v")
	w.clock.Advance(time.Hour)
	for range 2 {
		if _, err := other.sweepWakes(ctx); err != nil {
			t.Fatal(err)
		}
	}
	got, err := other.visit(ctx, victim.Organization().ID())
	close(release)
	if werr := holder.Wait(ctx); werr != nil {
		t.Fatal(werr)
	}
	if err != nil || got == nil {
		t.Errorf("the other Organization's old wake was not applied within two sweeps behind a hundred thousand held ones: %v, %v", got, err)
	}
}

// seedReady gives each of the first n Organizations scaleOrgID names one ready job, in parallel, and applies its wake.
func seedReady(t *testing.T, w *world, n int) {
	t.Helper()
	ctx := t.Context()
	var tasks []*spawn.Task
	for worker := range scaleWorkers {
		tasks = append(tasks, spawn.Go(ctx, "ready", func(ctx context.Context) error {
			for i := worker + 1; i <= n; i += scaleWorkers {
				org, err := w.cell.GetByID(ctx, scaleOrgID(i))
				if err != nil {
					return err
				}
				scope := admin.OrgScope(org)
				if err = w.ensureKeys(ctx, scope); err != nil {
					return err
				}
				err = tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
					_, eerr := w.q.Enqueue(ctx, tx, scope, "work", i)
					return eerr
				})
				if err != nil {
					return err
				}
				if err = w.q.applyWakes(ctx, []uuid.UUID{org.ID()}); err != nil {
					return err
				}
			}
			return nil
		}))
	}
	for _, task := range tasks {
		if err := task.Wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
}
