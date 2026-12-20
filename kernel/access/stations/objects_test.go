package stations_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// fakeBlob is the part of the blob service a Station's objects use, with the answers the tests need: growing objects that hold what they were
// given, sessions, and a record of what was unlinked.
type fakeBlob struct {
	mu       sync.Mutex
	growing  map[uuid.UUID]*bytes.Buffer
	sessions map[uuid.UUID]int64
	unlinked []uuid.UUID
	holders  map[uuid.UUID]blob.Holder
	abandon  []uuid.UUID
}

func newFakeBlob() *fakeBlob {
	return &fakeBlob{growing: map[uuid.UUID]*bytes.Buffer{}, sessions: map[uuid.UUID]int64{}, holders: map[uuid.UUID]blob.Holder{}}
}

func (f *fakeBlob) CreateGrowing(_ context.Context, _ tenancy.Scope, p blob.GrowParams) (blob.Growing, blob.Lease, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.New()
	f.growing[id] = &bytes.Buffer{}
	f.holders[id] = p.Holder
	return blob.Growing{ID: id, Kind: p.Kind}, blob.Lease{Token: 1}, nil
}

func (f *fakeBlob) Append(_ context.Context, _ tenancy.Scope, id uuid.UUID, _, offset int64, body io.Reader, size int64, _ string) (blob.Appended, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	buf, ok := f.growing[id]
	if !ok {
		return blob.Appended{}, blob.ErrNotFound
	}
	if offset != int64(buf.Len()) {
		return blob.Appended{}, &blob.OffsetError{Received: int64(buf.Len())}
	}
	if _, err := io.CopyN(buf, body, size); err != nil {
		return blob.Appended{}, err
	}
	return blob.Appended{Received: int64(buf.Len())}, nil
}

func (f *fakeBlob) CommitGrowing(_ context.Context, _ tenancy.Scope, id uuid.UUID, _, size int64, _ []byte) (blob.Growing, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if buf := f.growing[id]; buf == nil || int64(buf.Len()) != size {
		return blob.Growing{}, blob.ErrIncomplete
	}
	return blob.Growing{ID: id, Size: size, Final: true}, nil
}

func (f *fakeBlob) AbandonGrowing(_ context.Context, _ tenancy.Scope, id uuid.UUID, _ int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.abandon = append(f.abandon, id)
	delete(f.growing, id)
	return nil
}

func (f *fakeBlob) CreateSession(_ context.Context, _ tenancy.Scope, p blob.SessionParams) (blob.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.New()
	f.sessions[id] = p.PlainSize
	f.holders[id] = p.Holder
	return blob.Session{ID: id, PartSize: 8, Parts: int((p.PlainSize + 7) / 8)}, nil
}

func (f *fakeBlob) UploadPart(_ context.Context, _ tenancy.Scope, id uuid.UUID, n int, _ io.Reader, size int64, _ string) (blob.PartInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.sessions[id]; !ok {
		return blob.PartInfo{}, blob.ErrNotFound
	}
	return blob.PartInfo{Size: size}, nil
}

func (f *fakeBlob) Commit(_ context.Context, _ tenancy.Scope, id uuid.UUID) (blob.Object, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	size, ok := f.sessions[id]
	if !ok {
		return blob.Object{}, blob.ErrNotFound
	}
	return blob.Object{ID: id, PlainSize: size}, nil
}

func (f *fakeBlob) GetSession(_ context.Context, _ tenancy.Scope, id uuid.UUID) (blob.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	size, ok := f.sessions[id]
	if !ok {
		return blob.Session{}, blob.ErrNotFound
	}
	return blob.Session{ID: id, PartSize: 8, Parts: int((size + 7) / 8)}, nil
}

func (f *fakeBlob) Abort(_ context.Context, _ tenancy.Scope, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sessions, id)
	return nil
}

func (f *fakeBlob) Unlink(_ context.Context, _ tenancy.Tx, _ tenancy.Scope, id uuid.UUID, h blob.Holder) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.holders[id] != h {
		return errors.New("the object is not held by that record")
	}
	f.unlinked = append(f.unlinked, id)
	return nil
}

// objectsFixture is the unit fixture with the objects of Stations over a fake blob service: ping's kind of item writes a log that grows
// and an artifact that is sent whole, each bounded by 64 bytes.
type objectsFixture struct {
	*unitFixture
	objects *stations.Objects
	blob    *fakeBlob
}

