package example_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/tools/go/packages"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/examplemodule"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// world is a cell with the example module migrated and two Organizations in it, and units of work of the example module.
type world struct {
	cell  *admin.Cell
	a, b  tenancy.Scope
	units worktest.Units
}

func newWorld(t *testing.T) *world {
	t.Helper()
	cell := wall.NewCell(t, wall.SourceOf(example.Name, example.Migrations()))
	newScope := func(slug string) tenancy.Scope {
		o, err := cell.Create(t.Context(), admin.CreateParams{Slug: slug})
		if err != nil {
			t.Fatal(err)
		}
		return admin.OrgScope(o)
	}
	rec := recordtest.Memory()
	if err := rec.Registry().Declare(example.Name, example.Kinds()...); err != nil {
		t.Fatal(err)
	}
	units := worktest.Units{Module: example.Name, Recorder: rec, Checker: worktest.Checker(t, cell, examplemodule.Module{}.Manifest().Bookkeeping...)}
	return &world{cell: cell, a: newScope("example-a"), b: newScope("example-b"), units: units}
}

func (w *world) add(ctx context.Context, scope tenancy.Scope, body string) (example.Note, error) {
	var n example.Note
	err := w.units.Do(ctx, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		n, err = example.Add(ctx, u, body)
		return err
	})
	return n, err
}

func (w *world) get(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (example.Note, error) {
	var n example.Note
	err := w.units.Do(ctx, scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		n, err = example.Get(ctx, u, id)
		return err
	})
	return n, err
}

func (w *world) list(ctx context.Context, scope tenancy.Scope, after uuid.UUID, size int32) ([]example.Note, error) {
	var out []example.Note
	err := w.units.Do(ctx, scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = example.List(ctx, u, after, size)
		return err
	})
	return out, err
}

func TestTwoOrganizationsCannotSeeOrChangeEachOthersNotes(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	noteA, err := w.add(ctx, w.a, "a secret")
	if err != nil {
		t.Fatal(err)
	}
	noteB, err := w.add(ctx, w.b, "b secret")
	if err != nil {
		t.Fatal(err)
	}
	// Each reads its own.
	if got, gerr := w.get(ctx, w.a, noteA.ID); gerr != nil || got.Body != "a secret" {
		t.Fatalf("A reads its own note: %+v, %v", got, gerr)
	}
	// Neither reads the other's by id, and neither's list holds it.
	if _, gerr := w.get(ctx, w.a, noteB.ID); !tenancy.IsNoRows(gerr) {
		t.Errorf("A read B's note: %v", gerr)
	}
	if _, gerr := w.get(ctx, w.b, noteA.ID); !tenancy.IsNoRows(gerr) {
		t.Errorf("B read A's note: %v", gerr)
	}
	for _, c := range []struct {
		scope tenancy.Scope
		want  uuid.UUID
	}{{w.a, noteA.ID}, {w.b, noteB.ID}} {
		list, lerr := w.list(ctx, c.scope, uuid.Nil, 100)
		if lerr != nil || len(list) != 1 || list[0].ID != c.want {
			t.Errorf("a list holds %+v, %v; want only %s", list, lerr, c.want)
		}
	}
}

func TestAnInsertWithTheWrongOrganizationIsRefusedByTheDatabase(t *testing.T) {
	w := newWorld(t)
	// What a bug in the module could do: put another Organization's id in the row. The door does not stop it; the wall does.
	err := tenancy.InOrg(t.Context(), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := notesdb.New(tx).AddNote(ctx, notesdb.AddNoteParams{OrgID: w.b.Organization().ID(), ID: uuid.New(), Body: "planted"})
		return err
	})
	if !tenancy.IsWallViolation(err) {
		t.Fatalf("got %v, want the wall's refusal", err)
	}
	if list, lerr := w.list(t.Context(), w.b, uuid.Nil, 100); lerr != nil || len(list) != 0 {
		t.Errorf("B holds %+v after the refused insert, %v", list, lerr)
	}
}

