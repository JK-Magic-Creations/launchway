package projects_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// thing is the kind of resource the tests' module, "ping", declares; other is a kind of another module.
const (
	pingModule  = "ping"
	thing       = "thing"
	otherModule = "pong"
	other       = "ball"
)

func start() time.Time { return time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC) }

// world is a cell, the part on top of it and two Organizations.
type world struct {
	t     *testing.T
	mem   *recordtest.MemoryRecorder
	svc   *projects.Service
	clock *clock.Fake
	a, b  tenancy.Scope
	cell  *wallCell
}

// wallCell keeps what the scale and plan tests need of the cell.
type wallCell struct{ appURL string }

func newWorld(t *testing.T, change ...func(*projects.Config)) *world {
	t.Helper()
	cell, appURL := wall.NewCellAt(t)
	clk := clock.NewFake(start())
	mem := recordtest.Memory(entry.WithClock(clk))
	if err := projects.DeclareKinds(mem.Registry()); err != nil {
		t.Fatal(err)
	}
	cfg := projects.Config{Recorder: mem, Clock: clk, Kinds: map[string][]projects.KindDecl{
		pingModule:  {{Name: thing, Explain: "A thing the ping module keeps."}},
		otherModule: {{Name: other, Explain: "A ball the pong module keeps."}},
	}}
	for _, c := range change {
		c(&cfg)
	}
	svc, err := projects.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return &world{t: t, mem: mem, svc: svc, clock: clk, a: wall.NewOrganization(t, cell, "projects-a"), b: wall.NewOrganization(t, cell, "projects-b"), cell: &wallCell{appURL: appURL}}
}

// in runs fn in a transaction of the Organization, in the name of a person.
func (w *world) in(scope tenancy.Scope, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	ctx := actortest.User(context.Background(), person, uuid.New())
	return w.mem.InOrg(ctx, scope, tenancy.Options{}, fn)
}

// must runs fn and fails the test on an error.
func (w *world) must(scope tenancy.Scope, fn func(ctx context.Context, tx tenancy.Tx) error) {
	w.t.Helper()
	if err := w.in(scope, fn); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) create(scope tenancy.Scope, parent uuid.UUID, name string) projects.Project {
	w.t.Helper()
	var p projects.Project
	w.must(scope, func(ctx context.Context, tx tenancy.Tx) (err error) {
		p, err = w.svc.Create(ctx, tx, scope, parent, name)
		return err
	})
	return p
}

func (w *world) resolve(scope tenancy.Scope, path string) (projects.Project, error) {
	var p projects.Project
	err := w.in(scope, func(ctx context.Context, tx tenancy.Tx) (err error) {
		p, err = w.svc.Resolve(ctx, tx, scope, path)
		return err
	})
	return p, err
}

func (w *world) update(scope tenancy.Scope, id uuid.UUID, c projects.Change) (projects.Project, error) {
	var p projects.Project
	err := w.in(scope, func(ctx context.Context, tx tenancy.Tx) (err error) {
		p, err = w.svc.Update(ctx, tx, scope, id, c, nil)
		return err
	})
	return p, err
}

func (w *world) remove(scope tenancy.Scope, id uuid.UUID, recursive bool) (int, error) {
	var n int
	err := w.in(scope, func(ctx context.Context, tx tenancy.Tx) (err error) {
		n, err = w.svc.Delete(ctx, tx, scope, id, recursive, nil)
		return err
	})
	return n, err
}

func (w *world) place(scope tenancy.Scope, module, kind string, id, project uuid.UUID, visibility string) error {
	return w.in(scope, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.Place(ctx, tx, scope, module, kind, id, project, visibility)
		return err
	})
}

func (w *world) kinds() []entry.Kind {
	var out []entry.Kind
	for _, e := range w.mem.Entries() {
		out = append(out, e.Kind)
	}
	return out
}

func ptr[T any](v T) *T { return &v }

// person is who acts in the tests.
var person = uuid.MustParse("0192a3b4-1111-7000-8000-000000000001")

