package stations_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// began queues an item, has the Station claim it and its module begin it with a hold.
func (f *unitFixture) began(st uuid.UUID, hold time.Duration) stations.Claim {
	f.t.Helper()
	item := f.enqueueIn(f.acme, "ping.echo")
	c := f.claim(f.acme, st)
	if c.Item != item {
		f.t.Fatalf("the Station claimed %s, want %s", c.Item, item)
	}
	f.mustStation(f.acme, st, func(ctx context.Context, u *work.Unit) error {
		return f.units().BeginIn(ctx, u, st, item, c.Fence, hold)
	})
	return c
}

func (f *unitFixture) renew(st uuid.UUID, c stations.Claim) (got stations.Renewal) {
	f.t.Helper()
	f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) (err error) {
		got, err = f.q.Renew(ctx, tx, f.acme, st, c.Item, c.Fence)
		return err
	})
	return got
}

// drop is a Station's word through the queue.
func (f *unitFixture) drop(st uuid.UUID, what stations.Dropped) (n int64) {
	f.t.Helper()
	f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) (err error) {
		n, err = f.q.Drop(ctx, tx, f.acme, st, what)
		return err
	})
	return n
}

// offered is how many items the queue hands the Station now, which also fails what it finds lost.
func (f *unitFixture) offered(q *stations.Queue, st uuid.UUID) (n int) {
	f.t.Helper()
	f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) error {
		got, err := q.Claim(ctx, tx, f.acme, stations.Claimer{Station: st}, 10)
		n = len(got)
		return err
	})
	return n
}

func (f *unitFixture) state(item uuid.UUID) (s stations.State) {
	f.t.Helper()
	f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) (err error) {
		s, err = f.q.Get(ctx, tx, f.acme, item)
		return err
	})
	return s
}

// lost takes what the hand-off tells the module of the items that were lost.
func (f *unitFixture) lost() (out []stations.Lost) {
	f.t.Helper()
	f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) (err error) {
		out, err = f.q.NotifyLost(ctx, tx, f.acme, []string{"ping.echo"}, 10)
		return err
	})
	return out
}

// An item its module began with a hold keeps its Station for that long after each renewal, which says so; it is lost once that is over. The
// hold counts from the first renewal: a Station that never heard of it counts on the common lease, and so does the queue.
func TestAnItemWithAHoldKeepsItsStationThroughASilence(t *testing.T) {
	const hold = 30 * time.Minute
	short := stations.Defaults().Lease
	for name, c := range map[string]struct {
		hold, want time.Duration
		renewed    bool
	}{
		"a hold":                    {hold, hold, true},
		"a hold nobody heard of":    {hold, short, false},
		"no hold":                   {0, short, true},
		"a hold under a lease":      {time.Second, short, true},
		"no hold, never renewed":    {0, short, false},
		"a hold as long as a lease": {short, short, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newUnitFixture(t)
			st, other := f.station(f.acme), f.station(f.acme)
			claim := f.began(st, c.hold)
			if c.renewed {
				f.clk.Advance(5 * time.Second)
				if got := f.renew(st, claim); got.Lease != c.want || !got.LeaseExpires.Equal(f.clk.Now().Add(c.want)) {
					t.Errorf("the renewal answers a lease of %s until %s, want %s", got.Lease, got.LeaseExpires, c.want)
				}
			}
			f.clk.Advance(c.want - time.Second)
			if f.offered(f.q, other); f.state(claim.Item).State != "leased" {
				t.Fatalf("a second before the end the item is %+v", f.state(claim.Item))
			}
			f.clk.Advance(time.Second)
			if n := f.offered(f.q, other); n != 0 || f.state(claim.Item).Outcome != "lost" {
				t.Errorf("at the end %d items were offered and the item is %+v, want it lost", n, f.state(claim.Item))
			}
		})
	}
}

