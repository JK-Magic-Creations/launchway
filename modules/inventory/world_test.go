package inventory_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
)

var (
	alice = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60")
	bob   = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a61")
)

// world is the module loaded in a cell with two Organizations and the kernel's register of Projects under it.
type world struct {
	r        *inventory.Records
	svc      *projects.Service
	a, b     tenancy.Scope
	rec      *recordtest.MemoryRecorder
	units    worktest.Units
	set      *module.Set
	appURL   string
	settings *wall.Cell
}

// start loads the module as the server does, with the kernel's register of Projects it declares a kind of resource for.
func start(t *testing.T) (*module.Set, *module.Started, *projects.Service, *recordtest.MemoryRecorder) {
	t.Helper()
	set, err := module.Load(inventory.Module{})
	if err != nil {
		t.Fatal(err)
	}
	rec := recordtest.Memory()
	svc, err := projects.New(projects.Config{Recorder: rec, Clock: clock.NewFake(moduletest.Deps().Clock.Now()), Kinds: set.ResourceKinds(), ProjectLimit: 20000})
	if err != nil {
		t.Fatal(err)
	}
	deps := moduletest.Deps()
	deps.Projects = svc.Units()
	if deps.Graph, err = moduletest.GraphFor(set); err != nil {
		t.Fatal(err)
	}
	started, err := set.Start(t.Context(), deps)
	if err != nil {
		t.Fatal(err)
	}
	if err = projects.DeclareKinds(rec.Registry()); err != nil {
		t.Fatal(err)
	}
	if err = set.DeclareKinds(rec.Registry()); err != nil {
		t.Fatal(err)
	}
	return set, started, svc, rec
}

func newWorld(t *testing.T) *world {
	t.Helper()
	return newWorldOn(t, false)
}

// newWorldOn is newWorld on a database whose collation is a linguistic one, when asked.
func newWorldOn(t *testing.T, linguistic bool) *world {
	t.Helper()
	database := testlib.DatabaseURL
	if linguistic {
		database = testlib.LinguisticDatabaseURL
	}
	set, _, svc, rec := start(t)
	man := inventory.Module{}.Manifest()
	source := wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir})
	cell, appURL := wall.NewCellWith(t, wall.Pool{Database: database(t, source), Settings: set, Participants: set.Participants(clock.NewFake(moduletest.Deps().Clock.Now()))}, source)
	return &world{
		r: inventory.New(set.Settings(inventory.Name), svc.Units()), svc: svc, set: set, rec: rec, appURL: appURL, settings: cell,
		a: wall.NewOrganization(t, cell, "inventory-a"), b: wall.NewOrganization(t, cell, "inventory-b"),
		units: worktest.Units{Module: man.Name, Recorder: rec, Checker: wall.Checker(t, cell, man.Bookkeeping...)},
	}
}

// as runs fn in a unit of the module for the Organization of scope, in the name of a person.
func (w *world) as(t *testing.T, who uuid.UUID, scope tenancy.Scope, readOnly bool, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	return w.units.Do(actortest.User(t.Context(), who, uuid.New()), scope, readOnly, fn)
}

// project makes a Project of the kernel in the Organization of scope, in the name of alice.
func (w *world) project(t *testing.T, scope tenancy.Scope, parent uuid.UUID, name string) projects.Project {
	t.Helper()
	var p projects.Project
	ctx := actortest.User(t.Context(), alice, uuid.New())
	if err := w.rec.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		p, err = w.svc.Create(ctx, tx, scope, parent, name)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return p
}

func (w *world) kinds() []string {
	var out []string
	for _, r := range w.rec.Entries() {
		out = append(out, string(r.Kind))
	}
	return out
}

func ptr[T any](v T) *T { return &v }

// cellSetting gives one Organization its own value of a setting of the module.
func (w *world) cellSetting(t *testing.T, scope tenancy.Scope, name, value string) error {
	t.Helper()
	return w.settings.SetModuleSetting(t.Context(), scope.Organization(), inventory.Name, name, value)
}
