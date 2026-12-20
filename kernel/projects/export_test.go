package projects

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects/internal/projectsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// ErrStopSchedule is what the backfill ends with, for the tests.
var ErrStopSchedule = jobs.ErrStopSchedule

// BackfillJob runs the backfill job's handler on a unit.
func BackfillJob(ctx context.Context, s *Service, u *work.Unit) error {
	return s.backfillJob(ctx, u, nil)
}

// MoveFromStale moves a resource as a caller does that read it when it was in the Project from, and moves it after it has gone
// elsewhere: the move must find it gone.
func MoveFromStale(ctx context.Context, s *Service, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, kind string, from, to uuid.UUID) error {
	_, err := s.moveResource(ctx, tx, scope, projectsdb.GetResourceRow{ID: id, KindName: kind, ProjectID: from}, kind, to)
	return err
}
