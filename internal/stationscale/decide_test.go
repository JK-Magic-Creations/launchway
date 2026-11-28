package stationscale

import (
	"testing"
	"time"
)

func TestDecide(t *testing.T) {
	cases := []struct {
		name                                     string
		queued, busy, current, lo, hi, peak, out int
		leases, conc                             int
	}{
		{"idle at the minimum", 0, 0, 2, 2, 10, 2, 2, 0, 0},
		{"work arrives: up at once", 5, 2, 2, 2, 10, 7, 7, 0, 0},
		{"up is capped by the maximum", 50, 4, 4, 2, 10, 10, 10, 0, 0},
		{"below the minimum comes up", 0, 0, 0, 2, 10, 2, 2, 0, 0},
		{"quiet but inside the window: hold", 0, 1, 7, 2, 10, 7, 7, 0, 0},
		{"quiet for the window: down to the minimum", 0, 0, 7, 2, 10, 2, 2, 0, 0},
		{"down stops at the busy Stations", 0, 5, 9, 2, 10, 3, 5, 0, 0},
		{"down follows the peak, not the dip", 1, 1, 8, 2, 10, 5, 5, 0, 0},
		{"above the maximum comes down to it", 0, 0, 14, 2, 10, 14, 10, 0, 0},
		{"above the maximum keeps busy Stations", 0, 12, 14, 2, 10, 2, 12, 0, 0},
		{"min equals max", 9, 1, 3, 3, 3, 3, 3, 0, 0},
		{"exactly enough", 2, 3, 5, 2, 10, 5, 5, 0, 0},
		{"waiting steps are divided by the concurrency", 8, 1, 1, 1, 10, 5, 5, 2, 2},
		{"busy Stations with free slots take the waiting steps", 2, 3, 3, 1, 10, 3, 3, 3, 2},
		{"concurrency rounds up", 3, 0, 1, 1, 10, 2, 2, 0, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Decide(Input{Queued: c.queued, Busy: c.busy, Current: c.current, Min: c.lo, Max: c.hi, Peak: c.peak, Leases: c.leases, Concurrency: c.conc})
			if got.Desired != c.out || got.Reason == "" {
				t.Fatalf("Decide = %+v, want %d with a reason", got, c.out)
			}
		})
	}
}

func TestWindowPeak(t *testing.T) {
	w := Window{Span: 5 * time.Minute}
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		at   time.Duration
		want int
		peak int
	}{{0, 8, 8}, {time.Minute, 2, 8}, {4 * time.Minute, 2, 8}, {6 * time.Minute, 2, 2}} {
		if got := w.Add(t0.Add(c.at), c.want); got != c.peak {
			t.Fatalf("at %v peak = %d, want %d", c.at, got, c.peak)
		}
	}
}