func TestEveryOrganizationHasADefaultProjectBeforeAnyWrite(t *testing.T) {
	w := newWorld(t)
	id := projects.DefaultID(w.a.Organization().ID())
	if id == projects.DefaultID(w.b.Organization().ID()) {
		t.Fatal("two Organizations share the id of their default Project")
	}
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		p, err := w.svc.Get(ctx, tx, w.a, id)
		if err != nil {
			return err
		}
		if !p.Default || p.Path != projects.DefaultName || p.Depth != 1 || p.Version != 1 || p.State != projects.StateActive {
			t.Errorf("the default Project before any write: %+v", p)
		}
		top, err := w.svc.Children(ctx, tx, w.a, uuid.Nil, "", 10)
		if err != nil {
			return err
		}
		if len(top) != 1 || top[0].ID != id {
			t.Errorf("the top of a new Organization: %+v", top)
		}
		r, err := w.svc.Resolve(ctx, tx, w.a, projects.DefaultName)
		if err != nil || r.ID != id {
			t.Errorf("resolve default: %+v %v", r, err)
		}
		return nil
	})
	if len(w.mem.Entries()) != 0 {
		t.Errorf("reading wrote entries: %v", w.kinds())
	}
	// The first write makes it, with an entry, and it reads the same as before.
	w.create(w.a, uuid.Nil, "platform")
	if got := w.kinds(); !slices.Equal(got, []entry.Kind{projects.KindProjectCreated, projects.KindProjectCreated}) {
		t.Errorf("entries of the first write: %v", got)
	}
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		p, err := w.svc.Get(ctx, tx, w.a, id)
		if err != nil || !p.Default || p.Version != 1 || !p.CreatedAt.Equal(w.a.Organization().CreatedAt()) {
			t.Errorf("the default Project once made: %+v %v", p, err)
		}
		return nil
	})
}

func TestAProjectIsMadeAtTheTopOrBelowAnother(t *testing.T) {
	w := newWorld(t)
	top := w.create(w.a, uuid.Nil, "platform")
	api := w.create(w.a, top.ID, "api")
	v1 := w.create(w.a, api.ID, "v1")
	if v1.Path != "platform/api/v1" || v1.Depth != 3 || !slices.Equal(v1.Ancestors, []uuid.UUID{top.ID, api.ID, v1.ID}) || v1.Parent != api.ID {
		t.Fatalf("a Project two below the top: %+v", v1)
	}
	if top.Parent != uuid.Nil || top.Depth != 1 || top.Path != "platform" {
		t.Errorf("a Project at the top: %+v", top)
	}
	got, err := w.resolve(w.a, "platform/api/v1")
	if err != nil || got.ID != v1.ID {
		t.Errorf("resolve: %+v %v", got, err)
	}
	if _, err = w.resolve(w.b, "platform/api/v1"); !errors.Is(err, projects.ErrNotFound) {
		t.Errorf("another Organization resolved the path: %v", err)
	}
	if err = w.in(w.b, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.Create(ctx, tx, w.b, top.ID, "mine")
		return err
	}); !errors.Is(err, projects.ErrNotFound) {
		t.Errorf("a Project of another Organization was a parent: %v", err)
	}
}

func TestNamesOutsideTheGrammarAreRefused(t *testing.T) {
	w := newWorld(t)
	for _, name := range []string{"", "A", "-x", "a/b", "a b", "a.b", "é", strings.Repeat("a", 64)} {
		err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := w.svc.Create(ctx, tx, w.a, uuid.Nil, name)
			return err
		})
		if !errors.Is(err, projects.ErrName) {
			t.Errorf("name %q: %v", name, err)
		}
	}
	for _, path := range []string{"", "/", "a/", "/a", "a//b", "A/b"} {
		if _, err := w.resolve(w.a, path); !errors.Is(err, projects.ErrName) {
			t.Errorf("path %q: %v", path, err)
		}
	}
	w.create(w.a, uuid.Nil, strings.Repeat("a", 63))
}

func TestTwoProjectsCannotShareAPath(t *testing.T) {
	w := newWorld(t)
	p := w.create(w.a, uuid.Nil, "platform")
	w.create(w.a, p.ID, "api")
	for _, c := range []struct {
		parent uuid.UUID
		name   string
	}{{uuid.Nil, "platform"}, {uuid.Nil, projects.DefaultName}, {p.ID, "api"}} {
		err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := w.svc.Create(ctx, tx, w.a, c.parent, c.name)
			return err
		})
		if !errors.Is(err, projects.ErrTaken) {
			t.Errorf("%s again: %v", c.name, err)
		}
	}
	// The same path in another Organization is that Organization's own.
	w.create(w.b, uuid.Nil, "platform")
}

