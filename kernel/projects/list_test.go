package projects_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// list reads the Projects of the Organization the filter selects.
func (w *world) list(scope tenancy.Scope, f projects.Filter) ([]projects.Project, error) {
	var out []projects.Project
	err := w.in(scope, func(ctx context.Context, tx tenancy.Tx) (err error) {
		out, err = w.svc.List(ctx, tx, scope, f)
		return err
	})
	return out, err
}

func pathList(ps []projects.Project) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.Path)
	}
	return out
}

// An Organization that made no Project lists the default one, as long as the filter lets it through.
func TestTheFilteredListHoldsTheDefaultProjectBeforeAnyIsMade(t *testing.T) {
	w := newWorld(t)
	def := projects.DefaultID(w.a.Organization().ID())
	for name, c := range map[string]struct {
		f    projects.Filter
		want []string
	}{
		"everything":          {projects.Filter{Limit: 10}, []string{"default"}},
		"a text in the path":  {projects.Filter{Limit: 10, Contains: "efa"}, []string{"default"}},
		"another text":        {projects.Filter{Limit: 10, Contains: "pay"}, []string{}},
		"found by other ways": {projects.Filter{Limit: 10, Contains: "pay", Also: []uuid.UUID{def}}, []string{"default"}},
		"restricted to none":  {projects.Filter{Limit: 10, Restrict: true}, []string{}},
		"restricted to it":    {projects.Filter{Limit: 10, Restrict: true, Within: []uuid.UUID{def}}, []string{"default"}},
		"after it":            {projects.Filter{Limit: 10, After: "default"}, []string{}},
		"archived ones":       {projects.Filter{Limit: 10, State: projects.StateArchived}, []string{}},
		"active ones":         {projects.Filter{Limit: 10, State: projects.StateActive}, []string{"default"}},
	} {
		got, err := w.list(w.a, c.f)
		if err != nil || !slices.Equal(pathList(got), c.want) {
			t.Errorf("%s: %v %v, want %v", name, pathList(got), err, c.want)
		}
	}
}

