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

// What a module does in its unit of work with a resource that follows another, and with who may read it: a follower goes where its
// leader is, what the module holds of its readers is carried to the register, an Organization that had public resources keeps them
// public, and the module finds the places of its own kind and no others.
func TestAModulesUnitFormsKeepFollowersReadersAndPlaces(t *testing.T) {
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
	scope := wall.NewOrganization(t, cell, "projects-forms")
	ctx := actortest.User(context.Background(), person, uuid.New())
	ping := worktest.Units{Module: pingModule, Recorder: mem, Checker: wall.Checker(t, cell)}
	pong := worktest.Units{Module: otherModule, Recorder: mem, Checker: ping.Checker}
	x := svc.Units()
	do := func(units worktest.Units, fn func(ctx context.Context, u *work.Unit) error) {
		t.Helper()
		if err := units.Do(ctx, scope, false, fn); err != nil {
			t.Fatal(err)
		}
	}
	var folder projects.Project
	if err := mem.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		folder, err = svc.Create(ctx, tx, scope, uuid.Nil, "folder")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	home := projects.DefaultID(scope.Organization().ID())
	leader, follower, ball := uuid.New(), uuid.New(), uuid.New()
	do(ping, func(ctx context.Context, u *work.Unit) error {
		if _, err := x.PlaceIn(ctx, u, thing, leader, folder.ID, projects.VisibilityPrivate); err != nil {
			return err
		}
		r, err := x.PlaceFollowingIn(ctx, u, thing, follower, projects.Placement{Follows: leader, Visibility: projects.VisibilityPrivate})
		if err == nil && r.Project != folder.ID {
			t.Errorf("a follower with no Project of its own is in %v, not its leader's", r.Project)
		}
		return err
	})
	do(pong, func(ctx context.Context, u *work.Unit) error {
		_, err := x.PlaceIn(ctx, u, other, ball, home, projects.VisibilityPrivate)
		return err
	})
	do(ping, func(ctx context.Context, u *work.Unit) error {
		allowed, err := x.AllowsPublicIn(ctx, u)
		if err != nil || allowed {
			t.Errorf("an Organization that said nothing allows public: %t %v", allowed, err)
		}
		if err := x.CarryIn(ctx, u, thing, leader, projects.Listing{Visibility: projects.VisibilityPublic, Hidden: true}); err != nil {
			return err
		}
		if err := x.CarryPublicIn(ctx, u, 1); err != nil {
			return err
		}
		// The follower is told to follow nothing: it stays where it is. (The unit records the changes above with it.)
		if err := x.FollowIn(ctx, u, thing, follower, uuid.Nil); err != nil {
			return err
		}
		if allowed, err = x.AllowsPublicIn(ctx, u); err != nil || !allowed {
			t.Errorf("after the upgrade found a public one: %t %v", allowed, err)
		}
		held, err := x.ListingsIn(ctx, u, []uuid.UUID{leader, follower, uuid.New()})
		want := map[uuid.UUID]projects.Listing{leader: {Visibility: projects.VisibilityPublic, Hidden: true}, follower: {Visibility: projects.VisibilityPrivate}}
		if err != nil || len(held) != 2 || held[leader] != want[leader] || held[follower] != want[follower] {
			t.Errorf("listings: %+v %v", held, err)
		}
		return nil
	})

	var found []uuid.UUID
	do(ping, func(ctx context.Context, u *work.Unit) error {
		for after, more := uuid.Nil, true; more; {
			ids, next, again, err := x.PlacedIn(ctx, u, thing, after, 1)
			if err != nil {
				return err
			}
			found, after, more = append(found, ids...), next, again
		}
		return nil
	})
	slices.SortFunc(found, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	want := []uuid.UUID{leader, follower}
	slices.SortFunc(want, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	if !slices.Equal(found, want) {
		t.Errorf("the places of the module's kind: %v, want %v", found, want)
	}
}