func TestDepthIsBoundedByTheOrganizationsSetting(t *testing.T) {
	w := newWorld(t, func(c *projects.Config) { c.DepthCeiling = 4; c.Depth = 3 })
	a := w.create(w.a, uuid.Nil, "a")
	b := w.create(w.a, a.ID, "b")
	c := w.create(w.a, b.ID, "c")
	deeper := func(parent uuid.UUID) error {
		return w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := w.svc.Create(ctx, tx, w.a, parent, "d")
			return err
		})
	}
	if err := deeper(c.ID); !errors.Is(err, projects.ErrDepth) {
		t.Fatalf("below the installation's default depth: %v", err)
	}
	set := func(s projects.Settings) error {
		return w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := w.svc.SetSettings(ctx, tx, w.a, s, nil)
			return err
		})
	}
	if err := set(projects.Settings{MaxDepth: 5}); !errors.Is(err, projects.ErrSetting) {
		t.Errorf("a depth above the installation's ceiling: %v", err)
	}
	if err := set(projects.Settings{MaxDepth: 0}); !errors.Is(err, projects.ErrSetting) {
		t.Errorf("a depth of zero: %v", err)
	}
	if err := set(projects.Settings{MaxDepth: 4}); err != nil {
		t.Fatal(err)
	}
	if err := deeper(c.ID); err != nil {
		t.Fatalf("below the Organization's own depth: %v", err)
	}
	// A move that would carry a Project below the depth is refused, wherever the deepest is.
	x := w.create(w.a, uuid.Nil, "x")
	if _, err := w.update(w.a, a.ID, projects.Change{Parent: ptr(x.ID)}); !errors.Is(err, projects.ErrDepth) {
		t.Errorf("a move past the depth: %v", err)
	}
	// Lowering the setting keeps what is deeper and refuses what would go deeper still.
	if err := set(projects.Settings{MaxDepth: 2, Version: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.resolve(w.a, "a/b/c/d"); err != nil {
		t.Errorf("a Project deeper than the new setting is kept: %v", err)
	}
	if err := deeper(b.ID); !errors.Is(err, projects.ErrDepth) {
		t.Errorf("below the lowered depth: %v", err)
	}
	if err := set(projects.Settings{MaxDepth: 3, Version: 1}); !errors.Is(err, projects.ErrVersion) {
		t.Errorf("a change from an old version: %v", err)
	}
}

func TestARenameKeepsTheOldPathUntilAnotherProjectTakesIt(t *testing.T) {
	w := newWorld(t)
	p := w.create(w.a, uuid.Nil, "platform")
	api := w.create(w.a, p.ID, "api")
	core, err := w.update(w.a, p.ID, projects.Change{Name: ptr("core")})
	if err != nil {
		t.Fatal(err)
	}
	if core.Path != "core" || core.Version != 2 {
		t.Fatalf("renamed: %+v", core)
	}
	for path, want := range map[string]uuid.UUID{"platform": p.ID, "core": p.ID, "platform/api": api.ID, "core/api": api.ID} {
		got, rerr := w.resolve(w.a, path)
		if rerr != nil || got.ID != want {
			t.Errorf("resolve %s: %+v %v", path, got, rerr)
		}
	}
	got, _ := w.resolve(w.a, "platform/api")
	if got.Path != "core/api" {
		t.Errorf("an old path resolves to the Project as it is now: %+v", got)
	}
	// Renamed again: both old paths lead to it.
	if _, err = w.update(w.a, p.ID, projects.Change{Name: ptr("base")}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"platform/api", "core/api", "base/api"} {
		if got, rerr := w.resolve(w.a, path); rerr != nil || got.ID != api.ID {
			t.Errorf("resolve %s after two renames: %+v %v", path, got, rerr)
		}
	}
	// Another Project takes the old path: the path is its from then on, and what was below the old path is not found.
	taken := w.create(w.a, uuid.Nil, "platform")
	if got, rerr := w.resolve(w.a, "platform"); rerr != nil || got.ID != taken.ID {
		t.Errorf("the path once taken: %+v %v", got, rerr)
	}
	if _, rerr := w.resolve(w.a, "platform/api"); !errors.Is(rerr, projects.ErrNotFound) {
		t.Errorf("below a path another Project took: %v", rerr)
	}
	if got, rerr := w.resolve(w.a, "core/api"); rerr != nil || got.ID != api.ID {
		t.Errorf("the other old path still leads: %+v %v", got, rerr)
	}
	// Renaming back takes the path from the alias.
	if _, err = w.update(w.a, p.ID, projects.Change{Name: ptr("core")}); err != nil {
		t.Fatal(err)
	}
	if got, rerr := w.resolve(w.a, "core"); rerr != nil || got.ID != p.ID || got.Path != "core" {
		t.Errorf("renamed back: %+v %v", got, rerr)
	}
	if _, err = w.update(w.a, p.ID, projects.Change{Name: ptr("platform")}); !errors.Is(err, projects.ErrTaken) {
		t.Errorf("a rename to a path another Project has: %v", err)
	}
}

func TestAMoveCarriesEverythingBelowAndKeepsTheOldPath(t *testing.T) {
	w := newWorld(t)
	a := w.create(w.a, uuid.Nil, "a")
	b := w.create(w.a, a.ID, "b")
	c := w.create(w.a, b.ID, "c")
	d := w.create(w.a, c.ID, "d")
	x := w.create(w.a, uuid.Nil, "x")
	res := uuid.New()
	if err := w.place(w.a, pingModule, thing, res, c.ID, projects.VisibilityPrivate); err != nil {
		t.Fatal(err)
	}
	moved, err := w.update(w.a, b.ID, projects.Change{Parent: ptr(x.ID)})
	if err != nil {
		t.Fatal(err)
	}
	if moved.Path != "x/b" || moved.Depth != 2 || !slices.Equal(moved.Ancestors, []uuid.UUID{x.ID, b.ID}) {
		t.Fatalf("moved: %+v", moved)
	}
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		got, gerr := w.svc.Get(ctx, tx, w.a, d.ID)
		if gerr != nil || got.Path != "x/b/c/d" || got.Depth != 4 || !slices.Equal(got.Ancestors, []uuid.UUID{x.ID, b.ID, c.ID, d.ID}) {
			t.Errorf("below the moved Project: %+v %v", got, gerr)
		}
		r, rerr := w.svc.Resource(ctx, tx, w.a, res)
		if rerr != nil || r.Project != c.ID {
			t.Errorf("a resource below the moved Project: %+v %v", r, rerr)
		}
		return nil
	})
	if got, rerr := w.resolve(w.a, "a/b/c/d"); rerr != nil || got.ID != d.ID {
		t.Errorf("the old path below a move: %+v %v", got, rerr)
	}
	// To the top, and with a new name at once.
	top, err := w.update(w.a, c.ID, projects.Change{Parent: ptr(uuid.Nil), Name: ptr("c2")})
	if err != nil || top.Path != "c2" || top.Parent != uuid.Nil || top.Depth != 1 {
		t.Fatalf("moved to the top: %+v %v", top, err)
	}
	if got, rerr := w.resolve(w.a, "x/b/c/d"); rerr != nil || got.Path != "c2/d" {
		t.Errorf("the path before the second move: %+v %v", got, rerr)
	}
	if got, rerr := w.resolve(w.a, "a/b/c/d"); rerr != nil || got.Path != "c2/d" {
		t.Errorf("the path before both moves: %+v %v", got, rerr)
	}
	entries := 0
	for _, e := range w.mem.Entries() {
		if e.Kind == projects.KindProjectMoved {
			entries++
		}
	}
	if entries != 2 {
		t.Errorf("one entry a move, whatever it carries: %d", entries)
	}
}