// A Station that was silent and renews in time, or after the end while nothing took the item, still holds it, and reports once.
func TestAStationThatComesBackStillHoldsWhatNothingReplaced(t *testing.T) {
	f := newUnitFixture(t)
	st := f.station(f.acme)
	claim := f.began(st, 30*time.Minute)
	f.renew(st, claim)
	f.clk.Advance(29 * time.Minute)
	f.renew(st, claim)
	f.clk.Advance(31 * time.Minute)
	finish := func() (got stations.Finished, err error) {
		err = f.asStation(f.acme, st, func(ctx context.Context, u *work.Unit) (e error) {
			got, e = f.units().FinishIn(ctx, u, st, claim.Item, claim.Fence, stations.OutcomeSucceeded, "ok")
			return e
		})
		return got, err
	}
	if got, err := finish(); err != nil || got.Replayed {
		t.Errorf("the late report: %v, %+v", err, got)
	}
	if got, err := finish(); err != nil || !got.Replayed {
		t.Errorf("the report again: %v, %+v, want the first answer", err, got)
	}
}

// A server that has just started finds no lease ended for the length of one: the Stations could not renew while it was away. What waits, and
// what a Station handed back, is offered at once.
func TestAServerThatJustStartedCallsNothingLost(t *testing.T) {
	f := newUnitFixture(t)
	st, other := f.station(f.acme), f.station(f.acme)
	begun := f.began(st, 0)
	waits := f.enqueueIn(f.acme, "ping.echo")
	plain := f.claim(f.acme, st)
	f.clk.Advance(10 * time.Minute) // the server is away
	q, err := stations.New(stations.Config{Clock: f.clk, Recorder: f.rec, ModuleKinds: testKinds})
	if err != nil {
		t.Fatal(err)
	}
	f.clk.Advance(stations.Defaults().Lease - time.Second)
	if n := f.offered(q, other); n != 0 || f.state(begun.Item).State != "leased" || f.state(plain.Item).Fence != plain.Fence {
		t.Fatalf("the server that started offers %d items, the begun one is %+v and the other %+v", n, f.state(begun.Item), f.state(plain.Item))
	}
	f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) error {
		return q.Release(ctx, tx, f.acme, st, plain.Item, plain.Fence)
	})
	if n := f.offered(q, other); n != 1 || f.state(waits).State != "leased" {
		t.Errorf("%d items were offered, want the one that was handed back", n)
	}
	f.clk.Advance(time.Second)
	if f.offered(q, other); f.state(begun.Item).Outcome != "lost" {
		t.Errorf("one lease after the start the item nobody renewed is %+v, want it lost", f.state(begun.Item))
	}
}

// What a revoked Station held and did not begin is offered at once also by a server that has just started, and a claim of each still counts.
func TestWhatARevokedStationDidNotBeginIsOfferedByAServerThatJustStarted(t *testing.T) {
	f := newUnitFixture(t)
	other := f.station(f.acme)
	item := f.enqueueIn(f.acme, "ping.echo")
	for i := range stations.Defaults().MaxAttempts {
		st := f.station(f.acme)
		if got := f.claim(f.acme, st); got.Item != item || got.Attempt != i+1 {
			t.Fatalf("claim %d: %+v", i+1, got)
		}
		f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := f.q.ReleaseStation(ctx, tx, f.acme, st)
			return err
		})
	}
	if n := f.offered(f.q, other); n != 0 || f.state(item).Outcome != "lost" {
		t.Errorf("after the last claim %d items were offered and the item is %+v, want it lost", n, f.state(item))
	}
}

