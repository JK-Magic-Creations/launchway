package testresults

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// deadline tells a parser when to stop: the caller's context ends or the time
// limit passes. It only looks every so often.
type deadline struct {
	caller context.Context // the context of the call
	timed  context.Context // the same with the time limit of the parse on it
	limit  time.Duration
	n      int
}

// newDeadline puts the time limit on ctx. The caller of newDeadline calls the function
// returned when the parse is over.
func newDeadline(ctx context.Context, limit time.Duration) (*deadline, context.CancelFunc) {
	timed, cancel := context.WithTimeout(ctx, limit)
	return &deadline{caller: ctx, timed: timed, limit: limit}, cancel
}

// tick is called once per value or line; every 1000 calls it looks.
func (d *deadline) tick() bool {
	d.n++
	if d.n%1000 != 0 {
		return false
	}
	return d.expired()
}

// expired looks now.
func (d *deadline) expired() bool { return d.caller.Err() != nil || d.timed.Err() != nil }

// what says why parsing stopped, as words that fit after "parsing".
func (d *deadline) what() string {
	err := d.caller.Err()
	switch {
	case errors.Is(err, context.Canceled):
		return "was cancelled"
	case err != nil:
		return "stopped at the caller's deadline"
	}
	return "stopped after " + d.limit.String()
}

// stopError is returned when the time ran out before any test results were read.
func (d *deadline) stopError() error {
	if err := d.caller.Err(); err != nil {
		return fmt.Errorf("parsing %s before any test results were read: %w", d.what(), err)
	}
	return fmt.Errorf("parsing %s before any test results were read", d.what())
}
