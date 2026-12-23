package stations_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/stationdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// testKinds are the kinds of item the test modules declare: ping's, and another module's. Any other kind is the kernel's.
var testKinds = map[string]string{"ping.echo": "ping", "other.note": "other"}

// errRevoked is what the test's Station check answers for a Station it refuses.
var errRevoked = errors.New("test: the Station is refused")

// EndCall is the recorder's call entry, which these tests do not use.
func (*recorder) EndCall(context.Context, tenancy.Tx, tenancy.Scope) error { return nil }

// unitFixture is two Organizations (acme and globex) on one cell, and the queue of one server with the module kinds of testKinds. The
// module of the units is ping. A Station is refused by the test's check once it is revoked.
type unitFixture struct {
	t       *testing.T
	acme    tenancy.Scope
	globex  tenancy.Scope
	pool    uuid.UUID
	clk     *clock.Fake
	rec     *recorder
	q       *stations.Queue
	checker worktest.Units
	// ref is the token reference of every Station's current key version.
	ref     uuid.UUID
	revoked map[uuid.UUID]bool
}

func newUnitFixture(t *testing.T) *unitFixture {
	t.Helper()
	cell, _ := wall.NewCellWith(t, wall.Pool{})
	f := &unitFixture{t: t, acme: wall.NewOrganization(t, cell, "acme"), globex: wall.NewOrganization(t, cell, "globex"),
		pool: uuid.New(), clk: clock.NewFake(wallStart), rec: &recorder{}, ref: uuid.New(), revoked: map[uuid.UUID]bool{}}
	q, err := stations.New(stations.Config{Clock: f.clk, Recorder: f.rec, ModuleKinds: testKinds})
	if err != nil {
		t.Fatal(err)
	}
	f.q = q
	f.checker = worktest.Units{Module: "ping", Recorder: f.rec, Checker: wall.Checker(t, cell)}
	f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) error {
		return stationdb.New(tx).InsertPool(ctx, stationdb.InsertPoolParams{OrgID: f.acme.Organization().ID(), ID: f.pool, Name: "builders"})
	})
	return f
}

func (f *unitFixture) inOrg(scope tenancy.Scope, fn func(ctx context.Context, tx tenancy.Tx) error) {
	f.t.Helper()
	if err := wall.InOrg(f.t.Context(), scope, tenancy.Options{}, fn); err != nil {
		f.t.Fatal(err)
	}
}

// hold is the test's Station check: it refuses a revoked Station and a token reference other than the current one.
func (f *unitFixture) hold(_ context.Context, _ tenancy.Tx, _ tenancy.Scope, station uuid.UUID, tokenRef string) error {
	if f.revoked[station] || tokenRef != f.ref.String() {
		return errRevoked
	}
	return nil
}

func (f *unitFixture) units() *stations.Units { return f.q.Units(f.hold) }

// in runs fn as a unit of the module for the Organization of scope, acting as a person.
func (f *unitFixture) in(scope tenancy.Scope, fn func(ctx context.Context, u *work.Unit) error) error {
	// A Station's actor is set only by the API part, so these tests act as a person: the forms that name a Station refuse them, and
	// the Station's own paths are tested through the server (cmd/server).
	ctx := actortest.User(f.t.Context(), uuid.New(), uuid.New())
	return f.checker.Do(ctx, scope, false, fn)
}

// must runs fn in a unit as a person and fails the test on an error.
func (f *unitFixture) must(scope tenancy.Scope, fn func(ctx context.Context, u *work.Unit) error) {
	f.t.Helper()
	if err := f.in(scope, fn); err != nil {
		f.t.Fatal(err)
	}
}

// station adds a Station of the pool to the Organization of scope.
func (f *unitFixture) station(scope tenancy.Scope) uuid.UUID {
	f.t.Helper()
	id := uuid.New()
	f.inOrg(scope, func(ctx context.Context, tx tenancy.Tx) error {
		return stationdb.New(tx).InsertStation(ctx, stationdb.InsertStationParams{
			OrgID: scope.Organization().ID(), ID: id, PoolID: f.pool, JoinCodeID: uuid.New(), PublicKey: make([]byte, 32), Labels: []string{}, Now: f.clk.Now(),
		})
	})
	return id
}

