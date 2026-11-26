package load

import (
	"testing"
	"time"
)

func TestTrackerFirstLeaseWhateverTheOrder(t *testing.T) {
	tr := NewTracker()
	t0 := time.Now()
	tr.Asked("a", t0)
	tr.Leased("a", t0.Add(100*time.Millisecond))
	// The Station was quicker than the answer to the request.
	tr.Leased("b", t0.Add(200*time.Millisecond))
	tr.Asked("b", t0.Add(50*time.Millisecond))
	d := tr.FirstLease.Dist()
	if d.Count != 2 || d.Min != 100 || d.Max != 150 {
		t.Fatalf("%+v", d)
	}
}

func TestTrackerQueueWaitIsFromTheStepBefore(t *testing.T) {
	tr := NewTracker()
	t0 := time.Now()
	tr.Leased("a", t0)
	tr.Finished("a", t0.Add(time.Second))
	tr.Leased("a", t0.Add(time.Second+30*time.Millisecond))
	d := tr.QueueWait.Dist()
	if d.Count != 1 || d.Max != 30 {
		t.Fatalf("%+v", d)
	}
	if tr.StepsLeased.Load() != 2 || tr.StepsFinished.Load() != 1 {
		t.Fatal("counters")
	}
}
