package stations_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/objectblob"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations/internal/itemdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// objectsFixture is the unit fixture with the objects of Stations over a fake blob service: ping's kind of item writes a log that grows
// and an artifact that is sent whole, each bounded by 64 bytes.
type objectsFixture struct {
	*unitFixture
	objects *stations.Objects
	blob    *objectblob.Blob
}

func newObjectsFixture(t *testing.T) *objectsFixture {
	t.Helper()
	f := &objectsFixture{unitFixture: newUnitFixture(t), blob: objectblob.New()}
	f.blob.InTx = func(ctx context.Context, scope tenancy.Scope, fn func(ctx context.Context, tx tenancy.Tx) error) error {
		return wall.InOrg(ctx, scope, tenancy.Options{}, fn)
	}
	limit := func(context.Context, tenancy.Tx, tenancy.Scope) (int64, error) { return 64, nil }
	var err error
	f.objects, err = stations.NewObjects(stations.ObjectsConfig{Blob: f.blob, Clock: f.clk, ListLimit: 10, Writes: map[string]map[string]stations.Write{
		"ping.echo": {
			"log":      {Module: "ping", Name: "log", BlobKind: "ping-log", Growing: true, MaxBytes: limit},
			"artifact": {Module: "ping", Name: "artifact", BlobKind: "ping-artifact", MaxBytes: limit},
		},
		"other.note": {"memo": {Module: "other", Name: "memo", BlobKind: "other-memo", Growing: true, MaxBytes: limit}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// plan is what the request of a Station finds, in the Organization's transaction: the plan, or why there is none.
func (f *objectsFixture) plan(station, item uuid.UUID, fence int64, name string) (stations.Plan, error) {
	f.t.Helper()
	var plan stations.Plan
	var err error
	f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) error {
		plan, err = f.objects.Plan(ctx, tx, f.acme, station, item, fence, name)
		return nil
	})
	return plan, err
}

// mustPlan is plan for a hold that is there.
func (f *objectsFixture) mustPlan(station, item uuid.UUID, fence int64, name string) stations.Plan {
	f.t.Helper()
	plan, err := f.plan(station, item, fence, name)
	if err != nil {
		f.t.Fatalf("the plan of %s: %v", name, err)
	}
	return plan
}

// held is an item of ping that a Station of acme holds, with the Station and the claim.
func (f *objectsFixture) held() (station, item uuid.UUID, claim stations.Claim) {
	f.t.Helper()
	station = f.station(f.acme)
	item = f.enqueueIn(f.acme, "ping.echo")
	return station, item, f.claim(f.acme, station)
}

// A Station writes an object only of an item it holds under the fence it names, and only one the kind declares; every refusal of the
// hold is the same answer, and the lease that has ended is no hold.
func TestAPlanNeedsTheItemHeldUnderTheFenceAndAnObjectTheKindDeclares(t *testing.T) {
	f := newObjectsFixture(t)
	st, other := f.station(f.acme), f.station(f.acme)
	item := f.enqueueIn(f.acme, "ping.echo")
	if _, err := f.plan(st, item, 1, "log"); !errors.Is(err, stations.ErrFence) {
		t.Fatalf("an item that is not claimed: %v", err)
	}
	got := f.claim(f.acme, st)
	f.mustPlan(st, item, got.Fence, "log")
	for name, c := range map[string]struct {
		station, item uuid.UUID
		fence         int64
		object        string
		want          error
	}{
		"another fence":             {st, item, got.Fence + 1, "log", stations.ErrFence},
		"another Station":           {other, item, got.Fence, "log", stations.ErrFence},
		"an item that is not there": {st, uuid.New(), got.Fence, "log", stations.ErrFence},
		"an object not declared":    {st, item, got.Fence, "secrets", stations.ErrNotAnObject},
	} {
		if _, err := f.plan(c.station, c.item, c.fence, c.object); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	f.clk.Advance(stations.Defaults().Lease + 1)
	if _, err := f.plan(st, item, got.Fence, "log"); !errors.Is(err, stations.ErrFence) {
		t.Errorf("a lease that has ended: %v", err)
	}
	if _, err := stations.NewObjects(stations.ObjectsConfig{}); !errors.Is(err, stations.ErrConfig) {
		t.Errorf("objects made of nothing: %v", err)
	}
}

// A log grows by parts at the offset it ends at, is bounded by the module's limit, and is ended once.
func TestALogGrowsByPartsWithinItsLimitAndIsEndedOnce(t *testing.T) {
	f := newObjectsFixture(t)
	st, item, got := f.held()
	ctx := f.t.Context()
	plan := f.mustPlan(st, item, got.Fence, "log")
	if _, err := f.objects.Append(ctx, plan, 0, bytes.NewReader([]byte("hello ")), 6, ""); err != nil {
		t.Fatal(err)
	}
	if plan = f.mustPlan(st, item, got.Fence, "log"); plan.Row == nil || !plan.Row.Growing {
		t.Fatalf("the plan after the first part: %+v", plan)
	}
	if _, err := f.objects.Append(ctx, plan, 6, bytes.NewReader([]byte("world")), 5, ""); err != nil {
		t.Fatal(err)
	}
	var offset *blob.OffsetError
	if _, err := f.objects.Append(ctx, plan, 3, bytes.NewReader([]byte("xx")), 2, ""); !errors.As(err, &offset) || offset.Received != 11 {
		t.Errorf("a part at another place: %v", err)
	}
	for name, c := range map[string]struct {
		offset, size int64
	}{"a part past the limit": {11, 60}, "a negative offset": {-1, 1}} {
		if _, err := f.objects.Append(ctx, plan, c.offset, bytes.NewReader(make([]byte, c.size)), c.size, ""); !errors.Is(err, stations.ErrTooBig) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if g, err := f.objects.CommitGrowing(ctx, plan, 11, nil); err != nil || g.Size != 11 {
		t.Fatalf("the end of the log: %+v %v", g, err)
	}
	ended := f.mustPlan(st, item, got.Fence, "log")
	if _, err := f.objects.Append(ctx, ended, 11, bytes.NewReader([]byte("more")), 4, ""); !errors.Is(err, blob.ErrNotGrowing) {
		t.Errorf("a part of a log that was ended: %v", err)
	}
	none := ended
	none.Row = nil
	if _, err := f.objects.CommitGrowing(ctx, none, 0, nil); !errors.Is(err, stations.ErrNoObject) {
		t.Errorf("the end of an object nothing was sent to: %v", err)
	}
}

// What an object of the other form is asked is refused: an object that grows is not started or sent in parts, and one sent whole does not
// take a part at an offset or an end of a growing one.
func TestAnObjectIsWrittenOnlyInTheFormTheKindDeclares(t *testing.T) {
	f := newObjectsFixture(t)
	st, item, got := f.held()
	ctx := f.t.Context()
	growing := f.mustPlan(st, item, got.Fence, "log")
	whole := f.mustPlan(st, item, got.Fence, "artifact")
	for name, err := range map[string]error{
		"a start of an object that grows": func() error { _, e := f.objects.Start(ctx, growing, 10); return e }(),
		"a part of an object that grows":  func() error { _, e := f.objects.UploadPart(ctx, growing, 1, nil, 0, ""); return e }(),
		"a whole end of one that grows":   func() error { _, e := f.objects.CommitWhole(ctx, growing); return e }(),
		"a part at an offset of one sent whole": func() error {
			_, e := f.objects.Append(ctx, whole, 0, nil, 0, "")
			return e
		}(),
		"a growing end of one sent whole": func() error { _, e := f.objects.CommitGrowing(ctx, whole, 0, nil); return e }(),
	} {
		if !errors.Is(err, stations.ErrObjectKind) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// An object sent whole is started once for a fence, sent in parts, and ended once; the start sent again answers the same, and a size
// past the limit is refused.
func TestAnObjectSentWholeIsStartedOnceAndEndedOnce(t *testing.T) {
	f := newObjectsFixture(t)
	st, item, got := f.held()
	ctx := f.t.Context()
	plan := f.mustPlan(st, item, got.Fence, "artifact")
	if _, err := f.objects.Start(ctx, plan, 65); !errors.Is(err, stations.ErrTooBig) {
		t.Errorf("a size past the limit: %v", err)
	}
	if _, err := f.objects.UploadPart(ctx, plan, 1, nil, 0, ""); !errors.Is(err, stations.ErrNoObject) {
		t.Errorf("a part before the start: %v", err)
	}
	if _, err := f.objects.CommitWhole(ctx, plan); !errors.Is(err, stations.ErrNoObject) {
		t.Errorf("an end before the start: %v", err)
	}
	first, err := f.objects.Start(ctx, plan, 20)
	if err != nil || first.Parts != 3 {
		t.Fatalf("the start: %+v %v", first, err)
	}
	plan = f.mustPlan(st, item, got.Fence, "artifact")
	if again, serr := f.objects.Start(ctx, plan, 20); serr != nil || again.ID != first.ID {
		t.Errorf("the start sent again: %+v %v, want the same upload", again, serr)
	}
	for n := 1; n <= 3; n++ {
		if _, err = f.objects.UploadPart(ctx, plan, n, bytes.NewReader(make([]byte, 8)), 8, ""); err != nil {
			t.Fatal(err)
		}
	}
	if obj, cerr := f.objects.CommitWhole(ctx, plan); cerr != nil || obj.PlainSize != 20 {
		t.Errorf("the end: %+v %v", obj, cerr)
	}
}

// The module reads what Stations wrote for its items under one fence and no other: the item's own fence when it is not told, a fence it
// names, and nothing of another module's item, another Organization's or one that is not there.
func TestTheModuleReadsWhatWasWrittenUnderTheFenceItAsksFor(t *testing.T) {
	f := newObjectsFixture(t)
	st, item, got := f.held()
	ctx := f.t.Context()
	plan := f.mustPlan(st, item, got.Fence, "log")
	if _, err := f.objects.Append(ctx, plan, 0, bytes.NewReader([]byte("abc")), 3, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.objects.CommitGrowing(ctx, f.mustPlan(st, item, got.Fence, "log"), 3, nil); err != nil {
		t.Fatal(err)
	}
	foreign := f.enqueueOther(t)
	f.must(f.acme, func(ctx context.Context, u *work.Unit) error {
		written, err := f.objects.Units().WrittenIn(ctx, u, item, 0)
		if err != nil || len(written) != 1 || written[0].Name != "log" || !written[0].Growing || written[0].Fence != got.Fence {
			t.Errorf("what the module reads under the item's fence: %+v %v", written, err)
		}
		if written, err = f.objects.Units().WrittenIn(ctx, u, item, got.Fence+1); err != nil || len(written) != 0 {
			t.Errorf("what the module reads under another fence: %+v %v", written, err)
		}
		for name, id := range map[string]uuid.UUID{"an item that is not there": uuid.New(), "an item of another module": foreign} {
			if _, err = f.objects.Units().WrittenIn(ctx, u, id, 0); !errors.Is(err, stations.ErrNotAnObject) {
				t.Errorf("%s: %v", name, err)
			}
			if _, err = f.objects.Units().DiscardOthersIn(ctx, u, id, 0); !errors.Is(err, stations.ErrNotAnObject) {
				t.Errorf("%s, to let go of: %v", name, err)
			}
		}
		return nil
	})
	if err := f.in(f.globex, func(ctx context.Context, u *work.Unit) error {
		_, err := f.objects.Units().WrittenIn(ctx, u, item, 0)
		return err
	}); !errors.Is(err, stations.ErrNotAnObject) {
		t.Errorf("an item of another Organization: %v", err)
	}
}

// What the holder of an item wrote is still read after the item was lost, whose fence has moved on: under the fence it was written.
func TestTheModuleReadsWhatTheHolderOfALostItemWrote(t *testing.T) {
	f := newObjectsFixture(t)
	st, item, got := f.held()
	f.mustStation(f.acme, st, func(ctx context.Context, u *work.Unit) error {
		return f.units().BeginIn(ctx, u, st, item, got.Fence, 0)
	})
	if _, err := f.objects.Append(f.t.Context(), f.mustPlan(st, item, got.Fence, "log"), 0, bytes.NewReader([]byte("abc")), 3, ""); err != nil {
		t.Fatal(err)
	}
	if n := f.drop(st, stations.Dropped{}); n != 1 {
		t.Fatalf("%d items were lost, want one", n)
	}
	if _, err := f.plan(st, item, got.Fence, "log"); !errors.Is(err, stations.ErrFence) {
		t.Fatalf("the holder still writes: %v", err)
	}
	f.must(f.acme, func(ctx context.Context, u *work.Unit) error {
		written, err := f.objects.Units().WrittenIn(ctx, u, item, 0)
		if err != nil || len(written) != 1 || written[0].Name != "log" || written[0].Fence != got.Fence {
			t.Errorf("what the module reads of the lost item: %+v, %v", written, err)
		}
		return nil
	})
}

// The module lets go of the objects of every fence but the one it accepts, as the holder of the item's record: the one that a record
// holds is unlinked, and the one nothing holds changes nothing.
func TestTheModuleLetsGoOfTheOtherFences(t *testing.T) {
	f := newObjectsFixture(t)
	_, item, got := f.held()
	staleID, openID, keptID := uuid.New(), uuid.New(), uuid.New()
	f.insert(stationsRow{item: item, name: "artifact", fence: got.Fence, id: keptID})
	f.insert(stationsRow{item: item, name: "artifact", fence: got.Fence + 5, id: staleID})
	f.insert(stationsRow{item: item, name: "log", fence: got.Fence + 6, id: openID})
	f.blob.Holders[staleID] = blob.Holder{Name: "ping", ID: got.Subject}
	f.blob.Holders[keptID] = f.blob.Holders[staleID]
	f.must(f.acme, func(ctx context.Context, u *work.Unit) error {
		n, err := f.objects.Units().DiscardOthersIn(ctx, u, item, got.Fence)
		if err != nil || n != 2 || len(f.blob.Unlinked) != 1 || f.blob.Unlinked[0] != staleID {
			t.Errorf("what was let go of: %d %v %v", n, f.blob.Unlinked, err)
		}
		return nil
	})
}

// stationsRow is the note of an object under a fence, as the test writes it.
type stationsRow struct {
	item  uuid.UUID
	name  string
	id    uuid.UUID
	fence int64
}

// insert writes the note of an object, through the query that makes one.
func (f *objectsFixture) insert(r stationsRow) {
	f.t.Helper()
	f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := itemdb.New(tx).InsertObject(ctx, itemdb.InsertObjectParams{OrgID: f.acme.Organization().ID(), ID: r.id, ItemID: r.item, Name: r.name, Fence: r.fence, Now: f.clk.Now()})
		return err
	})
}

// enqueueOther queues an item of the other module's kind, which declares writes the unit of ping may not read.
func (f *objectsFixture) enqueueOther(t *testing.T) uuid.UUID {
	t.Helper()
	return f.kernelEnqueue(f.acme, "other.note")
}
