package worktest_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The helper makes units as the kernel does: in the system's name when no one acts, in the person's when one does, with a fake
// clock unless given one, and checked at the end, with the memory recorder or the ledger itself.
func TestUnitsAreMadeAndCheckedAsTheKernelDoes(t *testing.T) {
	cell := wall.NewCell(t, wall.SourceOf(example.Name, example.Migrations()))
	scope := wall.NewOrganization(t, cell, "acme")
	mem := recordtest.Memory()
	if err := mem.Registry().Declare(example.Name, example.Kinds()...); err != nil {
		t.Fatal(err)
	}
	units := worktest.Units{Module: example.Name, Recorder: mem, Checker: worktest.Checker(t, cell)}
	var system, person entry.Actor
	var at time.Time
	if err := units.Do(t.Context(), scope, true, func(_ context.Context, u *work.Unit) error {
		system, at = u.Actor(), u.Now()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	who := uuid.New()
	if err := units.Do(actortest.User(t.Context(), who, uuid.New()), scope, false, func(ctx context.Context, u *work.Unit) error {
		person = u.Actor()
		_, err := example.Add(ctx, u, "kept")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if system.Kind != entry.ActorSystem || person.Ref != who || at.IsZero() {
		t.Errorf("the system %+v, the person %+v, the time %s", system, person, at)
	}
	silent := func(ctx context.Context, u *work.Unit) error {
		_, err := notesdb.New(u.Tx()).AddNote(ctx, notesdb.AddNoteParams{OrgID: u.Organization(), ID: uuid.New(), Body: "silent"})
		return err
	}
	if err := units.Do(t.Context(), scope, false, silent); !errors.Is(err, work.ErrUnrecorded) {
		t.Errorf("a silent change: %v", err)
	}
	failed := errors.New("the work failed")
	if err := units.Do(t.Context(), scope, false, func(context.Context, *work.Unit) error { return failed }); !errors.Is(err, failed) {
		t.Errorf("work that failed: %v", err)
	}
	ledger, err := records.New(t.Context(), mem.Registry(), worktest.Housekeep(cell), entry.WithClock(clock.NewFake(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))))
	if err != nil {
		t.Fatal(err)
	}
	onLedger := worktest.Units{Module: example.Name, Recorder: ledger, Checker: units.Checker, Clock: clock.NewFake(time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))}
	if err = onLedger.Do(t.Context(), scope, false, silent); !errors.Is(err, work.ErrUnrecorded) {
		t.Errorf("a silent change on the ledger: %v", err)
	}
	if _, err = worktest.NewChecker(t.Context(), cell, []work.Bookkeeping{{Table: "example.nope", Reason: "x"}}); !errors.Is(err, work.ErrBookkeeping) {
		t.Errorf("a declaration of no table: %v", err)
	}
	if err = (worktest.Units{Module: example.Name, Recorder: mem}).Do(t.Context(), scope, false, silent); !errors.Is(err, work.ErrBadStart) {
		t.Errorf("units with no checker: %v", err)
	}
}