// enqueueIn queues a ping item in a unit of ping, and returns its id.
func (f *unitFixture) enqueueIn(scope tenancy.Scope, kind string) uuid.UUID {
	f.t.Helper()
	var id uuid.UUID
	f.must(scope, func(ctx context.Context, u *work.Unit) error {
		var err error
		id, err = f.units().EnqueueIn(ctx, u, stations.Item{Pool: f.pool, Kind: kind, Subject: uuid.New()})
		return err
	})
	return id
}

// kernelEnqueue queues an item of any kind through the kernel's form, which records its entry.
func (f *unitFixture) kernelEnqueue(scope tenancy.Scope, kind string) uuid.UUID {
	f.t.Helper()
	var id uuid.UUID
	f.inOrg(scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		id, err = f.q.Enqueue(ctx, tx, scope, stations.Item{Pool: f.pool, Kind: kind, Subject: uuid.New()}, func(fn func()) error { fn(); return nil })
		return err
	})
	return id
}

// claim takes one item for the Station, through the kernel's claim, and returns it.
func (f *unitFixture) claim(scope tenancy.Scope, station uuid.UUID) stations.Claim {
	f.t.Helper()
	var got []stations.Claim
	f.inOrg(scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		got, err = f.q.Claim(ctx, tx, scope, stations.Claimer{Station: station}, 1)
		return err
	})
	if len(got) != 1 {
		f.t.Fatalf("the Station claimed %d items, want 1", len(got))
	}
	return got[0]
}

// A module queues only the kinds it declares, in its unit, and the queuing writes no entry of the ledger.
func TestEnqueueInQueuesOnlyTheModulesKinds(t *testing.T) {
	f := newUnitFixture(t)
	before := len(f.rec.entries)
	f.must(f.acme, func(ctx context.Context, u *work.Unit) error {
		for _, kind := range []string{"other.note", "test.step"} {
			if _, err := f.units().EnqueueIn(ctx, u, stations.Item{Pool: f.pool, Kind: kind, Subject: uuid.New()}); !errors.Is(err, stations.ErrNotYourKind) {
				t.Errorf("a unit of ping queued %s: %v", kind, err)
			}
		}
		return nil
	})
	id := f.enqueueIn(f.acme, "ping.echo")
	if len(f.rec.entries) != before {
		t.Fatalf("the module's queuing wrote %d entries", len(f.rec.entries)-before)
	}
	var st stations.State
	f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		st, err = f.q.Get(ctx, tx, f.acme, id)
		return err
	})
	if st.Kind != "ping.echo" || st.State != "queued" {
		t.Fatalf("the queued item: %+v", st)
	}
}

// The forms that name a Station refuse a unit whose actor is not that Station, with the answer for a missing item, and do nothing
// else before they refuse. The Station's own paths are tested through the server (cmd/server).
func TestTheFormsThatNameAStationRefuseAUnitThatIsNotItsStation(t *testing.T) {
	f := newUnitFixture(t)
	st := f.station(f.acme)
	item := f.enqueueIn(f.acme, "ping.echo")
	got := f.claim(f.acme, st)
	f.must(f.acme, func(ctx context.Context, u *work.Unit) error {
		if _, err := f.units().HeldIn(ctx, u, st, item, got.Fence); !errors.Is(err, stations.ErrFence) {
			t.Errorf("HeldIn in a person's unit: %v, want ErrFence", err)
		}
		if _, err := f.units().FinishIn(ctx, u, st, item, got.Fence, stations.OutcomeSucceeded, "done"); !errors.Is(err, stations.ErrFence) {
			t.Errorf("FinishIn in a person's unit: %v, want ErrFence", err)
		}
		return nil
	})
	f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) error {
		st, err := f.q.Get(ctx, tx, f.acme, item)
		if err != nil || st.State != "leased" || st.Fence != got.Fence {
			t.Errorf("the item after the refused forms: %+v, %v", st, err)
		}
		return err
	})
}

