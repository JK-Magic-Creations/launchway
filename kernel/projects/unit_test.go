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
	units := worktest.Units{Module: pingModule, Recorder: mem, Checker: wall.Checker(t, cell)}
	pong := worktest.Units{Module: otherModule, Recorder: mem, Checker: wall.Checker(t, cell)}
	ctx := actortest.User(context.Background(), person, uuid.New())
	id := uuid.New()
	home := projects.DefaultID(scope.Organization().ID())
	var folder projects.Project
	if err = units.Do(ctx, scope, false, func(ctx context.Context, u *work.Unit) error {
		r, perr := svc.Units().PlaceIn(ctx, u, thing, id, home, projects.VisibilityPrivate)
		if perr != nil || r.Kind != "ping.thing" || r.Project != home {
			t.Errorf("placed: %+v %v", r, perr)
		}
		return perr
	}); err != nil {
		t.Fatal(err)
	}
	if err = mem.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (cerr error) {
		folder, cerr = svc.Create(ctx, tx, scope, uuid.Nil, "folder")
		return cerr
	}); err != nil {
		t.Fatal(err)
	}
	if err = units.Do(ctx, scope, false, func(ctx context.Context, u *work.Unit) error {
		if _, merr := svc.Units().MoveIn(ctx, u, thing, id, folder.ID); merr != nil {
			return merr
		}
		if _, verr := svc.Units().SetVisibilityIn(ctx, u, thing, id, projects.VisibilityOrganization); verr != nil {
			return verr
		}
		r, gerr := svc.Units().ResourceIn(ctx, u, thing, id)
		if gerr != nil || r.Project != folder.ID || r.Visibility != projects.VisibilityOrganization {
			t.Errorf("read back: %+v %v", r, gerr)
		}
		p, gerr := svc.Units().ResolveIn(ctx, u, "folder")
		if gerr != nil || p.ID != folder.ID {
			t.Errorf("resolved: %+v %v", p, gerr)
		}
		if p, gerr = svc.Units().ProjectIn(ctx, u, home); gerr != nil || !p.Default {
			t.Errorf("the default: %+v %v", p, gerr)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Another module neither sees nor changes it.
	if err = pong.Do(ctx, scope, false, func(ctx context.Context, u *work.Unit) error {
		if _, gerr := svc.Units().ResourceIn(ctx, u, other, id); !errors.Is(gerr, projects.ErrNotFound) {
			t.Errorf("another module read it: %v", gerr)
		}
		if rerr := svc.Units().RemoveIn(ctx, u, other, id); !errors.Is(rerr, projects.ErrKind) {
			t.Errorf("another module removed it: %v", rerr)
		}
		if _, perr := svc.Units().PlaceIn(ctx, u, thing, uuid.New(), home, projects.VisibilityPrivate); !errors.Is(perr, projects.ErrKind) {
			t.Errorf("another module placed the first one's kind: %v", perr)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err = units.Do(ctx, scope, true, func(ctx context.Context, u *work.Unit) error {
		if rerr := svc.Units().RemoveIn(ctx, u, thing, id); !errors.Is(rerr, work.ErrReadOnly) {
			t.Errorf("a read-only unit removed it: %v", rerr)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err = units.Do(ctx, scope, false, func(ctx context.Context, u *work.Unit) error { return svc.Units().RemoveIn(ctx, u, thing, id) }); err != nil {
		t.Fatal(err)
	}
}
