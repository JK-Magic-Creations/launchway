package blob_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
)

// faults are the ways a store can fail to serve bytes it holds. None of them says anything about the content.
var faults = []struct {
	name  string
	fault func(f *faultyStore)
}{
	{"one read refused", func(f *faultyStore) { f.Fail("Open", 1) }},
	{"bytes missing for one read", func(f *faultyStore) { f.Err = store.ErrNotFound; f.Fail("Open", 1) }},
	{"one read cut off", func(f *faultyStore) { f.Cut(1) }},
	{"a store that is not mounted", func(f *faultyStore) { f.Err = store.ErrNotFound; f.Fail("Open", 100); f.Fail("Stat", 100) }},
}

// restore ends a fault that lasts.
func restore(f *faultyStore) {
	f.Err = store.ErrTemporary
	f.Fail("Open", 0)
	f.Fail("Stat", 0)
}

func notQuarantined(t *testing.T, w *testWorld, gr *grower, before int) {
	t.Helper()
	state, err := w.Svc.GrowingState(w.Ctx(), w.A, gr.g.ID)
	if errors.Is(err, blob.ErrQuarantined) || w.Ledger.Count(t, blob.KindObjectQuarantined, w.A) != before {
		t.Fatalf("a fault of the store set sound content apart: %+v, %v", state, err)
	}
}

func TestAFailedReadAtTheStoreDoesNotQuarantineAGrowingObject(t *testing.T) {
	for _, c := range faults {
		for _, job := range []string{blob.JobCompose, blob.JobSweep} {
			t.Run(c.name+", "+job, func(t *testing.T) {
				w := composeWorld(t, nil)
				gr := grown(w)
				grown(w) // another object, so that there is something to see the store by
				w.Clock.Advance(blob.DefaultSweepInterval + time.Minute)
				before := w.Ledger.Count(t, blob.KindObjectQuarantined, w.A)
				c.fault(w.Faulty)
				id := gr.g.ID
				if job == blob.JobSweep {
					id = uuid.Nil
				}
				err := w.RunErr(w.A, job, id)
				if job == blob.JobCompose && err == nil {
					t.Error("the job that met the fault succeeded, so it is not tried again")
				}
				notQuarantined(t, w, gr, before)
				restore(w.Faulty)
				w.Run(w.A, blob.JobCompose, gr.g.ID)
				sameContent(t, gr, "after the store came back")
				if _, err := w.Svc.Get(w.Ctx(), w.A, gr.g.ID); err != nil {
					t.Errorf("the object was not made: %v", err)
				}
			})
		}
	}
}

func TestAPartTheStoreLostQuarantinesTheGrowingObject(t *testing.T) {
	w := composeWorld(t, nil)
	gr := grown(w)
	if err := w.FS.Delete(w.Ctx(), segmentKeys(t, w, gr)[1]); err != nil {
		t.Fatal(err)
	}
	w.Run(w.A, blob.JobCompose, gr.g.ID)
	if _, err := w.Svc.GrowingState(w.Ctx(), w.A, gr.g.ID); !errors.Is(err, blob.ErrQuarantined) {
		t.Errorf("an object with a part its store no longer holds: %v, want ErrQuarantined", err)
	}
}

func TestAQuarantinedGrowingObjectIsPutBackWhenItReadsRightAgain(t *testing.T) {
	w := composeWorld(t, nil)
	gr := grown(w)
	key := segmentKeys(t, w, gr)[1]
	sound := readKey(t, w, key)
	put := func(data []byte) {
		t.Helper()
		if err := w.FS.Delete(w.Ctx(), key); err != nil {
			t.Fatal(err)
		}
		if err := w.FS.Put(w.Ctx(), key, bytesReader(data), int64(len(data)), store.SHA256Hex(data)); err != nil {
			t.Fatal(err)
		}
	}
	put(content(100))
	w.Run(w.A, blob.JobCompose, gr.g.ID)
	w.Run(w.A, blob.JobRelease, gr.g.ID)
	if _, err := w.Svc.GrowingState(w.Ctx(), w.A, gr.g.ID); !errors.Is(err, blob.ErrQuarantined) {
		t.Fatalf("a damaged object after it was read again: %v, want ErrQuarantined", err)
	}
	put(sound)
	w.Run(w.A, blob.JobRelease, gr.g.ID)
	w.Run(w.A, blob.JobCompose, gr.g.ID)
	sameContent(t, gr, "after it was put back")
	if _, err := w.Svc.Get(w.Ctx(), w.A, gr.g.ID); err != nil {
		t.Errorf("the object was not made after all: %v", err)
	}
	if w.Ledger.Count(t, blob.KindObjectReleased, w.A) != 1 {
		t.Error("putting it back is not an entry of the ledger")
	}
}