// CancelIn makes a queued or leased item final, refuses its holder's renewal, and changes nothing when the item is final already. An
// item of another kind is ErrNotFound. The holder's finish and read after a cancel are refused by the server's tests.
func TestCancelInEndsAnItemAndRefusesItsHolder(t *testing.T) {
	f := newUnitFixture(t)
	st := f.station(f.acme)
	queued := f.enqueueIn(f.acme, "ping.echo")
	cancel := func(item uuid.UUID) (bool, error) {
		var changed bool
		err := f.in(f.acme, func(ctx context.Context, u *work.Unit) error {
			var cerr error
			changed, cerr = f.units().CancelIn(ctx, u, item)
			return cerr
		})
		return changed, err
	}
	if changed, err := cancel(queued); err != nil || !changed {
		t.Fatalf("cancel of a queued item: %v, %v", changed, err)
	}
	var st1 stations.State
	f.must(f.acme, func(ctx context.Context, u *work.Unit) error {
		var err error
		st1, err = f.units().StateIn(ctx, u, queued)
		return err
	})
	if st1.State != "failed" || st1.Outcome != "failed" || st1.ResultCode != stations.CodeCanceled {
		t.Fatalf("the canceled item: %+v", st1)
	}
	if changed, err := cancel(queued); err != nil || changed {
		t.Fatalf("cancel of a final item: %v, %v", changed, err)
	}

	leased := f.enqueueIn(f.acme, "ping.echo")
	got := f.claim(f.acme, st)
	if got.Item != leased {
		t.Fatalf("claimed %v, want %v", got.Item, leased)
	}
	if changed, err := cancel(leased); err != nil || !changed {
		t.Fatalf("cancel of a leased item: %v, %v", changed, err)
	}
	f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) error {
		if _, err := f.q.Renew(ctx, tx, f.acme, st, leased, got.Fence); !errors.Is(err, stations.ErrFence) {
			t.Errorf("the holder's renewal after the cancel: %v, want ErrFence", err)
		}
		return nil
	})

	kernel := f.kernelEnqueue(f.acme, "test.step")
	f.must(f.acme, func(ctx context.Context, u *work.Unit) error {
		if _, err := f.units().CancelIn(ctx, u, kernel); !errors.Is(err, stations.ErrNotFound) {
			t.Errorf("cancel of a kernel kind: %v, want ErrNotFound", err)
		}
		if _, err := f.units().StateIn(ctx, u, kernel); !errors.Is(err, stations.ErrNotFound) {
			t.Errorf("read of a kernel kind: %v, want ErrNotFound", err)
		}
		return nil
	})
}

