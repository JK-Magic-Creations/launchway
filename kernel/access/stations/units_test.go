package stations_test

import (
	"context"
	"errors"
	"testing"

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
func (r *recorder) EndCall(context.Context, tenancy.Tx, tenancy.Scope) error { return nil }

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
func (f *unitFixture) in(scope tenancy.Scope, station uuid.UUID, fn func(ctx context.Context, u *work.Unit) error) error {
	// A Station's actor is set only by the API part, so these tests act as a person: the forms that name a Station refuse them, and
	// the Station's own paths are tested through the server (cmd/server).
	ctx := actortest.User(f.t.Context(), uuid.New(), uuid.New())
	return f.checker.Do(ctx, scope, false, fn)
}

// must runs in for the Station and fails the test on an error.
func (f *unitFixture) must(scope tenancy.Scope, station uuid.UUID, fn func(ctx context.Context, u *work.Unit) error) {
	f.t.Helper()
	if err := f.in(scope, station, fn); err != nil {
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
	f.must(scope, uuid.Nil, func(ctx context.Context, u *work.Unit) error {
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
		got, err = f.q.Claim(ctx, tx, scope, station, 1)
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
	f.must(f.acme, uuid.Nil, func(ctx context.Context, u *work.Unit) error {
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
	f.must(f.acme, uuid.Nil, func(ctx context.Context, u *work.Unit) error {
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
		err := f.in(f.acme, uuid.Nil, func(ctx context.Context, u *work.Unit) error {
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
	f.must(f.acme, uuid.Nil, func(ctx context.Context, u *work.Unit) error {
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
	f.must(f.acme, uuid.Nil, func(ctx context.Context, u *work.Unit) error {
		if _, err := f.units().CancelIn(ctx, u, kernel); !errors.Is(err, stations.ErrNotFound) {
			t.Errorf("cancel of a kernel kind: %v, want ErrNotFound", err)
		}
		if _, err := f.units().StateIn(ctx, u, kernel); !errors.Is(err, stations.ErrNotFound) {
			t.Errorf("read of a kernel kind: %v, want ErrNotFound", err)
		}
		return nil
	})
}
