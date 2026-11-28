// Package stationscale is the built-in Station pool autoscaler: for each configured pool it reads
// how many steps wait and how many Stations are busy, and sets the replica count of the Deployment
// or StatefulSet that runs the pool's Stations, through the Kubernetes scale subresource only.
package stationscale

import (
	"fmt"
	"time"
)

// Input is what one decision knows about one pool.
type Input struct {
	Queued      int // steps waiting for a new Station
	Busy        int // Stations holding a step
	Leases      int // steps Stations hold
	Concurrency int // steps one Station takes at once (at least 1)
	Current     int // replicas now
	Min         int
	Max         int
	// Peak is the largest wanted count seen over the stable window, this tick included. Scaling
	// down follows the peak, so a short lull never removes Stations a burst will need again.
	Peak int
}

// Decision is the replica count to set and why.
type Decision struct {
	Desired int
	Reason  string
}

// Want is the count the work alone asks for: enough Stations for every step that is running and every
// step that waits, at the Stations' concurrency, and never fewer than the Stations that are busy; held
// between the pool's minimum and maximum. It is the formula of the event-driven option too:
// (waiting + running) / concurrency, rounded up.
func Want(queued, busy, leases, concurrency, lo, hi int) int {
	concurrency = max(concurrency, 1)
	need := (queued + max(leases, busy) + concurrency - 1) / concurrency
	return min(max(busy, need, lo), hi)
}

// Decide applies the rules. Up is immediate. Down follows the stable window's peak and never goes
// below the Stations that are busy, so no step is cut off by a scale-in. The maximum caps every
// scale-up; the only count above it that Decide leaves is the Stations still working.
func Decide(in Input) Decision {
	want := Want(in.Queued, in.Busy, in.Leases, in.Concurrency, in.Min, in.Max)
	switch {
	case want > in.Current:
		return Decision{want, fmt.Sprintf("scaling up: %d busy and %d waiting steps need %d Stations", in.Busy, in.Queued, want)}
	case want == in.Current && in.Current >= in.Min && in.Current <= in.Max:
		return Decision{in.Current, "steady"}
	}
	// The pool is larger than the work (or outside its limits): come down, but only as far as the
	// window's peak, the busy Stations and the minimum allow.
	target := max(in.Peak, want, in.Min)
	target = min(target, in.Max)
	if target < in.Busy {
		target = min(in.Busy, in.Current)
	}
	switch {
	case target >= in.Current:
		if in.Current > want {
			return Decision{in.Current, fmt.Sprintf("holding %d Stations: the last stable window needed up to %d", in.Current, target)}
		}
		return Decision{in.Current, "steady"}
	case target == in.Busy && in.Busy > in.Min && in.Busy > want:
		return Decision{target, fmt.Sprintf("scaling down to the %d busy Stations", in.Busy)}
	}
	return Decision{target, fmt.Sprintf("scaling down: the window's peak need was %d", target)}
}

// Window remembers the wanted counts of the last span, to give Decide its peak.
type Window struct {
	Span    time.Duration
	samples []sample
}

type sample struct {
	at   time.Time
	want int
}

// Add records a wanted count and returns the peak of the span ending now.
func (w *Window) Add(now time.Time, want int) int {
	w.samples = append(w.samples, sample{now, want})
	keep := 0
	for keep < len(w.samples)-1 && now.Sub(w.samples[keep].at) > w.Span {
		keep++
	}
	w.samples = w.samples[keep:]
	peak := 0
	for _, s := range w.samples {
		peak = max(peak, s.want)
	}
	return peak
}
