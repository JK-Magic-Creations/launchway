// Package clock is the one place the program reads the time. Code that needs the time takes a Clock, so a test can give
// it a clock that moves when the test says.
package clock

import "time"

// Clock tells the time.
type Clock interface {
	Now() time.Time
}

type system struct{}

func (system) Now() time.Time { return time.Now() }

// System is the clock of the machine.
func System() Clock { return system{} }

// Fixed is a clock that moves only when it is told to: for tests.
type Fixed struct{ T time.Time }

// Now is the time the clock stands at.
func (f *Fixed) Now() time.Time { return f.T }

// Advance moves the clock on.
func (f *Fixed) Advance(d time.Duration) { f.T = f.T.Add(d) }
