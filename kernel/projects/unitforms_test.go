package projects_test

import (
	"context"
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

// formsWorld is an Organization with the units of the ping and pong modules, and two things of ping's in a folder: a leader and
// one that follows it. Pong has a ball in the default Project.
type formsWorld struct {
	t                *testing.T
	ctx              context.Context
	scope            tenancy.Scope
	x                *projects.Units
	ping             worktest.Units
	leader, follower uuid.UUID
}

func (w *formsWorld) do(units worktest.Units, fn func(ctx context.Context, u *work.Unit) error) {
	w.t.Helper()
	if err := units.Do(w.ctx, w.scope, false, fn); err != nil {
		w.t.Fatal(err)
	}
}

func newFormsWorld(t *testing.T) *formsWorld {
	t.Helper()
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
	w := &formsWorld{t: t, scope: wall.NewOrganization(t, cell, "projects-forms"), ctx: actortest.User(context.Background(), person, uuid.New()),
		x: svc.Units(), ping: worktest.Units{Module: pingModule, Recorder: mem, Checker: wall.Checker(t, cell)}, leader: uuid.New(), follower: uuid.New()}
	var folder projects.Project
	if err := mem.InOrg(w.ctx, w.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (cerr error) {
		folder, cerr = svc.Create(ctx, tx, w.scope, uuid.Nil, "folder")
		return cerr
	}); err != nil {
		t.Fatal(err)
	}
	w.do(w.ping, func(ctx context.Context, u *work.Unit) error {
		if _, err := w.x.PlaceIn(ctx, u, thing, w.leader, folder.ID, projects.VisibilityPrivate); err != nil {
			return err
		}
		r, err := w.x.PlaceFollowingIn(ctx, u, thing, w.follower, projects.Placement{Follows: w.leader, Visibility: projects.VisibilityPrivate})
		if err == nil && r.Project != folder.ID {
			t.Errorf("a follower with no Project of its own is in %v, not its leader's", r.Project)
		}
		return err
	})
	pong := worktest.Units{Module: otherModule, Recorder: mem, Checker: w.ping.Checker}
	w.do(pong, func(ctx context.Context, u *work.Unit) error {
		_, err := w.x.PlaceIn(ctx, u, other, uuid.New(), projects.DefaultID(w.scope.Organization().ID()), projects.VisibilityPrivate)
		return err
	})
	return w
}

// What the module holds of a resource's readers is carried to the register, and an Organization that had public resources keeps
// them public.
func TestAModulesUnitCarriesWhoMayReadItsResources(t *testing.T) {
	w := newFormsWorld(t)
	w.do(w.ping, func(ctx context.Context, u *work.Unit) error {
		if allowed, err := w.x.AllowsPublicIn(ctx, u); err != nil || allowed {
			t.Errorf("an Organization that said nothing allows public: %t %v", allowed, err)
		}
		if err := w.x.CarryIn(ctx, u, thing, w.leader, projects.Listing{Visibility: projects.VisibilityPublic, Hidden: true}); err != nil {
			return err
		}
		if err := w.x.CarryPublicIn(ctx, u, 1); err != nil {
			return err
		}
		if allowed, err := w.x.AllowsPublicIn(ctx, u); err != nil || !allowed {
			t.Errorf("after the upgrade found a public one: %t %v", allowed, err)
		}
		// The follower is told to follow nothing: it stays where it is. (The unit records the changes above with it.)
		if err := w.x.FollowIn(ctx, u, thing, w.follower, uuid.Nil); err != nil {
			return err
		}
		held, err := w.x.ListingsIn(ctx, u, []uuid.UUID{w.leader, w.follower, uuid.New()})
		if err != nil || len(held) != 2 || held[w.leader] != (projects.Listing{Visibility: projects.VisibilityPublic, Hidden: true}) ||
			held[w.follower] != (projects.Listing{Visibility: projects.VisibilityPrivate}) {
			t.Errorf("listings: %+v %v", held, err)
		}
		return nil
	})
}

// The module finds the places of its own kind, a page at a time, and no other module's.
func TestAModulesUnitFindsThePlacesOfItsOwnKind(t *testing.T) {
	w := newFormsWorld(t)
	var found []uuid.UUID
	w.do(w.ping, func(ctx context.Context, u *work.Unit) error {
		for after, more := uuid.Nil, true; more; {
			ids, next, again, err := w.x.PlacedIn(ctx, u, thing, after, 1)
			if err != nil {
				return err
			}
			found, after, more = append(found, ids...), next, again
		}
		return nil
	})
	byID := func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) }
	want := []uuid.UUID{w.leader, w.follower}
	slices.SortFunc(found, byID)
	slices.SortFunc(want, byID)
	if !slices.Equal(found, want) {
		t.Errorf("the places of the module's kind: %v, want %v", found, want)
	}
}