func TestADeletingOrganizationRefusesWritesAndReads(t *testing.T) {
	w := newWorld(t)
	note, err := w.add(t.Context(), w.a, "before")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.cell.BeginDeletion(t.Context(), w.a.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	if _, err = w.add(t.Context(), w.a, "after"); !errors.Is(err, tenancy.ErrGone) {
		t.Errorf("a write to a deleting Organization: %v", err)
	}
	if _, err = w.get(t.Context(), w.a, note.ID); !errors.Is(err, tenancy.ErrGone) {
		t.Errorf("a read of a deleting Organization: %v", err)
	}
	// The other Organization is not affected.
	if _, err = w.add(t.Context(), w.b, "still fine"); err != nil {
		t.Errorf("the other Organization: %v", err)
	}
}

func TestASuspendedOrganizationCanBeReadAndNotWritten(t *testing.T) {
	w := newWorld(t)
	note, err := w.add(t.Context(), w.a, "kept")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.cell.Suspend(t.Context(), w.a.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	if got, gerr := w.get(t.Context(), w.a, note.ID); gerr != nil || got.Body != "kept" {
		t.Errorf("the read path of a suspended Organization: %+v, %v", got, gerr)
	}
	if list, lerr := w.list(t.Context(), w.a, uuid.Nil, 10); lerr != nil || len(list) != 1 {
		t.Errorf("the list of a suspended Organization: %+v, %v", list, lerr)
	}
	if _, err = w.add(t.Context(), w.a, "refused"); !errors.Is(err, tenancy.ErrSuspended) {
		t.Errorf("a write to a suspended Organization: %v", err)
	}
}

func TestListPagesByKeyset(t *testing.T) {
	w := newWorld(t)
	for range 5 {
		if _, err := w.add(t.Context(), w.a, "page"); err != nil {
			t.Fatal(err)
		}
	}
	first, err := w.list(t.Context(), w.a, uuid.Nil, 3)
	if err != nil || len(first) != 3 {
		t.Fatalf("first page: %d, %v", len(first), err)
	}
	second, err := w.list(t.Context(), w.a, first[2].ID, 3)
	if err != nil || len(second) != 2 || second[0].ID == first[2].ID {
		t.Fatalf("second page: %d, %v", len(second), err)
	}
}

// typeErrors compiles a file as part of the example package, in memory, and returns the type errors it got.
func typeErrors(t *testing.T, name, source string) []packages.Error {
	t.Helper()
	root := testlib.Root(t)
	dir := filepath.Join(root, "internal", "testlib", "wall", "example")
	cfg := &packages.Config{
		Mode:    packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports | packages.NeedDeps,
		Dir:     dir,
		Env:     testlib.Env(root),
		Overlay: map[string][]byte{filepath.Join(dir, name): []byte(source)},
	}
	pkgs, err := packages.Load(cfg, ".")
	if err != nil || len(pkgs) != 1 {
		t.Fatalf("load: %d packages, %v", len(pkgs), err)
	}
	var out []packages.Error
	for _, e := range pkgs[0].Errors {
		if e.Kind == packages.TypeError {
			out = append(out, e)
		}
	}
	return out
}

func TestLeavingTheScopeOutDoesNotCompile(t *testing.T) {
	const withScope = "package example\n\nimport (\n\t\"context\"\n\n\t\"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy\"\n)\n\n" +
		"func fine(ctx context.Context, scope tenancy.Scope) error {\n\treturn tenancy.InOrg(ctx, scope, tenancy.Options{}, func(context.Context, tenancy.Tx) error { return nil })\n}\n"
	const without = "package example\n\nimport (\n\t\"context\"\n\n\t\"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy\"\n)\n\n" +
		"func forgot(ctx context.Context) error {\n\treturn tenancy.InOrg(ctx, tenancy.Options{}, func(context.Context, tenancy.Tx) error { return nil })\n}\n"
	const fromNothing = "package example\n\nimport \"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy\"\n\n" +
		"var _ = tenancy.Organization{}.ID()\n\nvar _ = tenancy.Scope{org: nil}\n"
	if errs := typeErrors(t, "with_scope.go", withScope); len(errs) != 0 {
		t.Fatalf("the call with a scope does not compile: %v", errs)
	}
	if errs := typeErrors(t, "forgot_scope.go", without); len(errs) == 0 {
		t.Error("InOrg without a scope compiled")
	}
	if errs := typeErrors(t, "forged_scope.go", fromNothing); len(errs) == 0 {
		t.Error("a Scope built by hand outside the tenancy package compiled")
	}
}

// life is what happened to a note through its life in one unit.
type life struct {
	renamed, missing, deleted, again bool
	tags, after                      []string
	reads                            int64
}

// live reads, renames, tags, counts and deletes the note, and a note that is not there, in one unit.
func live(ctx context.Context, u *work.Unit, id uuid.UUID) (l life, err error) {
	steps := []func() error{
		func() error { _, gerr := example.Get(ctx, u, id); return gerr },
		func() (rerr error) { l.renamed, rerr = example.Rename(ctx, u, id, "second"); return rerr },
		func() (rerr error) { l.missing, rerr = example.Rename(ctx, u, uuid.New(), "none"); return rerr },
		func() error { return example.Tag(ctx, u, id, "red") },
		func() error { return example.Tag(ctx, u, id, "blue") },
		func() (terr error) { l.tags, terr = example.Tags(ctx, u, id); return terr },
		func() (rerr error) { l.reads, rerr = example.Reads(ctx, u, id); return rerr },
		func() (derr error) { l.deleted, derr = example.Delete(ctx, u, id); return derr },
		func() (derr error) { l.again, derr = example.Delete(ctx, u, id); return derr },
		func() (terr error) { l.after, terr = example.Tags(ctx, u, id); return terr },
	}
	for _, step := range steps {
		if err = step(); err != nil {
			return l, err
		}
	}
	return l, nil
}

// A note is renamed, tagged, counted when read and deleted with its tags, each through a unit; a change of a note that is not
// there changes nothing.
func TestANoteIsRenamedTaggedReadAndDeletedWithItsTags(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	n, err := w.add(ctx, w.a, "first")
	if err != nil {
		t.Fatal(err)
	}
	var l life
	if err = w.units.Do(ctx, w.a, false, func(ctx context.Context, u *work.Unit) (lerr error) { l, lerr = live(ctx, u, n.ID); return lerr }); err != nil {
		t.Fatal(err)
	}
	if !l.renamed || l.missing || len(l.tags) != 2 || l.reads != 1 || !l.deleted || l.again || len(l.after) != 0 {
		t.Errorf("the life of a note: %+v", l)
	}
	err = w.units.Do(ctx, w.a, false, func(ctx context.Context, u *work.Unit) error { return example.Tag(ctx, u, uuid.New(), "lost") })
	if !tenancy.IsNoRows(err) {
		t.Errorf("a tag of a note that is not there: %v", err)
	}
}

// erasing is a part in deletion that erases the example module's rows, one of each a batch.
type erasing struct{}

func (erasing) Refuse(context.Context, *work.Unit) error { return nil }

func (erasing) Erase(ctx context.Context, e *work.Erasure) (bool, error) {
	return example.Erase(ctx, e, 1)
}

// The rows of a deleted Organization are erased in batches until none is left, and the sweep ends.
func TestTheNotesOfADeletedOrganizationAreErasedInBatches(t *testing.T) {
	keys := crypttest.New(t)
	parts := []tenancy.Participant{keys.Participant(), work.Participate(example.Name, erasing{}, clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)))}
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: parts}, wall.SourceOf(example.Name, example.Migrations()))
	scope := wall.NewOrganization(t, cell, "erased")
	crypttest.Provision(t, keys, scope)
	mem := recordtest.Memory()
	if err := mem.Registry().Declare(example.Name, example.Kinds()...); err != nil {
		t.Fatal(err)
	}
	units := worktest.Units{Module: example.Name, Recorder: mem, Checker: worktest.Checker(t, cell, examplemodule.Module{}.Manifest().Bookkeeping...)}
	for _, body := range []string{"one", "two", "three"} {
		err := units.Do(t.Context(), scope, false, func(ctx context.Context, u *work.Unit) error {
			n, err := example.Add(ctx, u, body)
			if err == nil {
				_, err = example.Get(ctx, u, n.ID)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	op := actortest.Operator(t.Context(), uuid.New(), uuid.New())
	id := scope.Organization().ID()
	if _, err := cell.BeginDeletion(op, id); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		res, err := cell.Sweep(op, id, admin.SweepOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Done {
			return
		}
	}
	t.Error("the deletion did not end")
}
