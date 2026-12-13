package blob

import (
	"math"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
)

// jobOption is an option of the job queue.
type jobOption = jobs.Option

// dedup is the deduplication key of a job: one job of the kind with the key waits at a time.
func dedup(key string) jobOption { return jobs.DedupKey(key) }

// jobRunAt makes a job run at a time.
func jobRunAt(t time.Time) jobOption { return jobs.RunAt(t) }

// unlimitedAttempts makes a job that is never abandoned: it fails and is tried again, with the queue's backoff, until it
// succeeds. The work of this part is recovery (give a reservation back, remove bytes), and a recovery that gave up would leave
// bytes or quota nobody counts.
func unlimitedAttempts() jobOption { return jobs.MaxAttempts(math.MaxInt32) }
