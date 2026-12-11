package clock_test

import (
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/internal/clock"
)

func TestSystemClockTellsTheTime(t *testing.T) {
	if d := time.Since(clock.System().Now()); d < 0 || d > time.Minute {
		t.Fatalf("the system clock is %v off", d)
	}
}

func TestFixedClockMovesOnlyWhenTold(t *testing.T) {
	c := &clock.Fixed{T: time.Unix(100, 0)}
	if !c.Now().Equal(time.Unix(100, 0)) {
		t.Fatal("the clock moved by itself")
	}
	c.Advance(time.Second)
	if !c.Now().Equal(time.Unix(101, 0)) {
		t.Fatal("the clock did not advance")
	}
}
