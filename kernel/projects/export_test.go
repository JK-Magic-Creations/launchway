package projects

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// ErrStopSchedule is what the backfill ends with, for the tests.
var ErrStopSchedule = jobs.ErrStopSchedule

// BackfillJob runs the backfill job's handler on a unit.
func BackfillJob(ctx context.Context, s *Service, u *work.Unit) error {
	return s.backfillJob(ctx, u, nil)
}