func TestAProjectCannotBeMovedBelowItself(t *testing.T) {
	w := newWorld(t)
	a := w.create(w.a, uuid.Nil, "a")
	b := w.create(w.a, a.ID, "b")
	for _, to := range []uuid.UUID{a.ID, b.ID} {
		if _, err := w.update(w.a, a.ID, projects.Change{Parent: ptr(to)}); !errors.Is(err, projects.ErrCycle) {
			t.Errorf("below %v: %v", to, err)
		}
	}
	other := w.create(w.b, uuid.Nil, "other")
	if _, err := w.update(w.a, a.ID, projects.Change{Parent: ptr(other.ID)}); !errors.Is(err, projects.ErrNotFound) {
		t.Errorf("below a Project of another Organization: %v", err)
	}
}

func TestAnArchivedProjectIsFrozenWithEverythingBelow(t *testing.T) {
	w := newWorld(t)
	a := w.create(w.a, uuid.Nil, "a")
	b := w.create(w.a, a.ID, "b")
	x := w.create(w.a, uuid.Nil, "x")
	res := uuid.New()
	if err := w.place(w.a, pingModule, thing, res, b.ID, projects.VisibilityPrivate); err != nil {
		t.Fatal(err)
	}
	arch, err := w.update(w.a, a.ID, projects.Change{Archived: ptr(true)})
	if err != nil || arch.State != projects.StateArchived || !arch.Frozen {
		t.Fatalf("archived: %+v %v", arch, err)
	}
	got, _ := w.resolve(w.a, "a/b")
	if got.State != projects.StateActive || !got.Frozen {
		t.Errorf("below an archived Project: %+v", got)
	}
	refusals := map[string]func() error{
		"a rename":    func() error { _, err := w.update(w.a, b.ID, projects.Change{Name: ptr("c")}); return err },
		"a move in":   func() error { _, err := w.update(w.a, x.ID, projects.Change{Parent: ptr(b.ID)}); return err },
		"a move out":  func() error { _, err := w.update(w.a, b.ID, projects.Change{Parent: ptr(x.ID)}); return err },
		"a placement": func() error { return w.place(w.a, pingModule, thing, uuid.New(), b.ID, projects.VisibilityPrivate) },
		"a new child": func() error {
			return w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
				_, err := w.svc.Create(ctx, tx, w.a, b.ID, "c")
				return err
			})
		},
		"a resource moved in": func() error {
			return w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
				_, err := w.svc.MoveResource(ctx, tx, w.a, pingModule, thing, res, x.ID)
				return err
			})
		},
		"a nested archive": func() error { _, err := w.update(w.a, b.ID, projects.Change{Archived: ptr(true)}); return err },
	}
	for name, fn := range refusals {
		if err := fn(); !errors.Is(err, projects.ErrArchived) {
			t.Errorf("%s in an archived Project: %v", name, err)
		}
	}
	// A module can still take its resource away; restoring unfreezes.
	if err = w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		return w.svc.Remove(ctx, tx, w.a, pingModule, thing, res)
	}); err != nil {
		t.Errorf("a removal from an archived Project: %v", err)
	}
	if _, err = w.update(w.a, b.ID, projects.Change{Archived: ptr(false)}); !errors.Is(err, projects.ErrArchived) {
		t.Errorf("restoring a Project that is not archived itself: %v", err)
	}
	back, err := w.update(w.a, a.ID, projects.Change{Archived: ptr(false)})
	if err != nil || back.State != projects.StateActive || back.Frozen {
		t.Fatalf("restored: %+v %v", back, err)
	}
	w.create(w.a, b.ID, "c")
}