// The list reads the index of paths in order, by a text in the path, by the ids another part names, by state and a page at a time.
func TestTheFilteredListSelectsInTheOrderOfPaths(t *testing.T) {
	w := newWorld(t)
	team := w.create(w.a, uuid.Nil, "team")
	pay := w.create(w.a, team.ID, "payments")
	top := w.create(w.a, uuid.Nil, "payments")
	docs := w.create(w.a, uuid.Nil, "docs")
	if _, err := w.update(w.a, docs.ID, projects.Change{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		f    projects.Filter
		want []string
	}{
		{"everything", projects.Filter{Limit: 10}, []string{"default", "docs", "payments", "team", "team/payments"}},
		{"a text", projects.Filter{Limit: 10, Contains: "pay"}, []string{"payments", "team/payments"}},
		{"a text and another way", projects.Filter{Limit: 10, Contains: "pay", Also: []uuid.UUID{docs.ID}}, []string{"docs", "payments", "team/payments"}},
		{"within", projects.Filter{Limit: 10, Restrict: true, Within: []uuid.UUID{pay.ID, top.ID}}, []string{"payments", "team/payments"}},
		{"within and a text", projects.Filter{Limit: 10, Restrict: true, Within: []uuid.UUID{pay.ID, team.ID}, Contains: "team/"}, []string{"team/payments"}},
		{"archived", projects.Filter{Limit: 10, State: projects.StateArchived}, []string{"docs"}},
		{"active", projects.Filter{Limit: 10, State: projects.StateActive}, []string{"default", "payments", "team", "team/payments"}},
		{"a page", projects.Filter{Limit: 2, After: "docs"}, []string{"payments", "team"}},
		{"the next page", projects.Filter{Limit: 2, After: "team"}, []string{"team/payments"}},
	}
	for _, c := range cases {
		got, err := w.list(w.a, c.f)
		if err != nil || !slices.Equal(pathList(got), c.want) {
			t.Errorf("%s: %v %v, want %v", c.name, pathList(got), err, c.want)
		}
	}
	got, err := w.list(w.a, projects.Filter{Limit: 10, State: projects.StateArchived})
	if err != nil || len(got) != 1 || !got[0].Frozen {
		t.Errorf("an archived Project is frozen: %+v %v", got, err)
	}
}

// Another Organization's Projects are never listed, whatever the ids named: the ids of one Organization name nothing in another.
func TestTheFilteredListNeverReturnsAnotherOrganizationsProjects(t *testing.T) {
	w := newWorld(t)
	mine := w.create(w.a, uuid.Nil, "mine")
	theirs := w.create(w.b, uuid.Nil, "theirs")
	got, err := w.list(w.a, projects.Filter{Limit: 10, Restrict: true, Within: []uuid.UUID{mine.ID, theirs.ID}, Also: []uuid.UUID{theirs.ID}})
	if err != nil || !slices.Equal(pathList(got), []string{"mine"}) {
		t.Errorf("the first Organization: %v %v", pathList(got), err)
	}
	got, err = w.list(w.b, projects.Filter{Limit: 10, Contains: "mine", Also: []uuid.UUID{mine.ID}})
	if err != nil || len(got) != 0 {
		t.Errorf("the second Organization: %v %v", pathList(got), err)
	}
}

// A text that is not the grammar of a path, a state that is none and more ids than a filter takes are refused.
func TestTheFilteredListRefusesWhatItCannotRead(t *testing.T) {
	w := newWorld(t)
	for name, c := range map[string]struct {
		f    projects.Filter
		want error
	}{
		"upper case":  {projects.Filter{Limit: 1, Contains: "Pay"}, projects.ErrName},
		"a wildcard":  {projects.Filter{Limit: 1, Contains: "p%"}, projects.ErrName},
		"a state":     {projects.Filter{Limit: 1, State: "gone"}, projects.ErrName},
		"too many":    {projects.Filter{Limit: 1, Restrict: true, Within: make([]uuid.UUID, projects.MaxFilterIDs+1)}, projects.ErrLimit},
		"too many in": {projects.Filter{Limit: 1, Within: make([]uuid.UUID, projects.MaxFilterIDs), Also: make([]uuid.UUID, 1)}, projects.ErrLimit},
	} {
		if _, err := w.list(w.a, c.f); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

// A module lists through its unit, in a read-only one too, and sees its Organization's Projects and no other's.
func TestAModuleListsProjectsInItsUnit(t *testing.T) {
	cell := wall.NewCell(t)
	mem := recordtest.Memory(entry.WithClock(clock.NewFake(start())))
	if err := projects.DeclareKinds(mem.Registry()); err != nil {
		t.Fatal(err)
	}
	svc, err := projects.New(projects.Config{Recorder: mem, Clock: clock.NewFake(start()), Kinds: map[string][]projects.KindDecl{
		pingModule: {{Name: thing, Explain: "A thing the ping module keeps."}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	a, b := wall.NewOrganization(t, cell, "projects-list-a"), wall.NewOrganization(t, cell, "projects-list-b")
	ctx := actortest.User(context.Background(), person, uuid.New())
	for scope, name := range map[tenancy.Scope]string{a: "alpha", b: "beta"} {
		if err = mem.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			_, cerr := svc.Create(ctx, tx, scope, uuid.Nil, name)
			return cerr
		}); err != nil {
			t.Fatal(err)
		}
	}
	units := worktest.Units{Module: pingModule, Recorder: mem, Checker: wall.Checker(t, cell)}
	if err = units.Do(ctx, a, true, func(ctx context.Context, u *work.Unit) error {
		got, lerr := svc.Units().ListIn(ctx, u, projects.Filter{Limit: 10, Contains: "a"})
		if lerr != nil || !slices.Equal(pathList(got), []string{"alpha", "default"}) {
			t.Errorf("the module's list: %v %v", pathList(got), lerr)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
