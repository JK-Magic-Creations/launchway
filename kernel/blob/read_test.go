package blob_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// readerUnits are units of the module of the name given. The world's kind "image-layer" is one of the module "image": a module's kinds are
// the ones named for it.
func (w *testWorld) readerUnits(module string) worktest.Units {
	return worktest.Units{Module: module, Recorder: recordtest.Memory(), Checker: wall.Checker(w.T, w.Cell)}
}

// readIn decides a read in a unit of the module, for the Organization of scope.
func (w *testWorld) readIn(module string, scope tenancy.Scope, id uuid.UUID) (blob.Read, error) {
	var read blob.Read
	err := w.readerUnits(module).Do(w.Ctx(), scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		read, err = w.Svc.Units().ReadIn(ctx, u, id)
		return err
	})
	return read, err
}

// A module decides, in its unit, to read an object of its own kinds, and reads it after the unit: the object while it grows and once it was
// ended, with a wait for bytes past a place that is answered when they come. An object of another module's kind, one of another
// Organization and one that is not there are told the same.
func TestAModuleReadsAnObjectOfItsOwnKindsAfterItsUnitHasEnded(t *testing.T) {
	w := newWorld(t)
	g, lease, err := w.Svc.CreateGrowing(w.Ctx(), w.A, blob.GrowParams{Kind: blob.KindImageLayer, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	part := []byte("the first part of a layer\n")
	if _, err = w.Svc.Append(w.Ctx(), w.A, g.ID, lease.Token, 0, bytes.NewReader(part), int64(len(part)), store.SHA256Hex(part)); err != nil {
		t.Fatal(err)
	}
	read, err := w.readIn("image", w.A, g.ID)
	if err != nil || read.State.Size != int64(len(part)) || read.State.Final {
		t.Fatalf("the read of a growing object: %+v %v", read.State, err)
	}
	rc, _, err := read.Open(w.Ctx(), 4, 5)
	if err != nil {
		t.Fatal(err)
	}
	if got, rerr := io.ReadAll(rc); rerr != nil || string(got) != "first" {
		t.Errorf("a range of it: %q %v", got, rerr)
	}
	if err = rc.Close(); err != nil {
		t.Fatal(err)
	}
	// A wait for bytes past the end is answered when a part comes.
	more := []byte("and another\n")
	done := make(chan blob.Growing, 1)
	go func() {
		got, _ := read.Wait(w.Ctx(), int64(len(part)))
		done <- got
	}()
	time.Sleep(100 * time.Millisecond)
	if _, err = w.Svc.Append(w.Ctx(), w.A, g.ID, lease.Token, int64(len(part)), bytes.NewReader(more), int64(len(more)), store.SHA256Hex(more)); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if got.Size != int64(len(part)+len(more)) {
			t.Errorf("the wait ended at %+v", got)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("a wait for bytes was not answered when they came")
	}
	if _, err = w.Svc.CommitGrowing(w.Ctx(), w.A, g.ID, lease.Token, int64(len(part)+len(more)), nil); err != nil {
		t.Fatal(err)
	}
	if ended, rerr := w.readIn("image", w.A, g.ID); rerr != nil || !ended.State.Final || ended.State.Size != int64(len(part)+len(more)) {
		t.Errorf("the read of an object that was ended: %+v %v", ended.State, rerr)
	}
	for name, c := range map[string]struct {
		module string
		scope  tenancy.Scope
		id     uuid.UUID
	}{
		"a module that does not own the kind": {"other", w.A, g.ID},
		"another Organization":                {"image", w.B, g.ID},
		"an object that is not there":         {"image", w.A, uuid.New()},
	} {
		if _, rerr := w.readIn(c.module, c.scope, c.id); !errors.Is(rerr, blob.ErrNotFound) {
			t.Errorf("%s: %v", name, rerr)
		}
	}
}
