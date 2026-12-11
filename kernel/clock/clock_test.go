package clock_test

import (
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

var start = time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)

func TestFakeHoldsStillUntilMoved(t *testing.T) {
	f := clock.NewFake(start)
	if !f.Now().Equal(start) {
		t.Fatalf("now %v, want %v", f.Now(), start)
	}
	f.Advance(time.Minute)
	if got := f.Since(start); got != time.Minute {
		t.Fatalf("since %v, want 1m", got)
	}
	if got := f.Until(start.Add(time.Hour)); got != 59*time.Minute {
		t.Fatalf("until %v, want 59m", got)
	}
	f.Set(start)
	if !f.Now().Equal(start) {
		t.Fatalf("after Set, now %v", f.Now())
	}
}

func TestRealClockIsNearTheMachineTime(t *testing.T) {
	c := clock.Real()
	now := c.Now()
	if d := c.Since(now); d < 0 || d > time.Minute {
		t.Fatalf("since a moment ago was %v", d)
	}
	if d := c.Until(now.Add(time.Hour)); d <= 0 || d > time.Hour {
		t.Fatalf("until an hour ahead was %v", d)
	}
}

func TestSurfaceIsPinned(t *testing.T) {
	testlib.PinSurface(t, ".", []string{
		"Clock", "Clock.Now", "Clock.Since", "Clock.Until", "Real",
		"Fake", "Fake.Advance", "Fake.Now", "Fake.Set", "Fake.Since", "Fake.Until", "NewFake",
	})
}
