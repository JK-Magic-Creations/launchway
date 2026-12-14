package stations

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// registry is a registry whose waiters a test adds by hand, to see who is woken without a wait.
type registry struct {
	*Waiters
	org, pool uuid.UUID
}

func newRegistry() *registry {
	return &registry{Waiters: NewWaiters(WaitLimits{}), org: uuid.New(), pool: uuid.New()}
}

// waiting adds a waiter of the pool with the labels given (in canonical order).
func (r *registry) waiting(labels ...string) *waiter {
	return r.waitingIn(r.org, r.pool, labels...)
}

func (r *registry) waitingIn(org, pool uuid.UUID, labels ...string) *waiter {
	if labels == nil {
		labels = []string{}
	}
	me := &waiter{ch: make(chan struct{}, 1), want: Want{Org: org, Pool: pool, Station: uuid.New(), Labels: labels}}
	me.key = groupKey{poolKey{org, pool}, joinLabels(labels)}
	r.add(me)
	return me
}

func joinLabels(labels []string) string {
	out := ""
	for i, l := range labels {
		if i > 0 {
			out += ","
		}
		out += l
	}
	return out
}

// woke says whether the waiter has a wake waiting, and takes it.
func woke(me *waiter) bool {
	select {
	case <-me.ch:
		return true
	default:
		return false
	}
}

// A wake that comes before the waiter sleeps is kept in its channel, and found when it does.
func TestAWakeBeforeTheWaiterSleepsIsKept(t *testing.T) {
	r := newRegistry()
	me := r.waiting()
	r.Wake(r.org, r.pool, []string{})
	if !woke(me) {
		t.Fatal("the wake was lost")
	}
}

// An item wakes only a waiter that may claim it: of its Organization and pool, with labels that cover the item's.
func TestOnlyStationsThatMayClaimAreWoken(t *testing.T) {
	r := newRegistry()
	plain, gpu := r.waiting("linux"), r.waiting("gpu", "linux")
	otherPool, otherOrg := r.waitingIn(r.org, uuid.New(), "gpu", "linux"), r.waitingIn(uuid.New(), r.pool, "gpu", "linux")
	r.Wake(r.org, r.pool, []string{"gpu"})
	if !woke(gpu) || woke(plain) || woke(otherPool) || woke(otherOrg) {
		t.Fatal("an item woke a Station that may not claim it, or not the one that may")
	}
}

// As many waiters are woken as items are queued, and no more; the longest-waiting first.
func TestWakesAreAsManyAsItemsLongestWaitingFirst(t *testing.T) {
	r := newRegistry()
	first, second, third := r.waiting(), r.waiting(), r.waiting()
	r.Wake(r.org, r.pool, []string{})
	r.Wake(r.org, r.pool, []string{})
	if !woke(first) || !woke(second) || woke(third) {
		t.Fatal("two items did not wake the two longest-waiting Stations alone")
	}
}

// A waiter whose wake found nothing goes to the back of its group and passes the wake on, a bounded number of times.
func TestAFruitlessWakeIsPassedOnAFewTimesAndItsWaiterGoesLast(t *testing.T) {
	r := newRegistry()
	ws := []*waiter{r.waiting(), r.waiting(), r.waiting(), r.waiting(), r.waiting(), r.waiting()}
	r.Wake(r.org, r.pool, []string{})
	passes := 0
	for cur := ws[0]; cur != nil; passes++ {
		if !woke(cur) {
			t.Fatalf("pass %d: the wake did not reach the waiter it was given to", passes)
		}
		r.fruitless(cur, r.take(cur))
		cur = nil
		for _, w := range ws {
			if w.woken {
				cur = w
			}
		}
	}
	if passes != 1+r.Limits().Hops {
		t.Fatalf("the wake was looked at %d times, want %d", passes, 1+r.Limits().Hops)
	}
	r.Wake(r.org, r.pool, []string{})
	if !woke(ws[4]) {
		t.Fatal("a waiter that was asked already was woken before one that was not")
	}
}

// The sweep wakes one waiter of each kind, so a kind the items' wakes missed is still found.
func TestTheSweepWakesOneOfEachKind(t *testing.T) {
	r := newRegistry()
	a1, a2, b1, c1 := r.waiting(), r.waiting(), r.waiting("gpu"), r.waitingIn(uuid.New(), uuid.New())
	r.Sweep()
	if !woke(a1) || woke(a2) || !woke(b1) || !woke(c1) {
		t.Fatal("the sweep did not wake exactly one of each kind")
	}
}

// A waiter that leaves with a wake it did not act on hands it to another, so it is not lost.
func TestAWakeOfAWaiterThatLeftGoesToAnother(t *testing.T) {
	r := newRegistry()
	gone, next := r.waiting(), r.waiting()
	r.Wake(r.org, r.pool, []string{})
	r.remove(gone)
	if !woke(next) || r.Waiting() != 1 {
		t.Fatal("the wake of a waiter that left was lost")
	}
}

// A sweep's wake that found work goes on to the next waiter of the group, so that work the wakes missed drains at the speed of the
// claims; an item's wake that found its item goes no further.
func TestASweepsWakeThatFoundWorkGoesOnToTheNext(t *testing.T) {
	found := func(context.Context) ([]Claim, error) { return []Claim{{Item: uuid.New()}}, nil }
	r := newRegistry()
	first, second := r.waiting(), r.waiting()
	r.Sweep()
	if !woke(first) || woke(second) {
		t.Fatal("the sweep woke the wrong waiter")
	}
	if _, err := r.woken(t.Context(), first, found); err != nil || !woke(second) {
		t.Fatalf("a sweep's wake that found work did not go on: %v", err)
	}
	r = newRegistry()
	first, second = r.waiting(), r.waiting()
	r.Wake(r.org, r.pool, []string{})
	if !woke(first) {
		t.Fatal("the item woke no one")
	}
	if _, err := r.woken(t.Context(), first, found); err != nil || woke(second) {
		t.Fatalf("an item's wake that found its item went on: %v", err)
	}
}
