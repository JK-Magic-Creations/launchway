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
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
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

// layer is a growing object of the kind of the module "image", with the lease it is written under and what it holds.
type layer struct {
	w     *testWorld
	g     blob.Growing
	lease blob.Lease
	sent  int64
}

func (w *testWorld) startLayer() *layer {
	w.T.Helper()
	g, lease, err := w.Svc.CreateGrowing(w.Ctx(), w.A, blob.GrowParams{Kind: blob.KindImageLayer, Holder: newHolder()})
	if err != nil {
		w.T.Fatal(err)
	}
	return &layer{w: w, g: g, lease: lease}
}

// add appends a part at the end of the object.
func (l *layer) add(part []byte) {
	l.w.T.Helper()
	if _, err := l.w.Svc.Append(l.w.Ctx(), l.w.A, l.g.ID, l.lease.Token, l.sent, bytes.NewReader(part), int64(len(part)), store.SHA256Hex(part)); err != nil {
		l.w.T.Fatal(err)
	}
	l.sent += int64(len(part))
}

// A module decides, in its unit, to read an object of its own kinds, and reads it after the unit: a range of it while it grows.
func TestAModuleReadsAGrowingObjectOfItsOwnKindsAfterItsUnitHasEnded(t *testing.T) {
	w := newWorld(t)
	l := w.startLayer()
	l.add([]byte("the first part of a layer\n"))
	read, err := w.readIn("image", w.A, l.g.ID)
	if err != nil || read.State.Size != l.sent || read.State.Final {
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
}

// A wait for bytes past the end of a growing object is answered when a part comes, and once the object was ended a read of it says so.
func TestAModuleWaitsForTheBytesOfAGrowingObjectAndSeesItEnded(t *testing.T) {
	w := newWorld(t)
	l := w.startLayer()
	l.add([]byte("the first part\n"))
	read, err := w.readIn("image", w.A, l.g.ID)
	if err != nil {
		t.Fatal(err)
	}
	before := l.sent
	done := make(chan blob.Growing, 1)
	go func() {
		got, werr := read.Wait(w.Ctx(), before)
		if werr != nil {
			w.T.Error(werr)
		}
		done <- got
	}()
	if err = wait.For(t.Context(), "let the read begin to wait", 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	l.add([]byte("and another\n"))
	waited, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	select {
	case got := <-done:
		if got.Size != l.sent {
			t.Errorf("the wait ended at %+v", got)
		}
	case <-waited.Done():
		t.Fatal("a wait for bytes was not answered when they came")
	}
	if _, err = w.Svc.CommitGrowing(w.Ctx(), w.A, l.g.ID, l.lease.Token, l.sent, nil); err != nil {
		t.Fatal(err)
	}
	if ended, rerr := w.readIn("image", w.A, l.g.ID); rerr != nil || !ended.State.Final || ended.State.Size != l.sent {
		t.Errorf("the read of an object that was ended: %+v %v", ended.State, rerr)
	}
}

// An object of another module's kind, one of another Organization's and one that is not there are told the same.
func TestAnObjectAModuleDoesNotOwnIsNotFoundToIt(t *testing.T) {
	w := newWorld(t)
	l := w.startLayer()
	l.add([]byte("a layer\n"))
	for name, c := range map[string]struct {
		module string
		scope  tenancy.Scope
		id     uuid.UUID
	}{
		"a module that does not own the kind": {"other", w.A, l.g.ID},
		"another Organization":                {"image", w.B, l.g.ID},
		"an object that is not there":         {"image", w.A, uuid.New()},
	} {
		if _, err := w.readIn(c.module, c.scope, c.id); !errors.Is(err, blob.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
