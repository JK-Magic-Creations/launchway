//go:build !linux

package proc

import (
	"context"
	"fmt"
)

// runStream refuses after the portable command validation. The no-reuse guarantee needs Linux pidfds and waitid(WNOWAIT).
func runStream(_ context.Context, c StreamCommand) (StreamResult, error) {
	return StreamResult{}, fmt.Errorf("run %s: %w", c.Program, ErrNoGroup)
}
