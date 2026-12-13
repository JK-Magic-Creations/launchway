package work_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// eraser is a module's part in deletion: it refuses while told to, and erases the example module's rows.
type eraser struct {
	refuse  error
	asked   *work.Unit
	seen    uuid.UUID
	at      time.Time
	kept    tenancy.Tx
	refused chan bool
}

func (p *eraser) Refuse(_ context.Context, u *work.Unit) error {
	p.asked = u
	p.refused <- u.ReadOnly()
	return p.refuse
}

func (p *eraser) Erase(ctx context.Context, e *work.Erasure) (bool, error) {
	p.seen, p.at = e.Organization(), e.Now()
	if err := e.Do(ctx, func(_ context.Context, tx tenancy.Tx) error { p.kept = tx; return nil }); err != nil {
		return false, err
	}
	return example.Erase(ctx, e, 100)
}

// A module's part in deletion is asked with a read-only unit that ends with its answer, can refuse the deletion, and erases
// through a door that opens on the Organization being deleted only, whose handle refuses every statement after its function.
func TestAModulesPartInDeletionIsAskedReadOnlyAndErasesThroughItsOwnDoor(t *testing.T) {
	keys := crypttest.New(t)
	now := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	p := &eraser{refuse: work.Refused(errors.New("a run is going on")), refused: make(chan bool, 4)}
	parts := []tenancy.Participant{keys.Participant(), work.Participate(example.Name, p, clock.NewFake(now))}
	if parts[1].Name() != example.Name {
		t.Errorf("the participant is named %q", parts[1].Name())
	}
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: parts}, wall.SourceOf(example.Name, example.Migrations()))
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	op := actortest.Operator(t.Context(), uuid.New(), uuid.New())
	id := scope.Organization().ID()
	if _, err := cell.BeginDeletion(op, id); !errors.Is(err, tenancy.ErrDeletionRefused) {
		t.Fatalf("a refused deletion: %v", err)
	}
	if readOnly := <-p.refused; !readOnly || p.asked.Err() == nil {
		t.Errorf("the unit asked was read-only %v and still open after the answer: %v", readOnly, p.asked.Err())
	}
	p.refuse = nil
	if _, err := cell.BeginDeletion(op, id); err != nil {
		t.Fatal(err)
	}
	sweep(op, t, cell, id)
	// An erasure is no unit of work: what it removes is recorded in the installation's trail, by the steps of the deletion it is a
	// part of, which the tenancy part records whoever erases.
	if steps := trailOf(t, cell, id); !slices.Contains(steps, "organization.begin_deletion") || !slices.Contains(steps, "organization.end_deletion") {
		t.Errorf("the deletion's steps in the trail: %v", steps)
	}
	if p.seen != id || !p.at.Equal(now) {
		t.Errorf("the erasure was of %s at %s", p.seen, p.at)
	}
	if _, err := notesdb.New(p.kept).RenameNote(t.Context(), notesdb.RenameNoteParams{OrgID: id, ID: uuid.New(), Body: "late"}); !errors.Is(err, work.ErrUnitEnded) {
		t.Errorf("a statement through the erasure's handle after its function: %v", err)
	}
	var none *work.Erasure
	if none.Organization() != uuid.Nil || !none.Now().IsZero() || !errors.Is(none.Do(t.Context(), nil), work.ErrBadStart) {
		t.Error("an erasure no kernel path made")
	}
}