func TestTheDefaultProjectStays(t *testing.T) {
	w := newWorld(t)
	id := projects.DefaultID(w.a.Organization().ID())
	x := w.create(w.a, uuid.Nil, "x")
	if _, err := w.update(w.a, id, projects.Change{Archived: ptr(true)}); !errors.Is(err, projects.ErrDefault) {
		t.Errorf("archive the default: %v", err)
	}
	if _, err := w.update(w.a, id, projects.Change{Parent: ptr(x.ID)}); !errors.Is(err, projects.ErrDefault) {
		t.Errorf("move the default below another: %v", err)
	}
	if _, err := w.remove(w.a, id, false); !errors.Is(err, projects.ErrDefault) {
		t.Errorf("delete the default: %v", err)
	}
	if _, err := w.remove(w.a, id, true); !errors.Is(err, projects.ErrDefault) {
		t.Errorf("delete the default with what is below: %v", err)
	}
	renamed, err := w.update(w.a, id, projects.Change{Name: ptr("main")})
	if err != nil || !renamed.Default || renamed.Path != "main" {
		t.Fatalf("rename the default: %+v %v", renamed, err)
	}
	// Its old name is an alias, which a new Project may take; the default is still the default.
	w.create(w.a, uuid.Nil, projects.DefaultName)
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		p, gerr := w.svc.Get(ctx, tx, w.a, id)
		if gerr != nil || !p.Default || p.Path != "main" {
			t.Errorf("the default after another took its old name: %+v %v", p, gerr)
		}
		return nil
	})
}

