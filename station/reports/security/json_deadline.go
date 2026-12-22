package security

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// jsonDeadline tells a parser when to stop: the caller's context ends or the time
// limit passes. It only looks every so often.
type jsonDeadline struct {
	caller context.Context // the context of the call
	timed  context.Context // the same with the time limit of the parse on it
	limit  time.Duration
	n      int
}

// newJSONDeadline puts the time limit on ctx. The caller of newJSONDeadline calls the function
// returned when the parse is over.
func newJSONDeadline(ctx context.Context, limit time.Duration) (*jsonDeadline, context.CancelFunc) {
	timed, cancel := context.WithTimeout(ctx, limit)
	return &jsonDeadline{caller: ctx, timed: timed, limit: limit}, cancel
}

// Tick is called once per value or line; every 1000 calls it looks.
func (d *jsonDeadline) Tick() bool {
	d.n++
	if d.n%1000 != 0 {
		return false
	}
	return d.Expired()
}

// Expired looks now.
func (d *jsonDeadline) Expired() bool { return d.caller.Err() != nil || d.timed.Err() != nil }

// What says why parsing stopped, as words that fit after "parsing".
func (d *jsonDeadline) What() string {
	err := d.caller.Err()
	switch {
	case errors.Is(err, context.Canceled):
		return "was cancelled"
	case err != nil:
		return "stopped at the caller's deadline"
	}
	return "stopped after " + d.limit.String()
}

// StopError is returned when the time ran out before anything was read.
// what names the things not read, such as "results".
func (d *jsonDeadline) StopError(what string) error {
	if err := d.caller.Err(); err != nil {
		return fmt.Errorf("parsing %s before any %s were read: %w", d.What(), what, err)
	}
	return fmt.Errorf("parsing %s before any %s were read", d.What(), what)
}
