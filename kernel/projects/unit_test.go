package projects_test

import (
	"context"
	"errors"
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

// A module places, moves and removes its resources in its own unit of work: the changes commit with the module's and are
// recorded as the unit's; it reaches only its own kinds, and a unit that may only read changes nothing.
// unitWorld is the part, an Organization, and the units of two modules, ping and pong, that act on it.
type unitWorld struct {
	t          *testing.T
	ctx        context.Context
	scope      tenancy.Scope
	svc        *projects.Service
	ping, pong worktest.Units
	id, home   uuid.UUID
}

// do runs fn in a unit of a module, which may only read, and fails the test on an error.
func (u *unitWorld) do(units worktest.Units, readOnly bool, fn func(ctx context.Context, unit *work.Unit) error) {
	u.t.Helper()
	if err := units.Do(u.ctx, u.scope, readOnly, fn); err != nil {
		u.t.Fatal(err)
	}
}

func TestAModuleKeepsItsResourcesInProjectsWithItsUnit(t *testing.T) {
	cell := wall.NewCell(t)
	mem := recordtest.Memory(entry.WithClock(clock.NewFake(start())))
	if err := projects.DeclareKinds(mem.Registry()); err != nil {
		t.Fatal(err)
	}
	svc, err := projects.New(projects.Config{Recorder: mem, Clock: clock.NewFake(start()), Kinds: map[string][]projects.KindDecl{
		pingModule: {{Name: thing, Explain: "A thing the ping module keeps."}}, otherModule: {{Name: other, Explain: "A ball."}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	scope := wall.NewOrganization(t, cell, "projects-units")
	u := &unitWorld{t: t, scope: scope, svc: svc, id: uuid.New(), home: projects.DefaultID(scope.Organization().ID()),
		ctx:  actortest.User(context.Background(), person, uuid.New()),
		ping: worktest.Units{Module: pingModule, Recorder: mem, Checker: wall.Checker(t, cell)},
		pong: worktest.Units{Module: otherModule, Recorder: mem, Checker: wall.Checker(t, cell)}}
	u.placeIn()
	var folder projects.Project
	if err = mem.InOrg(u.ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (cerr error) {
		folder, cerr = svc.Create(ctx, tx, scope, uuid.Nil, "folder")
		return cerr
	}); err != nil {
		t.Fatal(err)
	}
	u.moveAndRead(folder)
	u.anotherModuleReachesNothing()
	u.do(u.ping, true, func(ctx context.Context, unit *work.Unit) error {
		if rerr := svc.Units().RemoveIn(ctx, unit, thing, u.id); !errors.Is(rerr, work.ErrReadOnly) {
			t.Errorf("a read-only unit removed it: %v", rerr)
		}
		return nil
	})
	u.do(u.ping, false, func(ctx context.Context, unit *work.Unit) error { return svc.Units().RemoveIn(ctx, unit, thing, u.id) })
}

// placeIn places a resource of the ping module in the default Project, in a unit.
func (u *unitWorld) placeIn() {
	u.t.Helper()
	u.do(u.ping, false, func(ctx context.Context, unit *work.Unit) error {
		r, perr := u.svc.Units().PlaceIn(ctx, unit, thing, u.id, u.home, projects.VisibilityPrivate)
		if perr != nil || r.Kind != "ping.thing" || r.Project != u.home {
			u.t.Errorf("placed: %+v %v", r, perr)
		}
		return perr
	})
}

// moveAndRead moves the resource into a folder, changes its visibility and reads it, the folder and the default Project back.
func (u *unitWorld) moveAndRead(folder projects.Project) {
	u.t.Helper()
	units := u.svc.Units()
	u.do(u.ping, false, func(ctx context.Context, unit *work.Unit) error {
		if _, merr := units.MoveIn(ctx, unit, thing, u.id, folder.ID); merr != nil {
			return merr
		}
		if _, verr := units.SetVisibilityIn(ctx, unit, thing, u.id, projects.VisibilityOrganization); verr != nil {
			return verr
		}
		r, gerr := units.ResourceIn(ctx, unit, thing, u.id)
		if gerr != nil || r.Project != folder.ID || r.Visibility != projects.VisibilityOrganization {
			u.t.Errorf("read back: %+v %v", r, gerr)
		}
		p, gerr := units.ResolveIn(ctx, unit, "folder")
		if gerr != nil || p.ID != folder.ID {
			u.t.Errorf("resolved: %+v %v", p, gerr)
		}
		if p, gerr = units.ProjectIn(ctx, unit, u.home); gerr != nil || !p.Default {
			u.t.Errorf("the default: %+v %v", p, gerr)
		}
		return nil
	})
}

// anotherModuleReachesNothing shows that a module neither sees nor changes the resource of another.
func (u *unitWorld) anotherModuleReachesNothing() {
	u.t.Helper()
	units := u.svc.Units()
	u.do(u.pong, false, func(ctx context.Context, unit *work.Unit) error {
		if _, gerr := units.ResourceIn(ctx, unit, other, u.id); !errors.Is(gerr, projects.ErrNotFound) {
			u.t.Errorf("another module read it: %v", gerr)
		}
		if rerr := units.RemoveIn(ctx, unit, other, u.id); !errors.Is(rerr, projects.ErrKind) {
			u.t.Errorf("another module removed it: %v", rerr)
		}
		if _, perr := units.PlaceIn(ctx, unit, thing, uuid.New(), u.home, projects.VisibilityPrivate); !errors.Is(perr, projects.ErrKind) {
			u.t.Errorf("another module placed the first one's kind: %v", perr)
		}
		return nil
	})
}