func TestAProjectIsDeletedOnlyWhenItHoldsNothing(t *testing.T) {
	w := newWorld(t)
	a := w.create(w.a, uuid.Nil, "a")
	b := w.create(w.a, a.ID, "b")
	c := w.create(w.a, b.ID, "c")
	w.create(w.a, a.ID, "b2")
	if _, err := w.remove(w.a, a.ID, false); !errors.Is(err, projects.ErrNotEmpty) {
		t.Fatalf("a Project with a child: %v", err)
	}
	res := uuid.New()
	if err := w.place(w.a, pingModule, thing, res, c.ID, projects.VisibilityPrivate); err != nil {
		t.Fatal(err)
	}
	if _, err := w.remove(w.a, a.ID, true); !errors.Is(err, projects.ErrNotEmpty) {
		t.Fatalf("a Project with a resource below: %v", err)
	}
	if err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		return w.svc.Remove(ctx, tx, w.a, pingModule, thing, res)
	}); err != nil {
		t.Fatal(err)
	}
	before := len(w.mem.Entries())
	n, err := w.remove(w.a, a.ID, true)
	if err != nil || n != 4 {
		t.Fatalf("recursive: %d %v", n, err)
	}
	deleted := 0
	for _, e := range w.mem.Entries()[before:] {
		if e.Kind == projects.KindProjectDeleted {
			deleted++
		}
	}
	if deleted != 4 {
		t.Errorf("one entry for each Project deleted: %d", deleted)
	}
	for _, path := range []string{"a", "a/b", "a/b/c", "a/b2"} {
		if _, rerr := w.resolve(w.a, path); !errors.Is(rerr, projects.ErrNotFound) {
			t.Errorf("%s after deletion: %v", path, rerr)
		}
	}
	// The limit of one recursive deletion.
	w2 := newWorld(t, func(c *projects.Config) { c.SubtreeLimit = 2 })
	p := w2.create(w2.a, uuid.Nil, "p")
	q := w2.create(w2.a, p.ID, "q")
	w2.create(w2.a, q.ID, "r")
	if _, err = w2.remove(w2.a, p.ID, true); !errors.Is(err, projects.ErrLimit) {
		t.Errorf("past the limit of a recursive deletion: %v", err)
	}
}

func TestProjectsAreListedAndSearchedByPath(t *testing.T) {
	w := newWorld(t)
	plat := w.create(w.a, uuid.Nil, "platform")
	for _, n := range []string{"api", "web", "docs"} {
		w.create(w.a, plat.ID, n)
	}
	w.create(w.a, uuid.Nil, "plans")
	w.create(w.a, uuid.Nil, "zeta")
	w.create(w.b, uuid.Nil, "platypus")
	names := func(ps []projects.Project) string {
		var out []string
		for _, p := range ps {
			out = append(out, p.Path)
		}
		return strings.Join(out, " ")
	}
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		top, err := w.svc.Children(ctx, tx, w.a, uuid.Nil, "", 10)
		if err != nil {
			return err
		}
		if got := names(top); got != "default plans platform zeta" {
			t.Errorf("top: %s", got)
		}
		page, err := w.svc.Children(ctx, tx, w.a, uuid.Nil, "plans", 2)
		if err != nil {
			return err
		}
		if got := names(page); got != "platform zeta" {
			t.Errorf("top after plans: %s", got)
		}
		kids, err := w.svc.Children(ctx, tx, w.a, plat.ID, "", 10)
		if err != nil {
			return err
		}
		if got := names(kids); got != "platform/api platform/docs platform/web" {
			t.Errorf("children: %s", got)
		}
		found, err := w.svc.Search(ctx, tx, w.a, "pla", "", 10)
		if err != nil {
			return err
		}
		if got := names(found); got != "plans platform platform/api platform/docs platform/web" {
			t.Errorf("prefix pla: %s", got)
		}
		found, err = w.svc.Search(ctx, tx, w.a, "platform/", "platform/api", 10)
		if err != nil {
			return err
		}
		if got := names(found); got != "platform/docs platform/web" {
			t.Errorf("prefix platform/ after api: %s", got)
		}
		below, err := w.svc.Below(ctx, tx, w.a, plat.ID, "", 10)
		if err != nil {
			return err
		}
		if got := names(below); got != "platform/api platform/docs platform/web" {
			t.Errorf("below: %s", got)
		}
		found, err = w.svc.Search(ctx, tx, w.a, "def", "", 10)
		if err != nil {
			return err
		}
		if got := names(found); got != "default" {
			t.Errorf("the default Project before it is made is found: %s", got)
		}
		if _, err = w.svc.Search(ctx, tx, w.a, "Pla", "", 10); !errors.Is(err, projects.ErrName) {
			t.Errorf("a prefix outside the grammar: %v", err)
		}
		return nil
	})
}

