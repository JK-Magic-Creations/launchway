package example_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/tools/go/packages"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdbcalls"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// world is a cell with the example module migrated and two Organizations in it.
type world struct {
	cell *admin.Cell
	a, b tenancy.Scope
}

func newWorld(t *testing.T) *world {
	t.Helper()
	cell := wall.NewCell(t, wall.SourceOf(example.Name, example.Migrations()))
	newScope := func(slug string) tenancy.Scope {
		o, err := cell.Create(t.Context(), admin.CreateParams{Slug: slug, Name: slug})
		if err != nil {
			t.Fatal(err)
		}
		return admin.OrgScope(o)
	}
	return &world{cell: cell, a: newScope("example-a"), b: newScope("example-b")}
}

func TestTwoOrganizationsCannotSeeOrChangeEachOthersNotes(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	noteA, err := example.Add(ctx, w.a, "a secret")
	if err != nil {
		t.Fatal(err)
	}
	noteB, err := example.Add(ctx, w.b, "b secret")
	if err != nil {
		t.Fatal(err)
	}
	// Each reads its own.
	if got, gerr := example.Get(ctx, w.a, noteA.ID); gerr != nil || got.Body != "a secret" {
		t.Fatalf("A reads its own note: %+v, %v", got, gerr)
	}
	// Neither reads the other's by id, and neither's list holds it.
	if _, gerr := example.Get(ctx, w.a, noteB.ID); !tenancy.IsNoRows(gerr) {
		t.Errorf("A read B's note: %v", gerr)
	}
	if _, gerr := example.Get(ctx, w.b, noteA.ID); !tenancy.IsNoRows(gerr) {
		t.Errorf("B read A's note: %v", gerr)
	}
	for _, c := range []struct {
		scope tenancy.Scope
		want  uuid.UUID
	}{{w.a, noteA.ID}, {w.b, noteB.ID}} {
		list, lerr := example.List(ctx, c.scope, uuid.Nil, 100)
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
	if list, lerr := example.List(t.Context(), w.b, uuid.Nil, 100); lerr != nil || len(list) != 0 {
		t.Errorf("B holds %+v after the refused insert, %v", list, lerr)
	}
}

func TestADeletingOrganizationRefusesWritesAndReads(t *testing.T) {
	w := newWorld(t)
	note, err := example.Add(t.Context(), w.a, "before")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.cell.BeginDeletion(t.Context(), w.a.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	if _, err = example.Add(t.Context(), w.a, "after"); !errors.Is(err, tenancy.ErrGone) {
		t.Errorf("a write to a deleting Organization: %v", err)
	}
	if _, err = example.Get(t.Context(), w.a, note.ID); !errors.Is(err, tenancy.ErrGone) {
		t.Errorf("a read of a deleting Organization: %v", err)
	}
	// The other Organization is not affected.
	if _, err = example.Add(t.Context(), w.b, "still fine"); err != nil {
		t.Errorf("the other Organization: %v", err)
	}
}

func TestASuspendedOrganizationCanBeReadAndNotWritten(t *testing.T) {
	w := newWorld(t)
	note, err := example.Add(t.Context(), w.a, "kept")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.cell.Suspend(t.Context(), w.a.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	if got, gerr := example.Get(t.Context(), w.a, note.ID); gerr != nil || got.Body != "kept" {
		t.Errorf("the read path of a suspended Organization: %+v, %v", got, gerr)
	}
	if list, lerr := example.List(t.Context(), w.a, uuid.Nil, 10); lerr != nil || len(list) != 1 {
		t.Errorf("the list of a suspended Organization: %+v, %v", list, lerr)
	}
	if _, err = example.Add(t.Context(), w.a, "refused"); !errors.Is(err, tenancy.ErrSuspended) {
		t.Errorf("a write to a suspended Organization: %v", err)
	}
}

func TestListPagesByKeyset(t *testing.T) {
	w := newWorld(t)
	for range 5 {
		if _, err := example.Add(t.Context(), w.a, "page"); err != nil {
			t.Fatal(err)
		}
	}
	first, err := example.List(t.Context(), w.a, uuid.Nil, 3)
	if err != nil || len(first) != 3 {
		t.Fatalf("first page: %d, %v", len(first), err)
	}
	second, err := example.List(t.Context(), w.a, first[2].ID, 3)
	if err != nil || len(second) != 2 || second[0].ID == first[2].ID {
		t.Fatalf("second page: %d, %v", len(second), err)
	}
}

func TestTheWallSuitePassesTheExampleModule(t *testing.T) {
	wall.Run(t, wall.Module[notesdb.Queries]{
		Name:       example.Name,
		Migrations: example.Migrations(),
		New:        func(tx tenancy.Tx) *notesdb.Queries { return notesdb.New(tx) },
		Calls:      notesdbcalls.Calls(),
		Seed: func(ctx context.Context, q *notesdb.Queries, org uuid.UUID, tag string) error {
			for _, body := range []string{tag + " one", tag + " two"} {
				if _, err := q.AddNote(ctx, notesdb.AddNoteParams{OrgID: org, ID: uuid.New(), Body: body}); err != nil {
					return err
				}
			}
			return nil
		},
	})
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