// A Station says that it no longer works on an item, or on anything: what had begun is lost now, with nothing left to wait for, the rest is
// offered again, and it cannot say it of what it does not hold.
func TestAStationsWordEndsWhatItHeldAndNothingElse(t *testing.T) {
	f := newUnitFixture(t)
	st, other := f.station(f.acme), f.station(f.acme)
	one, two := f.began(st, time.Hour), f.began(st, time.Hour)
	theirs := f.began(other, time.Hour)
	for _, c := range []stations.Claim{one, two} {
		f.renew(st, c)
	}
	f.enqueueIn(f.acme, "ping.echo")
	plain := f.claim(f.acme, st)
	for name, c := range map[string]struct {
		said stations.Dropped
		want int64
	}{
		"another fence":          {stations.Dropped{Item: one.Item, Fence: one.Fence + 1}, 0},
		"another Station's item": {stations.Dropped{Item: theirs.Item, Fence: theirs.Fence}, 0},
		"no item of the queue":   {stations.Dropped{Item: uuid.New(), Fence: 1}, 0},
		"one item":               {stations.Dropped{Item: one.Item, Fence: one.Fence}, 1},
	} {
		if n := f.drop(st, c.said); n != c.want {
			t.Fatalf("the word about %s let go of %d items, want %d", name, n, c.want)
		}
	}
	if a, b := f.state(one.Item), f.state(two.Item); a.Outcome != "lost" || a.ResultCode != "" || b.State != "leased" {
		t.Errorf("after the word about one item it is %+v and the other %+v", a, b)
	}
	if got := f.lost(); len(got) != 1 || got[0].Item != one.Item || !got[0].Until.Equal(f.clk.Now()) {
		t.Errorf("the module hears %+v, want one item whose Station works on it no more", got)
	}
	if n, again := f.drop(st, stations.Dropped{}), f.drop(st, stations.Dropped{}); n != 2 || again != 0 {
		t.Errorf("the word about everything let go of %d items, and said again of %d, want 2 and none", n, again)
	}
	if f.state(two.Item).Outcome != "lost" || f.state(theirs.Item).State != "leased" {
		t.Errorf("the item it held is %+v and the other Station's %+v", f.state(two.Item), f.state(theirs.Item))
	}
	if got := f.claim(f.acme, other); got.Item != plain.Item || got.Fence <= plain.Fence {
		t.Errorf("the item that was not begun is offered as %+v", got)
	}
}

// A Station that is not heard of reads nothing with the credential of its item after a common lease, however long it keeps the item; when it
// renews, it reads again.
func TestAReadCredentialEndsBeforeALongLease(t *testing.T) {
	f := readWorld(t)
	st := f.station(f.acme)
	claim := f.began(st, time.Hour)
	f.renew(st, claim)
	cred, err := f.mint(st, claim.Item, claim.Fence, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	end := f.clk.Now().Add(stations.Defaults().Lease)
	if got, verr := f.verify(f.acme, cred.Text); verr != nil || !got.LeaseExpires.Equal(end) {
		t.Errorf("the credential reads until %s (%v), want %s", got.LeaseExpires, verr, end)
	}
	f.clk.Advance(stations.Defaults().Lease)
	if _, err = f.verify(f.acme, cred.Text); !errors.Is(err, stations.ErrReadRefused) {
		t.Errorf("a silent Station reads: %v", err)
	}
	f.renew(st, claim)
	if _, err = f.verify(f.acme, cred.Text); err != nil {
		t.Errorf("a Station that renewed again: %v", err)
	}
}

// The word that earlier runs of a Station's program are over lets go of what those claimed, and of nothing a later run claimed, however late
// it arrives; the word of a run that stops lets go of its own too. A claim that names no run is one of an earlier build.
func TestTheWordOfARunReachesNoLaterRun(t *testing.T) {
	first, second, third := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	for name, c := range map[string]struct {
		by   uuid.UUID
		what stations.Dropped
		gone bool
	}{
		"a start after it":        {first, stations.Dropped{Start: second}, true},
		"its own start, late":     {second, stations.Dropped{Start: second}, false},
		"its own stop":            {second, stations.Dropped{Start: second, IsStartOver: true}, true},
		"the stop of an earlier":  {third, stations.Dropped{Start: second, IsStartOver: true}, false},
		"the start of an earlier": {third, stations.Dropped{Start: second}, false},
		"no run was named":        {uuid.Nil, stations.Dropped{Start: second}, true},
		"a word without a run":    {third, stations.Dropped{}, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newUnitFixture(t)
			st := f.station(f.acme)
			item := f.enqueueIn(f.acme, "ping.echo")
			f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) error {
				_, err := f.q.Claim(ctx, tx, f.acme, stations.Claimer{Station: st, Start: c.by}, 1)
				return err
			})
			if n := f.drop(st, c.what); (n == 1) != c.gone || (f.state(item).State == "queued") != c.gone {
				t.Errorf("the word let go of %d items and the item is %s, want it gone: %v", n, f.state(item).State, c.gone)
			}
		})
	}
}
