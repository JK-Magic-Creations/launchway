package blob_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// composeWorld is a world whose filesystem store can be told to fail, with parts of the ordinary object of 256 KiB.
func composeWorld(t *testing.T, cfg func(*blob.Config)) *testWorld {
	t.Helper()
	w := buildWorld(t, worldOptions{Faulty: true, Config: cfg})
	w.PlaceAll(w.A, FSStore)
	return w
}

// grown is a committed growing object of about three parts of the ordinary object, written in parts of 60 KB.
func grown(w *testWorld) *grower {
	w.T.Helper()
	gr := w.startGrowing(w.A)
	for _, part := range parts(content(3*4*MinPart-1000), 60_000) {
		gr.add(part)
	}
	gr.commit()
	return gr
}

// sameContent checks a reader of the object sees all of it, from wherever it comes.
func sameContent(t *testing.T, gr *grower, when string) {
	t.Helper()
	got, _, err := gr.read(0, -1)
	if err != nil || !bytes.Equal(got, gr.sent) {
		t.Errorf("%s: a reader saw %d bytes (%v), not the %d of the object", when, len(got), err, len(gr.sent))
	}
}

func TestTheMakingOfTheObjectResumesAfterACrashAtAnyPointAndAReaderAlwaysSeesTheObject(t *testing.T) {
	points := []struct {
		method string
		at     int
	}{
		{"Open", 1}, {"Open", 5}, {"CreateUpload", 1}, {"UploadPart", 1}, {"UploadPart", 2}, {"UploadPart", 3},
		{"CompleteUpload", 1}, {"Stat", 1},
	}
	w := composeWorld(t, nil)
	for _, p := range points {
		gr := grown(w)
		w.Faulty.FailAt(p.method, p.at)
		if err := w.RunErr(w.A, blob.JobCompose, gr.g.ID); err == nil {
			t.Fatalf("a crash at %s #%d: the making of the object did not stop", p.method, p.at)
		}
		w.Faulty.FailAt(p.method, 0)
		sameContent(t, gr, "after a crash at "+p.method)
		sent := w.Faulty.Calls("UploadPart")
		w.Run(w.A, blob.JobCompose, gr.g.ID)
		resent := w.Faulty.Calls("UploadPart") - sent
		if p.method == "UploadPart" && resent != 3-(p.at-1) {
			t.Errorf("after a crash at part %d the resumed run sent %d parts, want only the %d the store did not hold", p.at, resent, 3-(p.at-1))
		}
		o, err := w.Svc.Get(w.Ctx(), w.A, gr.g.ID)
		if err != nil || o.PlainSize != int64(len(gr.sent)) {
			t.Fatalf("after a crash at %s #%d and a second run: %+v, %v", p.method, p.at, o, err)
		}
		sameContent(t, gr, "after the object was made")
		w.Run(w.A, blob.JobCompose, gr.g.ID) // a third run finds nothing to do
	}
}

func TestTheMakingOfTheObjectHoldsOnePartInMemoryWhateverItsSize(t *testing.T) {
	part := int64(4 * MinPart)
	// The budget of buffers is one part of the ordinary object and one sealed part: what making it needs, whatever its size.
	budget := 2*part + blob.HeaderSize + (part/blob.ChunkSize+1)*blob.TagSize
	w := composeWorld(t, func(c *blob.Config) {
		c.MaxHostedPartSize, c.MaxPartSize, c.MaxBufferedBytes = part, part, budget
		c.Grow.MaxSegmentSize = MinPart
	})
	gr := w.startGrowing(w.A)
	for _, p := range parts(content(int(40*part)+17), MinPart-3) {
		gr.add(p)
	}
	gr.commit()
	w.Run(w.A, blob.JobCompose, gr.g.ID)
	o, err := w.Svc.Get(w.Ctx(), w.A, gr.g.ID)
	if err != nil || o.PlainSize != int64(len(gr.sent)) || o.Parts < 40 {
		t.Fatalf("an object of %d bytes made within a budget of %d: %+v, %v", len(gr.sent), budget, o, err)
	}
	sameContent(t, gr, "the object made within the budget")
}

func TestThePartsGoAfterTheGraceAndNotBefore(t *testing.T) {
	w := composeWorld(t, nil)
	gr := grown(w)
	w.Run(w.A, blob.JobCompose, gr.g.ID)
	keys := segmentKeys(t, w, gr)
	w.Run(w.A, blob.JobRemoveGrowing, gr.g.ID)
	if got := segmentKeys(t, w, gr); len(got) != len(keys) {
		t.Fatalf("the parts were removed before the grace: %d of %d left", len(got), len(keys))
	}
	w.Clock.Advance(blob.DefaultComposeGrace + time.Second)
	w.Run(w.A, blob.JobRemoveGrowing, gr.g.ID)
	if got := segmentKeys(t, w, gr); len(got) != 0 {
		t.Errorf("after the grace %d parts are left", len(got))
	}
	for _, k := range keys {
		if _, err := w.FS.Stat(w.Ctx(), k); err == nil {
			t.Errorf("the bytes of a part are still at the store")
		}
	}
	sameContent(t, gr, "after the parts went")
	if _, err := w.Svc.GrowingState(w.Ctx(), w.A, gr.g.ID); err != nil {
		t.Errorf("the state of an object whose parts went: %v", err)
	}
}