func TestTheOrganizationsProjectsAreBounded(t *testing.T) {
	w := newWorld(t, func(c *projects.Config) { c.ProjectLimit = 3 })
	w.create(w.a, uuid.Nil, "one")
	w.create(w.a, uuid.Nil, "two") // with the default, three
	err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.Create(ctx, tx, w.a, uuid.Nil, "three")
		return err
	})
	if !errors.Is(err, projects.ErrLimit) {
		t.Fatalf("past the limit: %v", err)
	}
	w.create(w.b, uuid.Nil, "one")
}

func TestAMoveRewritesAtMostTheSubtreeLimit(t *testing.T) {
	w := newWorld(t, func(c *projects.Config) { c.SubtreeLimit = 2 })
	big := w.create(w.a, uuid.Nil, "big")
	mid := w.create(w.a, big.ID, "mid")
	w.create(w.a, mid.ID, "leaf")
	to := w.create(w.a, uuid.Nil, "to")
	if _, err := w.update(w.a, big.ID, projects.Change{Parent: &to.ID}); !errors.Is(err, projects.ErrLimit) {
		t.Fatalf("a move of three Projects past a limit of two: %v", err)
	}
	if _, err := w.resolve(w.a, "big/mid/leaf"); err != nil {
		t.Fatalf("a refused move changed something: %v", err)
	}
	if _, err := w.update(w.a, mid.ID, projects.Change{Parent: &to.ID}); err != nil {
		t.Fatalf("a move of two Projects within the limit: %v", err)
	}
}

func TestTheOldestAliasesGoPastTheLimit(t *testing.T) {
	w := newWorld(t, func(c *projects.Config) { c.AliasLimit = 2 })
	p := w.create(w.a, uuid.Nil, "n0")
	for i, name := range []string{"n1", "n2", "n3"} {
		w.clock.Advance(time.Second * time.Duration(i+1))
		if _, err := w.update(w.a, p.ID, projects.Change{Name: ptr(name)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.resolve(w.a, "n0"); !errors.Is(err, projects.ErrNotFound) {
		t.Errorf("the oldest alias past the limit: %v", err)
	}
	for _, path := range []string{"n1", "n2", "n3"} {
		if got, err := w.resolve(w.a, path); err != nil || got.ID != p.ID {
			t.Errorf("%s: %+v %v", path, got, err)
		}
	}
}

func TestAModulePlacesOnlyItsOwnKindsOfResource(t *testing.T) {
	w := newWorld(t)
	p := w.create(w.a, uuid.Nil, "p")
	q := w.create(w.a, uuid.Nil, "q")
	id := uuid.New()
	if err := w.place(w.a, pingModule, "nothing", id, p.ID, projects.VisibilityPrivate); !errors.Is(err, projects.ErrKind) {
		t.Errorf("an undeclared kind: %v", err)
	}
	if err := w.place(w.a, pingModule, other, id, p.ID, projects.VisibilityPrivate); !errors.Is(err, projects.ErrKind) {
		t.Errorf("another module's kind: %v", err)
	}
	if err := w.place(w.a, pingModule, thing, id, p.ID, "everyone"); !errors.Is(err, projects.ErrVisibility) {
		t.Errorf("a visibility that is none: %v", err)
	}
	if err := w.place(w.a, pingModule, thing, id, p.ID, projects.VisibilityPublic); !errors.Is(err, projects.ErrVisibility) {
		t.Errorf("public where the Organization does not allow it: %v", err)
	}
	if err := w.place(w.a, pingModule, thing, id, uuid.New(), projects.VisibilityPrivate); !errors.Is(err, projects.ErrNotFound) {
		t.Errorf("in no Project: %v", err)
	}
	if err := w.place(w.a, pingModule, thing, id, p.ID, projects.VisibilityOrganization); err != nil {
		t.Fatal(err)
	}
	if err := w.place(w.a, pingModule, thing, id, q.ID, projects.VisibilityPrivate); !errors.Is(err, projects.ErrTaken) {
		t.Errorf("placed twice: %v", err)
	}
	if err := w.place(w.b, pingModule, thing, uuid.New(), p.ID, projects.VisibilityPrivate); !errors.Is(err, projects.ErrNotFound) {
		t.Errorf("in another Organization's Project: %v", err)
	}
	// Into the default Project before it is made.
	if err := w.place(w.b, pingModule, thing, uuid.New(), projects.DefaultID(w.b.Organization().ID()), projects.VisibilityPrivate); err != nil {
		t.Errorf("in the default Project: %v", err)
	}
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		if _, err := w.svc.MoveResource(ctx, tx, w.a, otherModule, other, id, q.ID); !errors.Is(err, projects.ErrKind) {
			t.Errorf("another module moved it: %v", err)
		}
		r, err := w.svc.MoveResource(ctx, tx, w.a, pingModule, thing, id, q.ID)
		if err != nil || r.Project != q.ID {
			t.Errorf("moved: %+v %v", r, err)
		}
		if _, err = w.svc.SetSettings(ctx, tx, w.a, projects.Settings{MaxDepth: projects.DefaultDepth, AllowPublic: true}, nil); err != nil {
			return err
		}
		r, err = w.svc.SetVisibility(ctx, tx, w.a, pingModule, thing, id, projects.VisibilityPublic)
		if err != nil || r.Visibility != projects.VisibilityPublic {
			t.Errorf("made public: %+v %v", r, err)
		}
		list, err := w.svc.Resources(ctx, tx, w.a, q.ID, projects.FullKind(pingModule, thing), uuid.Nil, 10)
		if err != nil || len(list) != 1 || list[0].ID != id {
			t.Errorf("listed: %+v %v", list, err)
		}
		return nil
	})
	if _, err := w.remove(w.a, q.ID, false); !errors.Is(err, projects.ErrNotEmpty) {
		t.Errorf("a Project that holds a resource: %v", err)
	}
	if err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		return w.svc.Remove(ctx, tx, w.a, otherModule, other, id)
	}); !errors.Is(err, projects.ErrKind) {
		t.Errorf("another module removed it: %v", err)
	}
	if err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		return w.svc.Remove(ctx, tx, w.a, pingModule, thing, id)
	}); err != nil {
		t.Fatal(err)
	}
	want := []entry.Kind{projects.KindResourcePlaced, projects.KindResourceMoved, projects.KindVisibilityChanged, projects.KindResourceRemoved}
	var got []entry.Kind
	for _, k := range w.kinds() {
		if strings.HasPrefix(string(k), "projects.resource.") && slices.Contains(want, k) {
			got = append(got, k)
		}
	}
	if !slices.Equal(got[len(got)-4:], want) {
		t.Errorf("the entries of a resource: %v", got)
	}
}