// sweep runs the sweep of the Organization id until it is done.
func sweep(op context.Context, t *testing.T, cell *admin.Cell, id uuid.UUID) {
	t.Helper()
	for range 10 {
		res, err := cell.Sweep(op, id, admin.SweepOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Done {
			return
		}
	}
	t.Fatal("the sweep did not finish in ten calls")
}

// trailOf is the kinds of the entries of the installation's trail about the Organization id, oldest first.
func trailOf(t *testing.T, cell *admin.Cell, id uuid.UUID) []string {
	t.Helper()
	trail, err := cell.Trail(t.Context(), uuid.Nil, 500)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, e := range trail {
		if e.SubjectOrg == id {
			kinds = append(kinds, e.Kind)
		}
	}
	return kinds
}

// What a unit and a job's reference say: who acts, for which call, Organization, module and job, at what time.
func TestAUnitAndAJobsReferenceSayWhatTheyAreFor(t *testing.T) {
	w := newWorld(t)
	job := uuid.New()
	if _, err := w.begin(t.Context(), true, func(_ context.Context, u *work.Unit) error {
		if u.Module() != example.Name || u.Organization() != w.a.Organization().ID() || u.Slug() == "" || u.Now().IsZero() || !u.ReadOnly() {
			t.Errorf("the unit: module %q, Organization %s, slug %q, now %s", u.Module(), u.Organization(), u.Slug(), u.Now())
		}
		if a := u.Actor(); a.Kind == "" {
			t.Errorf("the actor: %+v", a)
		}
		_ = u.Call()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ref := work.NewRef(w.a, job, "example.tidy", 2)
	if ref.Organization() != w.a.Organization().ID() || ref.Job() != job || ref.Kind() != "example.tidy" || ref.Attempt() != 2 || work.RefScope(ref).Organization().ID() != w.a.Organization().ID() {
		t.Errorf("the reference: %+v", ref)
	}
}

// A change with no entry is refused with the tables it wrote; one with an entry passes.
func TestAnUnrecordedChangeNamesItsTables(t *testing.T) {
	w := newWorld(t)
	_, err := w.begin(t.Context(), false, func(ctx context.Context, u *work.Unit) error {
		_, aerr := example.Add(ctx, u, "x")
		if aerr == nil {
			_, aerr = notesdb.New(u.Tx()).AddNote(ctx, notesdb.AddNoteParams{OrgID: u.Organization(), ID: uuid.New(), Body: "y"})
		}
		return aerr
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.begin(t.Context(), false, func(ctx context.Context, u *work.Unit) error {
		_, aerr := notesdb.New(u.Tx()).AddNote(ctx, notesdb.AddNoteParams{OrgID: u.Organization(), ID: uuid.New(), Body: "z"})
		return aerr
	})
	var unrecorded *work.UnrecordedError
	if !errors.As(err, &unrecorded) || len(unrecorded.Tables) != 1 {
		t.Errorf("an unrecorded change: %v", err)
	}
}

// writer is a module's part in deletion that writes a row, not only deletes, through its erasure's door.
type writer struct{}

func (writer) Refuse(context.Context, *work.Unit) error { return nil }

func (writer) Erase(ctx context.Context, e *work.Erasure) (bool, error) {
	err := e.Do(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		_, aerr := notesdb.New(tx).AddNote(ctx, notesdb.AddNoteParams{OrgID: e.Organization(), ID: uuid.New(), Body: "written while erased"})
		return aerr
	})
	return false, err
}

// The erasure's door is checked at its commit like a unit's: a delete while the Organization is being deleted needs no entry, and
// any other write that recorded nothing does not commit.
func TestAnErasureThatWritesMoreThanDeletesDoesNotCommit(t *testing.T) {
	keys := crypttest.New(t)
	parts := []tenancy.Participant{keys.Participant(), work.Participate(example.Name, writer{}, clock.NewFake(time.Now()))}
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: parts}, wall.SourceOf(example.Name, example.Migrations()))
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	op := actortest.Operator(t.Context(), uuid.New(), uuid.New())
	id := scope.Organization().ID()
	if _, err := cell.BeginDeletion(op, id); err != nil {
		t.Fatal(err)
	}
	_, err := cell.Sweep(op, id, admin.SweepOptions{})
	if tables, ok := tenancy.Unrecorded(err); !ok || !slices.Equal(tables, []string{"example.notes"}) {
		t.Errorf("an erasure that wrote a row: %v", err)
	}
}