func newObjectsFixture(t *testing.T) *objectsFixture {
	t.Helper()
	f := &objectsFixture{unitFixture: newUnitFixture(t), blob: newFakeBlob()}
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

// plan is what the request of a Station finds, in the Organization's transaction.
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
	if _, err := f.plan(st, item, got.Fence, "log"); err != nil {
		t.Fatalf("the held item: %v", err)
	}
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

// A log grows by parts at the offset it ends at, is bounded by the module's limit, is ended once, and what a Station wrote under one fence is
// not what the module reads under another.
func TestALogGrowsByPartsWithinItsLimitAndIsEndedOnce(t *testing.T) {
	f := newObjectsFixture(t)
	st := f.station(f.acme)
	item := f.enqueueIn(f.acme, "ping.echo")
	got := f.claim(f.acme, st)
	ctx := f.t.Context()
	plan, err := f.plan(st, item, got.Fence, "log")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.objects.Append(ctx, plan, 0, bytes.NewReader([]byte("hello ")), 6, ""); err != nil {
		t.Fatal(err)
	}
	if plan, err = f.plan(st, item, got.Fence, "log"); err != nil || plan.Row == nil || !plan.Row.Growing {
		t.Fatalf("the plan after the first part: %+v %v", plan, err)
	}
	if _, err = f.objects.Append(ctx, plan, 6, bytes.NewReader([]byte("world")), 5, ""); err != nil {
		t.Fatal(err)
	}
	var offset *blob.OffsetError
	if _, err = f.objects.Append(ctx, plan, 3, bytes.NewReader([]byte("xx")), 2, ""); !errors.As(err, &offset) || offset.Received != 11 {
		t.Errorf("a part at another place: %v", err)
	}
	if _, err = f.objects.Append(ctx, plan, 11, bytes.NewReader(make([]byte, 60)), 60, ""); !errors.Is(err, stations.ErrTooBig) {
		t.Errorf("a part past the limit: %v", err)
	}
	if _, err = f.objects.Append(ctx, plan, -1, nil, 1, ""); !errors.Is(err, stations.ErrTooBig) {
		t.Errorf("a negative offset: %v", err)
	}
	if _, err = f.objects.Start(ctx, plan, 10); !errors.Is(err, stations.ErrObjectKind) {
		t.Errorf("a start of an object that grows: %v", err)
	}
	if _, err = f.objects.UploadPart(ctx, plan, 1, nil, 0, ""); !errors.Is(err, stations.ErrObjectKind) {
		t.Errorf("a part of an object that grows: %v", err)
	}
	if _, err = f.objects.CommitWhole(ctx, plan); !errors.Is(err, stations.ErrObjectKind) {
		t.Errorf("a whole commit of an object that grows: %v", err)
	}
	if g, cerr := f.objects.CommitGrowing(ctx, plan, 11, nil); cerr != nil || g.Size != 11 {
		t.Fatalf("the end of the log: %+v %v", g, cerr)
	}
	committed, _ := f.plan(st, item, got.Fence, "log")
	if _, err = f.objects.Append(ctx, committed, 11, bytes.NewReader([]byte("more")), 4, ""); !errors.Is(err, blob.ErrNotGrowing) {
		t.Errorf("a part of a log that was ended: %v", err)
	}
	empty, _ := f.plan(st, item, got.Fence, "artifact")
	if _, err = f.objects.CommitGrowing(ctx, empty, 0, nil); !errors.Is(err, stations.ErrObjectKind) {
		t.Errorf("a growing commit of an object sent whole: %v", err)
	}
	other, _ := f.plan(st, item, got.Fence, "log")
	other.Row = nil
	if _, err = f.objects.CommitGrowing(ctx, other, 0, nil); !errors.Is(err, stations.ErrNoObject) {
		t.Errorf("the end of an object nothing was sent to: %v", err)
	}
	f.must(f.acme, func(ctx context.Context, u *work.Unit) error {
		written, werr := f.objects.Units().WrittenIn(ctx, u, item, 0)
		if werr != nil || len(written) != 1 || written[0].Name != "log" || !written[0].Committed || !written[0].Growing || written[0].Fence != got.Fence {
			t.Errorf("what the module reads under the item's fence: %+v %v", written, werr)
		}
		if written, werr = f.objects.Units().WrittenIn(ctx, u, item, got.Fence+1); werr != nil || len(written) != 0 {
			t.Errorf("what the module reads under another fence: %+v %v", written, werr)
		}
		return nil
	})
}

// An object sent whole is started once for a fence, sent in parts, and ended once; the start sent again answers the same, and a size
// past the limit is refused.
func TestAnObjectSentWholeIsStartedOnceAndEndedOnce(t *testing.T) {
	f := newObjectsFixture(t)
	st := f.station(f.acme)
	item := f.enqueueIn(f.acme, "ping.echo")
	got := f.claim(f.acme, st)
	ctx := f.t.Context()
	plan, _ := f.plan(st, item, got.Fence, "artifact")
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
	plan, _ = f.plan(st, item, got.Fence, "artifact")
	again, err := f.objects.Start(ctx, plan, 20)
	if err != nil || again.ID != first.ID {
		t.Errorf("the start sent again: %+v %v, want the same upload", again, err)
	}
	for n := 1; n <= 3; n++ {
		if _, err = f.objects.UploadPart(ctx, plan, n, bytes.NewReader(make([]byte, 8)), 8, ""); err != nil {
			t.Fatal(err)
		}
	}
	if obj, cerr := f.objects.CommitWhole(ctx, plan); cerr != nil || obj.PlainSize != 20 {
		t.Errorf("the end: %+v %v", obj, cerr)
	}
	if _, err = f.objects.Append(ctx, plan, 0, nil, 0, ""); !errors.Is(err, stations.ErrObjectKind) {
		t.Errorf("a part appended to an object sent whole: %v", err)
	}
}

// The module reads the objects of its own items only, and lets go of the committed objects of every fence but the one it accepts, as the
// holder of the item's record; a unit of another module, another Organization or an item that is not there are told the same.
func TestTheModuleReadsItsOwnItemsAndLetsGoOfTheOtherFences(t *testing.T) {
	f := newObjectsFixture(t)
	st := f.station(f.acme)
	item := f.enqueueIn(f.acme, "ping.echo")
	got := f.claim(f.acme, st)
	ctx := f.t.Context()
	// An object under the fence that was committed, one under a fence that was lost, and one under it that was never ended.
	plan, _ := f.plan(st, item, got.Fence, "log")
	if _, err := f.objects.Append(ctx, plan, 0, bytes.NewReader([]byte("abc")), 3, ""); err != nil {
		t.Fatal(err)
	}
	plan, _ = f.plan(st, item, got.Fence, "log")
	if _, err := f.objects.CommitGrowing(ctx, plan, 3, nil); err != nil {
		t.Fatal(err)
	}
	staleID := uuid.New()
	stale := stationsRow{item: item, name: "artifact", fence: got.Fence + 5, id: staleID}
	f.insert(stale)
	f.blob.holders[staleID] = blob.Holder{Name: "ping", ID: got.Subject}
	f.must(f.acme, func(ctx context.Context, u *work.Unit) error {
		n, err := f.objects.Units().DiscardOthersIn(ctx, u, item, got.Fence)
		if err != nil || n != 1 || len(f.blob.unlinked) != 1 || f.blob.unlinked[0] != staleID {
			t.Errorf("what was let go of: %d %v %v", n, f.blob.unlinked, err)
		}
		return nil
	})
	f.must(f.acme, func(ctx context.Context, u *work.Unit) error {
		for name, id := range map[string]uuid.UUID{"an item that is not there": uuid.New(), "an item of another module": f.enqueueOther(t)} {
			if _, err := f.objects.Units().WrittenIn(ctx, u, id, 0); !errors.Is(err, stations.ErrNotAnObject) {
				t.Errorf("%s: %v", name, err)
			}
			if _, err := f.objects.Units().DiscardOthersIn(ctx, u, id, 0); !errors.Is(err, stations.ErrNotAnObject) {
				t.Errorf("%s, to let go of: %v", name, err)
			}
		}
		return nil
	})
	// The same item, asked in the other Organization, is not there.
	if err := f.in(f.globex, func(ctx context.Context, u *work.Unit) error {
		_, err := f.objects.Units().WrittenIn(ctx, u, item, 0)
		return err
	}); !errors.Is(err, stations.ErrNotAnObject) {
		t.Errorf("an item of another Organization: %v", err)
	}
}

// stationsRow is the note of an object under a fence, as the test writes it.
type stationsRow struct {
	item  uuid.UUID
	name  string
	id    uuid.UUID
	fence int64
}

func (f *objectsFixture) insert(r stationsRow) {
	f.t.Helper()
	f.inOrg(f.acme, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO kernel.station_objects (org_id, id, item_id, name, fence, growing, lease_token, created_at, committed_at) VALUES ($1, $2, $3, $4, $5, false, 0, now(), now())",
			f.acme.Organization().ID(), r.id, r.item, r.name, r.fence)
		return err
	})
}

// enqueueOther queues an item of the other module's kind, which declares writes the unit of ping may not read.
func (f *objectsFixture) enqueueOther(t *testing.T) uuid.UUID {
	t.Helper()
	return f.kernelEnqueue(f.acme, "other.note")
}
