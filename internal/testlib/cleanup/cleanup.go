// Package cleanup makes the context for the work a test does when it ends. It is the one package of the test helpers that
// makes a root context (see the rule root-context in quality/rules.json).
package cleanup

import (
	"context"
	"time"
)

// cleanupLimit bounds the work a test does after it ends: a cleanup that hangs must not hold the run.
const cleanupLimit = 30 * time.Second

// Context returns a context for the work a test does when it ends (dropping what it made). The context of a test
// is cancelled before its cleanups run, so a cleanup cannot use it; this one is fresh and is bounded by a limit. Call the
// returned function when the work is done. It is the one place that makes a root context for tests ; production code gets its context from its caller.
func Context() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), cleanupLimit)
}