func TestAFailedReadAtTheStoreDoesNotQuarantineAnObjectUnderVerification(t *testing.T) {
	for _, c := range faults {
		t.Run(c.name, func(t *testing.T) {
			w := policyWorld(t)
			w.PlaceAll(w.A, FSStore)
			data := content(300_000)
			uploadAsserting(t, w, w.A, blob.KindSource, content(300_000), digestOf(content(300_000)), "other")
			o := uploadAsserting(t, w, w.A, blob.KindSource, data, digestOf(data), "proj")
			c.fault(w.Faulty)
			// The job meets the fault, on this object or the other; neither is set apart.
			if err := w.RunErr(w.A, blob.JobVerify, uuid.Nil); err == nil {
				t.Error("the job that met the fault succeeded, so it is not tried again")
			}
			if got := rowOf(t, w.A, o.ID); got.ContentCheck == "mismatch" {
				t.Fatalf("a fault of the store set sound content apart: %q", got.ContentCheck)
			}
			restore(w.Faulty)
			w.Run(w.A, blob.JobVerify, uuid.Nil)
			if got := rowOf(t, w.A, o.ID); got.ContentCheck != "verified" {
				t.Errorf("after the store came back the object is %q", got.ContentCheck)
			}
		})
	}
}

func TestAQuarantinedObjectIsPutBackOnlyWhenItIsWhatWasDeclared(t *testing.T) {
	w := policyWorld(t)
	w.PlaceAll(w.A, FSStore)
	good := content(300_000)
	wrong := uploadAsserting(t, w, w.A, blob.KindSource, content(310_000), digestOf(good), "proj")
	right := uploadAsserting(t, w, w.A, blob.KindSource, good, digestOf(good), "proj")
	key := rowOf(t, w.A, right.ID).StoreKey
	sound := readKey(t, w, key)
	put := func(data []byte) {
		t.Helper()
		if err := w.FS.Delete(w.Ctx(), key); err != nil {
			t.Fatal(err)
		}
		if err := w.FS.Put(w.Ctx(), key, bytesReader(data), int64(len(data)), store.SHA256Hex(data)); err != nil {
			t.Fatal(err)
		}
	}
	put(content(100))
	w.Run(w.A, blob.JobVerify, uuid.Nil)
	put(sound)
	for _, id := range []uuid.UUID{right.ID, wrong.ID} {
		if got := rowOf(t, w.A, id).ContentCheck; got != "mismatch" {
			t.Fatalf("before the second reading the object is %q", got)
		}
		w.Run(w.A, blob.JobRelease, id)
	}
	if got := rowOf(t, w.A, right.ID); got.ContentCheck != "verified" || got.QuarantinedAt != nil {
		t.Errorf("the sound object after the second reading: %q, %v", got.ContentCheck, got.QuarantinedAt)
	}
	if got := rowOf(t, w.A, wrong.ID).ContentCheck; got != "mismatch" {
		t.Errorf("content that is not what was declared was put back: %q", got)
	}
}

// smallCommitted makes n committed growing objects of one short part each.
func smallCommitted(w *testWorld, n int) {
	for range n {
		gr := w.startGrowing(w.A)
		gr.add([]byte("a line"))
		gr.commit()
	}
}

func TestAStoreThatFailsEndsAPassAndTheObjectsBehindAreStillReached(t *testing.T) {
	w := composeWorld(t, nil)
	smallCommitted(w, 5)
	w.Clock.Advance(blob.DefaultSweepInterval + time.Minute)
	w.Faulty.Fail("Open", 1000)
	before := w.Faulty.Calls("Open")
	w.Run(w.A, blob.JobSweep, uuid.Nil)
	if got := w.Faulty.Calls("Open") - before; got != 3 {
		t.Fatalf("a pass over a store that fails asked it for %d objects, want 3", got)
	}
	w.Run(w.A, blob.JobSweep, uuid.Nil)
	if got := w.Faulty.Calls("Open") - before; got != 5 {
		t.Errorf("after two passes the store was asked %d times, want 5: the two behind were not reached", got)
	}
}

func TestAFullPassThatGotNowhereDoesNotAskForAnotherAtOnce(t *testing.T) {
	w := composeWorld(t, nil)
	smallCommitted(w, 100)
	w.Clock.Advance(blob.DefaultSweepInterval + time.Minute)
	w.Faulty.Fail("Open", 1000)
	more, err := w.Svc.GrowSweep(actortest.Job(t.Context(), blob.JobSweep, uuid.New()), w.A)
	if err != nil || more {
		t.Errorf("a pass that made nothing: another at once = %v (%v)", more, err)
	}
}

// What one object of a sweep fails on keeps nothing else of the sweep from being done.
func TestAFailedVerificationDoesNotEndTheSweep(t *testing.T) {
	w := policyWorld(t)
	w.PlaceAll(w.A, FSStore)
	one, two := content(300_000), content(310_000)
	first := uploadAsserting(t, w, w.A, blob.KindSource, one, digestOf(one), "proj")
	second := uploadAsserting(t, w, w.A, blob.KindSource, two, digestOf(two), "proj")
	gr := grown(w)
	w.Clock.Advance(blob.DefaultSweepInterval + time.Minute)
	w.Faulty.Fail("Open", 1)
	if err := w.RunErr(w.A, blob.JobSweep, uuid.Nil); err == nil {
		t.Error("the sweep that met the fault succeeded, so it is not tried again")
	}
	verified := 0
	for _, o := range []blob.Object{first, second} {
		if rowOf(t, w.A, o.ID).ContentCheck == "verified" {
			verified++
		}
	}
	if verified != 1 {
		t.Errorf("%d of two objects were verified, want the one the store served", verified)
	}
	if _, err := w.Svc.Get(w.Ctx(), w.A, gr.g.ID); err != nil {
		t.Errorf("the growing object was not made: %v", err)
	}
}
