package proc

import (
	"testing"
	"time"
)

func TestShellTimeoutIsCutToTheStatedMaximum(t *testing.T) {
	if MaxShellTimeout != 10*time.Minute {
		t.Fatalf("the stated maximum is %v", MaxShellTimeout)
	}
	for in, want := range map[time.Duration]time.Duration{0: 0, time.Second: time.Second, MaxShellTimeout: MaxShellTimeout, 1000 * time.Hour: MaxShellTimeout} {
		if got := shellTimeout(in); got != want {
			t.Errorf("shellTimeout(%v) = %v, want %v", in, got, want)
		}
	}
}