// StopIn asks the Station that works on an item to stop it: the Station hears of it when it renews, keeps the item under its fence and
// reports its end, and the item's read credentials are refused from then on. An item no Station works on is left for CancelIn.
func TestStopInAsksTheStationThatWorksOnAnItemAndLeavesItTheItem(t *testing.T) {
	f := readWorld(t)
	st := f.station(f.acme)
	stop := func(item uuid.UUID) (asked bool) {
		t.Helper()
		f.must(f.acme, func(ctx context.Context, u *work.Unit) (err error) {
			asked, err = f.units().StopIn(ctx, u, item)
			return err
		})
		return asked
	}
	renew := func(c stations.Claim) (got stations.Renewal) {
		t.Helper()
		f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) (err error) {
			got, err = f.q.Renew(ctx, tx, f.acme, st, c.Item, c.Fence)
			return err
		})
		return got
	}
	item := f.enqueueIn(f.acme, "ping.echo")
	if stop(item) {
		t.Error("an item that waits was asked to stop")
	}
	claim := f.claim(f.acme, st)
	if stop(item) || renew(claim).Stop {
		t.Error("an item that was claimed and not begun was asked to stop")
	}
	cred, err := f.mint(st, item, claim.Fence, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	f.mustStation(f.acme, st, func(ctx context.Context, u *work.Unit) error {
		return f.units().BeginIn(ctx, u, st, item, claim.Fence, 0)
	})
	if renew(claim).Stop {
		t.Error("the Station was asked to stop before anyone asked for it")
	}
	for range 2 { // to ask again changes nothing
		if !stop(item) {
			t.Error("the item a Station works on was not asked to stop")
		}
	}
	if got := renew(claim); !got.Stop || !got.LeaseExpires.Equal(f.clk.Now().Add(stations.Defaults().Lease)) {
		t.Errorf("the renewal after the stop: %+v", got)
	}
	if _, err = f.verify(f.acme, cred.Text); !errors.Is(err, stations.ErrReadRefused) {
		t.Errorf("the read credential of a stopped item: %v, want a refusal", err)
	}
	f.mustStation(f.acme, st, func(ctx context.Context, u *work.Unit) error {
		_, ferr := f.units().FinishIn(ctx, u, st, item, claim.Fence, stations.OutcomeFailed, stations.CodeCanceled)
		return ferr
	})
	if stop(item) {
		t.Error("an item that ended was asked to stop")
	}
	kernel := f.kernelEnqueue(f.acme, "test.step")
	f.must(f.acme, func(ctx context.Context, u *work.Unit) error {
		if _, serr := f.units().StopIn(ctx, u, kernel); !errors.Is(serr, stations.ErrNotFound) {
			t.Errorf("a stop of a kernel kind: %v, want ErrNotFound", serr)
		}
		return nil
	})
}

// asStation runs fn as a unit of the module for the Organization of scope, acting as the Station, which signs with the current key.
func (f *unitFixture) asStation(scope tenancy.Scope, station uuid.UUID, fn func(ctx context.Context, u *work.Unit) error) error {
	ctx := actortest.Station(f.t.Context(), station, f.ref.String(), uuid.New())
	return f.checker.Do(ctx, scope, false, fn)
}

// mustStation runs asStation and fails the test on an error.
func (f *unitFixture) mustStation(scope tenancy.Scope, station uuid.UUID, fn func(ctx context.Context, u *work.Unit) error) {
	f.t.Helper()
	if err := f.asStation(scope, station, fn); err != nil {
		f.t.Fatal(err)
	}
}

// HeldIn answers the holder's live item under its fence, and every other case with the same ErrFence: an item that is not there, one of
// another Organization, one of another module's kind, another fence, another Station's, and a lease that ended.
func TestHeldInAnswersTheHoldersLiveItemAndOtherwiseErrFence(t *testing.T) {
	f := newUnitFixture(t)
	st := f.station(f.acme)
	item := f.enqueueIn(f.acme, "ping.echo")
	got := f.claim(f.acme, st)
	var held stations.Held
	f.mustStation(f.acme, st, func(ctx context.Context, u *work.Unit) error {
		var err error
		held, err = f.units().HeldIn(ctx, u, st, item, got.Fence)
		return err
	})
	if held.Kind != "ping.echo" || held.Subject != got.Subject || held.Attempt != 1 || !held.LeaseExpires.Equal(got.LeaseExpires) {
		t.Fatalf("held: %+v, claimed: %+v", held, got)
	}
	globexItem := f.kernelEnqueue(f.globex, "ping.echo")
	other := f.kernelEnqueue(f.acme, "other.note")
	otherHolder := f.station(f.acme)
	if otherClaim := f.claim(f.acme, otherHolder); otherClaim.Item != other {
		t.Fatalf("claimed %v, want the other module's %v", otherClaim.Item, other)
	}
	anotherStation := f.station(f.acme)
	cases := []struct {
		name    string
		station uuid.UUID
		item    uuid.UUID
		fence   int64
	}{
		{"no such item", st, uuid.New(), got.Fence},
		{"another Organization's item", st, globexItem, got.Fence},
		{"another module's kind", otherHolder, other, got.Fence},
		{"a wrong fence", st, item, got.Fence + 1},
		{"a Station that does not hold it", anotherStation, item, got.Fence},
	}
	for _, c := range cases {
		f.mustStation(f.acme, c.station, func(ctx context.Context, u *work.Unit) error {
			if _, err := f.units().HeldIn(ctx, u, c.station, c.item, c.fence); !errors.Is(err, stations.ErrFence) {
				t.Errorf("%s: %v, want ErrFence", c.name, err)
			}
			return nil
		})
	}
	f.clk.Advance(stations.Defaults().Lease + time.Second)
	f.mustStation(f.acme, st, func(ctx context.Context, u *work.Unit) error {
		if _, err := f.units().HeldIn(ctx, u, st, item, got.Fence); !errors.Is(err, stations.ErrFence) {
			t.Errorf("a lease that ended: %v, want ErrFence", err)
		}
		return nil
	})
}

