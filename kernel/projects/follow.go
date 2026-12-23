package projects

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/projects/internal/projectsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// MaxFollowers is the most resources one move takes along: the most pipelines an Organization may be allowed.
const MaxFollowers = 10000

// ErrTooManyFollowers means that more resources follow one than a move can take along.
var ErrTooManyFollowers = errors.New("projects: too many resources follow this one to move it")

// Placement says where a resource of a module goes and what it follows.
type Placement struct {
	// Project is the Project it goes in. None means the Project of the resource it follows, or the default Project when it follows
	// none or that one has no place yet.
	Project uuid.UUID
	// Follows is the resource it follows: a move of that one takes it along. None means it follows nothing. A resource placed in
	// a Project other than that of the one it follows is not taken along until a person moves it beside it.
	Follows    uuid.UUID
	Visibility string
}

// PlaceFollowing is Place for a resource that may follow another.
func (s *Service) PlaceFollowing(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, module, kind string, id uuid.UUID, p Placement) (Resource, error) {
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	leads, err := s.leaderProject(ctx, q, org, p.Follows)
	if err != nil {
		return Resource{}, err
	}
	project := p.Project
	if project == uuid.Nil {
		project = leads
	}
	r, err := s.Place(ctx, tx, scope, module, kind, id, project, p.Visibility)
	if err != nil {
		return Resource{}, err
	}
	return r, s.setFollows(ctx, q, org, id, p.Follows, project == leads)
}

// Follow changes what a resource of the module follows, none included. One that is following goes to the Project of the one it
// follows now.
func (s *Service) Follow(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, module, kind string, id, leader uuid.UUID) error {
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	leads, err := s.leaderProject(ctx, q, org, leader)
	if err != nil {
		return err
	}
	r, full, err := s.owned(ctx, q, org, module, kind, id)
	if err != nil {
		return err
	}
	f, err := q.GetFollows(ctx, projectsdb.GetFollowsParams{OrgID: org, ID: id})
	if err != nil {
		return err
	}
	// One that a person put elsewhere, and that followed something then, stays there.
	following := f.IsFollowing
	if following && leader != uuid.Nil && leads != r.ProjectID {
		if _, err = s.moveResource(ctx, tx, scope, r, full, leads); err != nil {
			return err
		}
	}
	return s.setFollows(ctx, q, org, id, leader, following)
}

// leaderProject is the Project of the resource another follows, locked against a move; the default Project when there is none to
// follow or it has no place yet.
func (*Service) leaderProject(ctx context.Context, q *projectsdb.Queries, org, leader uuid.UUID) (uuid.UUID, error) {
	if leader == uuid.Nil {
		return DefaultID(org), nil
	}
	project, err := q.LeaderProject(ctx, projectsdb.LeaderProjectParams{OrgID: org, ID: leader})
	if tenancy.IsNoRows(err) {
		return DefaultID(org), nil
	}
	return project, err
}

func (s *Service) setFollows(ctx context.Context, q *projectsdb.Queries, org, id, leader uuid.UUID, following bool) error {
	var follows *uuid.UUID
	if leader != uuid.Nil {
		follows = &leader
	}
	return q.SetFollows(ctx, projectsdb.SetFollowsParams{FollowsID: follows, IsFollowing: following, Now: s.now(), OrgID: org, ID: id})
}

// takeAlong moves the resources that follow one that was moved to the Project to. One that is frozen where it is stays there.
func (s *Service) takeAlong(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, leader, to uuid.UUID) error {
	org := scope.Organization().ID()
	rows, err := projectsdb.New(tx).LockFollowers(ctx, projectsdb.LockFollowersParams{OrgID: org, FollowsID: &leader, RowLimit: MaxFollowers + 1})
	if err != nil {
		return err
	}
	if len(rows) > MaxFollowers {
		return ErrTooManyFollowers
	}
	for _, row := range rows {
		from := row.ProjectID
		if from == to {
			continue
		}
		r := projectsdb.GetResourceRow(row)
		if _, err = s.moveResource(ctx, tx, scope, r, r.KindName, to); err != nil {
			return fmt.Errorf("move what follows: %w", err)
		}
		if err = s.resourceMoved(ctx, tx, org, r.ID, r.KindName, from, to); err != nil {
			return err
		}
	}
	return nil
}