func TestAChangeFromAnOldVersionIsRefused(t *testing.T) {
	w := newWorld(t)
	p := w.create(w.a, uuid.Nil, "p")
	stale := errors.New("stale")
	err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.Update(ctx, tx, w.a, p.ID, projects.Change{Name: ptr("q")}, func(cur projects.Project) error {
			if cur.Version != p.Version {
				return nil
			}
			return stale
		})
		return err
	})
	if !errors.Is(err, stale) {
		t.Errorf("the check of the version: %v", err)
	}
	if got, _ := w.resolve(w.a, "p"); got.Version != p.Version {
		t.Errorf("changed after a refused check: %+v", got)
	}
}

func TestThePartIsMadeOnlyFromAValidConfiguration(t *testing.T) {
	mem := recordtest.Memory()
	clk := clock.NewFake(start())
	for name, cfg := range map[string]projects.Config{
		"no recorder":         {Clock: clk},
		"a depth above":       {Recorder: mem, Clock: clk, DepthCeiling: 4, Depth: 5},
		"a ceiling past hard": {Recorder: mem, Clock: clk, DepthCeiling: projects.HardDepth + 1},
		"a negative limit":    {Recorder: mem, Clock: clk, ProjectLimit: -1},
		"a bad kind":          {Recorder: mem, Clock: clk, Kinds: map[string][]projects.KindDecl{"ping": {{Name: "Thing", Explain: "x"}}}},
		"a kind twice":        {Recorder: mem, Clock: clk, Kinds: map[string][]projects.KindDecl{"ping": {{Name: "a", Explain: "x"}, {Name: "a", Explain: "y"}}}},
		"a kind unexplained":  {Recorder: mem, Clock: clk, Kinds: map[string][]projects.KindDecl{"ping": {{Name: "a"}}}},
	} {
		if _, err := projects.New(cfg); !errors.Is(err, projects.ErrConfig) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
