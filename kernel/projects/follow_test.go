package projects_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// following is a world with a leader (a thing) and a follower (a ball) placed in the default Project, and two other Projects.
type following struct {
	*world
	leader, follower uuid.UUID
	left, right      uuid.UUID
}

func newFollowing(t *testing.T) *following {
	t.Helper()
	w := newWorld(t)
	f := &following{world: w, leader: uuid.New(), follower: uuid.New(), left: w.create(w.a, uuid.Nil, "left").ID, right: w.create(w.a, uuid.Nil, "right").ID}
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		if _, err := w.svc.Place(ctx, tx, w.a, pingModule, thing, f.leader, projects.DefaultID(w.a.Organization().ID()), projects.VisibilityOrganization); err != nil {
			return err
		}
		_, err := w.svc.PlaceFollowing(ctx, tx, w.a, otherModule, other, f.follower, projects.Placement{Follows: f.leader, Visibility: projects.VisibilityOrganization})
		return err
	})
	return f
}

// lives fails the test unless the resource lives in the Project.
func (f *following) lives(id, project uuid.UUID) {
	f.t.Helper()
	f.must(f.a, func(ctx context.Context, tx tenancy.Tx) error {
		r, err := f.svc.Resource(ctx, tx, f.a, id)
		if err != nil {
			return err
		}
		if r.Project != project {
			f.t.Errorf("the resource lives in %s, not in %s", r.Project, project)
		}
		return nil
	})
}

// moveByHand moves a resource as a person does.
func (f *following) moveByHand(id, from, to uuid.UUID) {
	f.t.Helper()
	f.must(f.a, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := f.svc.MoveResourceOf(ctx, tx, f.a, from, id, to)
		return err
	})
}

func TestAResourceGoesWhereTheOneItFollowsIsMoved(t *testing.T) {
	f := newFollowing(t)
	home := projects.DefaultID(f.a.Organization().ID())
	f.lives(f.follower, home)
	f.moveByHand(f.leader, home, f.left)
	f.lives(f.follower, f.left)

	// Put elsewhere by a person, it stays there.
	f.moveByHand(f.follower, f.left, f.right)
	f.moveByHand(f.leader, f.left, home)
	f.lives(f.follower, f.right)

	// Put beside it again, it follows again.
	f.moveByHand(f.follower, f.right, home)
	f.moveByHand(f.leader, home, f.left)
	f.lives(f.follower, f.left)
}

func TestAResourceMadeElsewhereThanItsLeaderStaysThere(t *testing.T) {
	f := newFollowing(t)
	home, apart := projects.DefaultID(f.a.Organization().ID()), uuid.New()
	f.must(f.a, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := f.svc.PlaceFollowing(ctx, tx, f.a, otherModule, other, apart, projects.Placement{Project: f.right, Follows: f.leader, Visibility: projects.VisibilityOrganization})
		return err
	})
	f.moveByHand(f.leader, home, f.left)
	f.lives(apart, f.right)
	f.lives(f.follower, f.left)
}

func TestAResourceWhoseLeaderIsRemovedStaysAndFollowsNothing(t *testing.T) {
	f := newFollowing(t)
	home := projects.DefaultID(f.a.Organization().ID())
	f.must(f.a, func(ctx context.Context, tx tenancy.Tx) error {
		return f.svc.Remove(ctx, tx, f.a, pingModule, thing, f.leader)
	})
	f.lives(f.follower, home)
	// Following another, it goes to that one.
	next := uuid.New()
	f.must(f.a, func(ctx context.Context, tx tenancy.Tx) error {
		if _, err := f.svc.Place(ctx, tx, f.a, pingModule, thing, next, f.right, projects.VisibilityOrganization); err != nil {
			return err
		}
		return f.svc.Follow(ctx, tx, f.a, otherModule, other, f.follower, next)
	})
	f.lives(f.follower, f.right)
}

func TestAnOrganizationCannotFollowOrMoveWithAnothersResource(t *testing.T) {
	f := newFollowing(t)
	theirs := uuid.New()
	home := projects.DefaultID(f.b.Organization().ID())
	f.must(f.b, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := f.svc.PlaceFollowing(ctx, tx, f.b, otherModule, other, theirs, projects.Placement{Follows: f.leader, Visibility: projects.VisibilityOrganization})
		return err
	})
	f.moveByHand(f.leader, projects.DefaultID(f.a.Organization().ID()), f.left)
	err := f.in(f.b, func(ctx context.Context, tx tenancy.Tx) error {
		r, gerr := f.svc.Resource(ctx, tx, f.b, theirs)
		if gerr == nil && r.Project != home {
			t.Errorf("the resource of the other Organization moved to %s", r.Project)
		}
		return gerr
	})
	if err != nil {
		t.Fatal(err)
	}
	err = f.in(f.b, func(ctx context.Context, tx tenancy.Tx) error {
		_, merr := f.svc.MoveResourceOf(ctx, tx, f.b, home, f.follower, f.left)
		return merr
	})
	if !errors.Is(err, projects.ErrNotFound) {
		t.Errorf("moving another Organization's resource answered %v", err)
	}
}
