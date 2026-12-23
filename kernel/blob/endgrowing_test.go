package blob_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// startOf starts a growing object of the module "image", held by a record of it.
func (w *testWorld) startOf(record uuid.UUID) *grower {
	w.T.Helper()
	g, lease, err := w.Svc.CreateGrowing(w.Ctx(), w.A, blob.GrowParams{Kind: blob.KindImageLayer, Holder: blob.Holder{Name: "image", ID: record}})
	if err != nil {
		w.T.Fatal(err)
	}
	return &grower{w: w, scope: w.A, g: g, lease: lease}
}

// endIn ends an object in a unit of the module, for one of its records.
func (w *testWorld) endIn(module string, scope tenancy.Scope, id, record uuid.UUID) (g blob.Growing, err error) {
	units, rec := w.readerUnits(module), recordtest.Memory()
	if err = rec.Registry().Declare(module, entry.Spec{Kind: entry.Kind(module + ".log_ended"), Explain: "A log was ended."}); err != nil {
		return g, err
	}
	units.Recorder = rec
	err = units.Do(w.Ctx(), scope, false, func(ctx context.Context, u *work.Unit) (uerr error) {
		g, uerr = w.Svc.Units().EndIn(ctx, u, id, blob.Holder{Name: module, ID: record})
		if uerr != nil {
			return uerr
		}
		return u.Record(ctx, entry.Entry{Kind: entry.Kind(module + ".log_ended"), Target: entry.Ref{Kind: module + ".record", ID: record}})
	})
	return g, err
}

// An object whose writer is gone is ended at what is durable: a part that broke off is not in it, the writer that comes back can neither add to it
// nor end it, and to end it again changes nothing. It is made an ordinary object like any other.
func TestAnObjectIsEndedWithoutItsWriter(t *testing.T) {
	w := composeWorld(t, nil)
	record := uuid.New()
	gr := w.startOf(record)
	gr.add([]byte("what came, and half a li"))
	w.Faulty.FailAt("Put", 1)
	if _, err := gr.appendAt(gr.lease.Token, int64(len(gr.sent)), []byte("ne\n")); err == nil {
		t.Fatal("the store did not refuse the part")
	}
	w.Faulty.FailAt("Put", 0)
	size := int64(len(gr.sent))
	for range 2 {
		if g, err := w.endIn("image", w.A, gr.g.ID, record); err != nil || !g.Final || g.Size != size {
			t.Fatalf("the end: %+v, %v", g, err)
		}
	}
	if n := w.Ledger.Count(t, blob.KindGrowingCommitted, w.A); n != 1 {
		t.Errorf("%d entries of the end, want one", n)
	}
	if _, err := gr.appendAt(gr.lease.Token, size, []byte("ne\n")); !errors.Is(err, blob.ErrNotGrowing) && !errors.Is(err, blob.ErrFenced) {
		t.Errorf("a part that comes late: %v", err)
	}
	if _, err := w.Svc.CommitGrowing(w.Ctx(), w.A, gr.g.ID, gr.lease.Token, size, nil); !errors.Is(err, blob.ErrNotGrowing) {
		t.Errorf("the writer's own end that comes late: %v", err)
	}
	sameContent(t, gr, "after the end")
	w.Run(w.A, blob.JobCompose, gr.g.ID)
	if g, err := w.endIn("image", w.A, gr.g.ID, record); err != nil || g.State != blob.GrowingComposed || g.Size != size {
		t.Errorf("the end of an object that was made: %+v, %v", g, err)
	}
	sameContent(t, gr, "after the object was made")
}

// An object nothing was written to is ended as an empty one, and is there to be read.
func TestAnEmptyObjectIsEndedAsEmpty(t *testing.T) {
	w := composeWorld(t, nil)
	record := uuid.New()
	gr := w.startOf(record)
	if g, err := w.endIn("image", w.A, gr.g.ID, record); err != nil || !g.Final || g.Size != 0 {
		t.Fatalf("the end: %+v, %v", g, err)
	}
	sameContent(t, gr, "after the end")
	w.Run(w.A, blob.JobCompose, gr.g.ID)
	sameContent(t, gr, "after the object was made")
}

// Only the record that holds an object ends it: another record, module or Organization is told that it is not there, and it grows on.
func TestAnObjectIsEndedOnlyForTheRecordThatHoldsIt(t *testing.T) {
	w := composeWorld(t, nil)
	record := uuid.New()
	gr := w.startOf(record)
	gr.add([]byte("a part\n"))
	for name, c := range map[string]struct {
		module string
		scope  tenancy.Scope
		id     uuid.UUID
		record uuid.UUID
	}{
		"another record":       {"image", w.A, gr.g.ID, uuid.New()},
		"another module":       {"notes", w.A, gr.g.ID, record},
		"another Organization": {"image", w.B, gr.g.ID, record},
		"none":                 {"image", w.A, uuid.New(), record},
	} {
		if _, err := w.endIn(c.module, c.scope, c.id, c.record); !errors.Is(err, blob.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	gr.add([]byte("and another\n"))
}

// A last part and the end that come together leave the part whole in the object or not in it at all, and the writer hears which.
func TestTheLastPartAndTheEndDoNotMix(t *testing.T) {
	w := composeWorld(t, nil)
	for range 12 {
		record := uuid.New()
		gr := w.startOf(record)
		gr.add([]byte("first\n"))
		var wg sync.WaitGroup
		var late, ended error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, late = gr.appendAt(gr.lease.Token, int64(len(gr.sent)), []byte("last\n"))
		}()
		go func() { defer wg.Done(); _, ended = w.endIn("image", w.A, gr.g.ID, record) }()
		wg.Wait()
		if ended != nil {
			t.Fatal(ended)
		}
		if late == nil {
			gr.sent = append(gr.sent, "last\n"...)
		} else if !errors.Is(late, blob.ErrNotGrowing) && !errors.Is(late, blob.ErrFenced) {
			t.Fatalf("the late part: %v", late)
		}
		sameContent(t, gr, "after both")
	}
}
