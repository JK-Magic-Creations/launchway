package projects_test

import (
	"context"
	"errors"
	"runtime"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

type change func(ctx context.Context, tx tenancy.Tx) error

// overlapped runs first in a transaction that stays open until second, in another, waits for it or is done, and returns how each
// ended.
func (w *world) overlapped(first, second change) (error, error) {
	w.t.Helper()
	made, release, one, two := make(chan struct{}), make(chan struct{}), make(chan error, 1), make(chan error, 1)
	go func() {
		one <- w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
			err := first(ctx, tx)
			close(made)
			<-release
			return err
		})
	}()
	<-made
	watch := testlib.Watch(w.t, w.cell.appURL)
	go func() { two <- w.in(w.a, second) }()
	for len(two) == 0 && !watch.LockWaiting(w.t.Context()) { // each look is a round trip to the database
		runtime.Gosched()
	}
	close(release)
	return <-one, <-two
}

func (w *world) setting(value string) change {
	return func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.SetVariable(ctx, tx, w.a, projects.Variable{Name: "region", Type: "string", Value: value})
		return err
	}
}

func (w *world) locking(locked bool) change {
	return func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.LockVariable(ctx, tx, w.a, "region", "", locked)
		return err
	}
}

func (w *world) region() projects.Variable {
	w.t.Helper()
	var rows []projects.Variable
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) (err error) {
		rows, err = w.svc.Variables(ctx, tx, w.a, uuid.Nil, "region")
		return err
	})
	if len(rows) != 1 {
		w.t.Fatalf("%d rows", len(rows))
	}
	return rows[0]
}

// A save beside a lock undoes neither: the value is the one saved and the lock stays, whichever came first.
func TestASaveBesideALockKeepsBoth(t *testing.T) {
	for _, order := range []string{"save first", "lock first"} {
		t.Run(order, func(t *testing.T) {
			w := newWorld(t)
			w.must(w.a, w.setting("eu"))
			first, second := w.setting("us"), w.locking(true)
			if order == "lock first" {
				first, second = second, first
			}
			if err := errors.Join(w.overlapped(first, second)); err != nil {
				t.Fatal(err)
			}
			if got := w.region(); got.Value != "us" || !got.Locked || got.Version != 3 {
				t.Errorf("value %q, locked %v, version %d; want us, locked, 3", got.Value, got.Locked, got.Version)
			}
		})
	}
}

// A Project's value set beside the Organization's lock is refused when the lock came first.
func TestAProjectSetsNothingBesideALockThatCameFirst(t *testing.T) {
	w := newWorld(t)
	w.must(w.a, w.setting("eu"))
	project := w.create(w.a, uuid.Nil, "pay")
	locked, err := w.overlapped(w.locking(true), func(ctx context.Context, tx tenancy.Tx) error {
		_, serr := w.svc.SetVariable(ctx, tx, w.a, projects.Variable{Project: project.ID, Name: "region", Type: "string", Value: "us"})
		return serr
	})
	if locked != nil || !errors.Is(err, projects.ErrVariableLocked) {
		t.Errorf("a Project's value beside a lock: %v", err)
	}
}

// A locked value is not deleted by a delete that came beside the lock.
func TestADeleteBesideALockDoesNotRemoveALockedValue(t *testing.T) {
	w := newWorld(t)
	w.must(w.a, w.setting("eu"))
	locked, err := w.overlapped(w.locking(true), func(ctx context.Context, tx tenancy.Tx) error {
		return w.svc.DeleteVariable(ctx, tx, w.a, uuid.Nil, "region", "")
	})
	if locked != nil || !errors.Is(err, projects.ErrVariableLocked) {
		t.Errorf("a delete beside a lock: %v", err)
	}
	if got := w.region(); !got.Locked {
		t.Error("the value is not locked")
	}
}

// Of two first values set at once, the second replaces the first, as it would a moment later.
func TestTwoFirstSetsAtOnceBothSucceed(t *testing.T) {
	w := newWorld(t)
	if err := errors.Join(w.overlapped(w.setting("eu"), w.setting("us"))); err != nil {
		t.Fatal(err)
	}
	if got := w.region(); got.Value != "us" || got.Version != 2 {
		t.Errorf("value %q, version %d; want us, 2", got.Value, got.Version)
	}
}
