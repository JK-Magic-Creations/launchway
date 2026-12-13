// Package wait is the one place that waits. Every wait names its reason and ends when
// its context ends, so shutdown and deadlines are never held up by a sleeping
// goroutine, and a wait with no stated reason is refused. The random spread that
// keeps retries from arriving together is made here too.
//
// Periodic work that is not a retry (the heartbeat of a stream) uses Every. Its shape cannot express a retry: the function it runs
// returns nothing, the period is fixed and a run that outlasts the period makes the missed ticks be skipped. A loop that waits
// and tries again after a failure uses For, Backoff and Jitter, in the code that is allowed to, or is a job.
package wait

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"time"
)

// ErrNoReason is returned by For when it is given no reason.
var ErrNoReason = errors.New("wait: a wait needs a reason")

// For waits for d, or until ctx ends, whichever is first. The reason says what the
// wait is for, in plain words, and appears in the error when the wait is cut short.
// It returns nil after the full wait; a context that has ended returns its error even
// when d is zero.
func For(ctx context.Context, reason string, d time.Duration) error {
	if reason == "" {
		return ErrNoReason
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("wait for %s: %w", reason, err)
	}
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("wait for %s: %w", reason, ctx.Err())
	case <-timer.C:
		return nil
	}
}

// Backoff is the delay before retry number attempt (the first retry is attempt 1):
// base doubled for each earlier attempt, never above limit.
func Backoff(attempt int, base, limit time.Duration) time.Duration {
	if attempt < 1 || base <= 0 {
		return 0
	}
	d := base
	for i := 1; i < attempt && d < limit; i++ {
		d *= 2
	}
	return min(d, limit)
}

// Jitter spreads d between half of it and all of it, so that many callers that failed
// together do not retry together. A failure to read random bytes leaves d unchanged:
// waiting the full time is always safe.
func Jitter(d time.Duration) time.Duration {
	if d < 2 {
		return d
	}
	half := d / 2
	n, err := rand.Int(rand.Reader, big.NewInt(int64(half)+1))
	if err != nil {
		return d
	}
	return half + time.Duration(n.Int64())
}