// FinishIn finishes the holder's item once, answers its repeat as Replayed, refuses another result under the same fence and a fence that is
// not the holder's, and records no entry: the module records its own.
func TestFinishInIsExactlyOnceAndRecordsNothing(t *testing.T) {
	f := newUnitFixture(t)
	st := f.station(f.acme)
	item := f.enqueueIn(f.acme, "ping.echo")
	got := f.claim(f.acme, st)
	finish := func(outcome, code string, fence int64) (stations.Finished, error) {
		var done stations.Finished
		err := f.asStation(f.acme, st, func(ctx context.Context, u *work.Unit) error {
			var ferr error
			done, ferr = f.units().FinishIn(ctx, u, st, item, fence, outcome, code)
			return ferr
		})
		return done, err
	}
	before := len(f.rec.entries)
	if done, err := finish(stations.OutcomeSucceeded, "done", got.Fence); err != nil || done.Replayed {
		t.Fatalf("the first finish: %+v, %v", done, err)
	}
	if done, err := finish(stations.OutcomeSucceeded, "done", got.Fence); err != nil || !done.Replayed {
		t.Fatalf("a repeat of the finish: %+v, %v", done, err)
	}
	if _, err := finish(stations.OutcomeFailed, "done", got.Fence); !errors.Is(err, stations.ErrConflict) {
		t.Errorf("another outcome: %v, want ErrConflict", err)
	}
	if _, err := finish(stations.OutcomeSucceeded, "other", got.Fence); !errors.Is(err, stations.ErrConflict) {
		t.Errorf("another code: %v, want ErrConflict", err)
	}
	if _, err := finish(stations.OutcomeSucceeded, "done", got.Fence+1); !errors.Is(err, stations.ErrFence) {
		t.Errorf("a wrong fence: %v, want ErrFence", err)
	}
	if _, err := finish("lost", "done", got.Fence); !errors.Is(err, stations.ErrOutcome) {
		t.Errorf("an outcome that is not one: %v, want ErrOutcome", err)
	}
	if len(f.rec.entries) != before {
		t.Fatalf("the module's finishes wrote %d entries", len(f.rec.entries)-before)
	}
	kernel := f.kernelEnqueue(f.acme, "test.step")
	if kc := f.claim(f.acme, st); kc.Item != kernel {
		t.Fatalf("claimed %v, want the kernel's %v", kc.Item, kernel)
	}
	f.mustStation(f.acme, st, func(ctx context.Context, u *work.Unit) error {
		if _, err := f.units().FinishIn(ctx, u, st, kernel, got.Fence+1, stations.OutcomeSucceeded, "done"); !errors.Is(err, stations.ErrFence) {
			t.Errorf("a kernel kind finished through a module: %v, want ErrFence", err)
		}
		return nil
	})
}

// The commit check does not refuse a module's unit that finishes an item and records nothing: the queue's table is bookkeeping, and a
// module's own operations record their entries (each module's tests check them). This pins that design.
func TestTheCommitCheckDoesNotRefuseAnUnrecordedFinishOfAQueueItem(t *testing.T) {
	f := newUnitFixture(t)
	st := f.station(f.acme)
	item := f.enqueueIn(f.acme, "ping.echo")
	got := f.claim(f.acme, st)
	err := f.asStation(f.acme, st, func(ctx context.Context, u *work.Unit) error {
		_, ferr := f.units().FinishIn(ctx, u, st, item, got.Fence, stations.OutcomeSucceeded, "done")
		return ferr
	})
	if err != nil {
		t.Fatalf("a finish with no entry of the module's was refused: %v", err)
	}
	var state stations.State
	f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) error {
		var gerr error
		state, gerr = f.q.Get(ctx, tx, f.acme, item)
		return gerr
	})
	if state.State != stations.OutcomeSucceeded {
		t.Fatalf("the item after the finish: %+v", state)
	}
}

