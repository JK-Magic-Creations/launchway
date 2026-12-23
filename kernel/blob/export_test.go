package blob

import (
	"time"

	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// GrowSweep is the sweep's part for growing objects, for a test to see whether it asks for another round at once.
func (s *Service) GrowSweep(ctx context.Context, scope tenancy.Scope) (bool, error) {
	return s.growSweep(ctx, scope)
}

// LongestSliceWait is how long a reservation that finds every slice held waits in all, at the longest: each wait is spread
// between itself and twice itself.
func LongestSliceWait() (longest time.Duration) {
	for wait := firstSliceWait; wait <= lastSliceWait; wait *= 2 {
		longest += 2 * wait
	}
	return longest
}
