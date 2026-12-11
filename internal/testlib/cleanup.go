package testlib

import (
	"context"
	"time"
)

// cleanupLimit bounds the work a test does after it ends: a cleanup that hangs must not hold the run.
const cleanupLimit = 30 * time.Second

// CleanupContext returns a context for the work a test does when it ends (dropping what it made). The context of a test
// is cancelled before its cleanups run, so a cleanup cannot use it; this one is fresh and is bounded by a limit. Call the
// returned function when the work is done. It is the one place that makes a root context for tests (see the rule
// root-context in quality/rules.json); production code gets its context from its caller.
func CleanupContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), cleanupLimit)
}
