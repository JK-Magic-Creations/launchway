package jobs_test

import (
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
)

// The wait before a retry doubles up to its limit, and is spread over the upper half so that work that failed together does not
// come back together.
func TestARetryWaitsBetweenHalfAndAllOfItsDoubledDelay(t *testing.T) {
	for attempt, full := range map[int]time.Duration{1: time.Second, 2: 2 * time.Second, 4: 8 * time.Second, 30: time.Minute} {
		seen := map[time.Duration]bool{}
		for range 50 {
			d := jobs.RetryDelay(attempt, time.Second, time.Minute)
			if d < full/2 || d > full {
				t.Fatalf("attempt %d waits %v, not between %v and %v", attempt, d, full/2, full)
			}
			seen[d] = true
		}
		if len(seen) < 2 {
			t.Errorf("attempt %d always waits the same", attempt)
		}
	}
}
