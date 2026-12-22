package blob

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// GrowSweep is the sweep's part for growing objects, for a test to see whether it asks for another round at once.
func (s *Service) GrowSweep(ctx context.Context, scope tenancy.Scope) (bool, error) {
	return s.growSweep(ctx, scope)
}