// A revoked Station is refused by every form that names it: its check refuses it, and nothing changes.
func TestARevokedStationIsRefusedByEveryFormThatNamesIt(t *testing.T) {
	f := newUnitFixture(t)
	st := f.station(f.acme)
	item := f.enqueueIn(f.acme, "ping.echo")
	got := f.claim(f.acme, st)
	f.revoked[st] = true
	err := f.asStation(f.acme, st, func(ctx context.Context, u *work.Unit) error {
		if _, err := f.units().HeldIn(ctx, u, st, item, got.Fence); !errors.Is(err, errRevoked) {
			t.Errorf("HeldIn of a revoked Station: %v", err)
		}
		if _, err := f.units().FinishIn(ctx, u, st, item, got.Fence, stations.OutcomeSucceeded, "done"); !errors.Is(err, errRevoked) {
			t.Errorf("FinishIn of a revoked Station: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var state stations.State
	f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) error {
		var gerr error
		state, gerr = f.q.Get(ctx, tx, f.acme, item)
		return gerr
	})
	if state.State != "leased" || state.Fence != got.Fence {
		t.Fatalf("the item of a revoked Station changed: %+v", state)
	}
}

// A pool is chosen for a module only when there is no choice to make.
func TestOnlyPoolInIsThePoolOnlyWhenThereIsExactlyOne(t *testing.T) {
	f := newUnitFixture(t)
	only := func(scope tenancy.Scope) (id uuid.UUID, ok bool) {
		f.must(scope, func(ctx context.Context, u *work.Unit) (err error) {
			id, ok, err = f.units().OnlyPoolIn(ctx, u)
			return err
		})
		return id, ok
	}
	if id, ok := only(f.acme); !ok || id != f.pool {
		t.Errorf("one pool: %v, %v", id, ok)
	}
	if id, ok := only(f.globex); ok || id != uuid.Nil {
		t.Errorf("no pool: %v, %v", id, ok)
	}
	f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) error {
		return stationdb.New(tx).InsertPool(ctx, stationdb.InsertPoolParams{OrgID: f.acme.Organization().ID(), ID: uuid.New(), Name: "testers"})
	})
	if id, ok := only(f.acme); ok || id != uuid.Nil {
		t.Errorf("two pools: %v, %v", id, ok)
	}
}

// The part of a file a Station asks for is given only to the Station that holds the item: a person's unit names no Station.
func TestHoldsInRefusesAUnitThatIsNotItsStation(t *testing.T) {
	f := newUnitFixture(t)
	st := f.station(f.acme)
	item := f.enqueueIn(f.acme, "ping.echo")
	got := f.claim(f.acme, st)
	f.must(f.acme, func(ctx context.Context, u *work.Unit) error {
		if _, err := f.units().HoldsIn(ctx, u, st, item, got.Fence); !errors.Is(err, stations.ErrFence) {
			t.Errorf("a person's unit: %v, want ErrFence", err)
		}
		return nil
	})
	f.mustStation(f.acme, st, func(ctx context.Context, u *work.Unit) error {
		held, err := f.units().HoldsIn(ctx, u, st, item, got.Fence)
		if err != nil || held.Kind != "ping.echo" || held.Subject != got.Subject {
			t.Errorf("the holder: %+v, %v", held, err)
		}
		if _, err = f.units().HoldsIn(ctx, u, st, item, got.Fence+1); !errors.Is(err, stations.ErrFence) {
			t.Errorf("a wrong fence: %v, want ErrFence", err)
		}
		return nil
	})
}