func TestACommittedObjectWhoseJobWasLostIsMadeByTheSweep(t *testing.T) {
	w := composeWorld(t, nil)
	gr := grown(w)
	w.Clock.Advance(blob.DefaultSweepInterval + time.Minute)
	w.Run(w.A, blob.JobSweep, uuid.Nil)
	if o, err := w.Svc.Get(w.Ctx(), w.A, gr.g.ID); err != nil || o.PlainSize != int64(len(gr.sent)) {
		t.Errorf("the sweep after a lost job: %+v, %v", o, err)
	}
}

func TestTheReconciliationLeavesThePartsOfAGrowingObject(t *testing.T) {
	w := composeWorld(t, nil)
	gr := w.startGrowing(w.A)
	gr.add(content(100))
	gr.add(content(200))
	w.Clock.Advance(blob.DefaultReconcileMinAge + time.Hour)
	w.Run(w.A, blob.JobReconcile, uuid.Nil)
	sameContent(t, gr, "after a reconciliation")
	if errors.Is(w.RunErr(w.A, blob.JobReconcile, uuid.Nil), blob.ErrIntegrity) {
		t.Errorf("a second reconciliation failed")
	}
}

func TestTheGrowingObjectsOfAnOrganizationGoWithItAndTheirBytesFirst(t *testing.T) {
	// The faulty store cannot list: the bytes are found by the rows that name them, not by a walk of the Organization's prefix.
	w := buildWorld(t, worldOptions{Faulty: true})
	scope := w.NewOrg("growing-goes")
	w.PlaceAll(scope, FSStore)
	open := w.startGrowing(scope)
	open.add(content(100))
	open.add(content(200))
	done := w.startGrowing(scope)
	done.add(content(300))
	done.commit()
	if countFiles(t, w.FSDir) != 3 {
		t.Fatalf("the parts are not at the store to be erased: %d files", countFiles(t, w.FSDir))
	}
	sweepAll(t, w, scope) // no file is left
}

func TestOneOrganizationCannotReachAGrowingObjectOfAnother(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	gr := w.startGrowing(w.A)
	gr.add(content(100))
	w.Clock.Advance(blob.DefaultLeaseTTL + time.Second)
	b := &grower{w: w, scope: w.B, g: gr.g, lease: gr.lease}
	if _, err := b.appendAt(gr.lease.Token, 100, content(10)); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("Append: %v", err)
	}
	if _, _, err := w.Svc.TakeLease(ctx, w.B, gr.g.ID); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("TakeLease: %v", err)
	}
	if _, err := w.Svc.CommitGrowing(ctx, w.B, gr.g.ID, gr.lease.Token, 100, nil); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("CommitGrowing: %v", err)
	}
	if err := w.Svc.AbandonGrowing(ctx, w.B, gr.g.ID, gr.lease.Token); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("AbandonGrowing: %v", err)
	}
	if _, _, err := b.read(0, -1); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("OpenGrowing: %v", err)
	}
	if _, err := w.Svc.GrowingState(ctx, w.B, gr.g.ID); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("GrowingState: %v", err)
	}
	if _, err := w.Svc.Wait(ctx, w.B, gr.g.ID, 0); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("Wait: %v", err)
	}
	// A did none of it to itself by accident.
	gr.add(content(10))
	sameContent(t, gr, "after B tried")
}

func TestAGrowingObjectIsRecordedAtEachChangeOfStateAndNotAtEachAppend(t *testing.T) {
	w := composeWorld(t, nil)
	ctx := w.Ctx()
	gr := w.startGrowing(w.A)
	gr.add(content(10))
	before := len(w.Ledger.Kinds(t, w.A))
	for range 20 {
		gr.add(content(10))
	}
	if n := len(w.Ledger.Kinds(t, w.A)) - before; n != 0 {
		t.Errorf("20 appends made %d entries in the ledger", n)
	}
	w.Clock.Advance(blob.DefaultLeaseTTL + time.Second)
	lease, _, err := w.Svc.TakeLease(ctx, w.A, gr.g.ID)
	if err != nil {
		t.Fatal(err)
	}
	gr.lease = lease
	gr.commit()
	w.Run(w.A, blob.JobCompose, gr.g.ID)
	w.Clock.Advance(blob.DefaultComposeGrace + time.Second)
	w.Run(w.A, blob.JobRemoveGrowing, gr.g.ID)
	other := w.startGrowing(w.A)
	if err = w.Svc.AbandonGrowing(ctx, w.A, other.g.ID, other.lease.Token); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []entry.Kind{blob.KindGrowingStarted, blob.KindGrowingLeaseTaken, blob.KindGrowingCommitted, blob.KindGrowingComposed,
		blob.KindObjectCommitted, blob.KindGrowingRemoved, blob.KindGrowingAbandoned} {
		if w.Ledger.Count(t, kind, w.A) == 0 {
			t.Errorf("no entry of %s", kind)
		}
	}
}
