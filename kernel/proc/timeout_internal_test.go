package proc

import (
	"testing"
	"time"
)

func TestShellTimeoutIsCutToTheStatedMaximum(t *testing.T) {
	if MaxTimeout != 10*time.Minute {
		t.Fatalf("the stated maximum is %v", MaxTimeout)
	}
	for in, want := range map[time.Duration]time.Duration{0: 0, time.Second: time.Second, MaxTimeout: MaxTimeout, 1000 * time.Hour: MaxTimeout} {
		if got := cutTimeout(in); got != want {
			t.Errorf("cutTimeout(%v) = %v, want %v", in, got, want)
		}
	}
}
