package role

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

// turns is the one place in which a snapshot is made, given to the Organizations in the order in which they first asked for it while
// it was taken. One that is told it is busy keeps its turn while it asks again, so that no Organization that asks again at once
// keeps the place to itself.
type turns struct {
	mu      sync.Mutex
	taken   bool
	waiting []turn
}

// turn is an Organization that waits: when it asked last.
type turn struct {
	org   uuid.UUID
	asked time.Time
}

// turnKept is how long a turn is kept for an Organization that does not ask again. It is longer than the time a caller is told to
// wait.
const turnKept = 30 * time.Second

// enter takes the place for the Organization, or says it is busy. What it returns gives the place back, once.
func (t *turns) enter(org uuid.UUID, now time.Time) (leave func(), ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	kept := t.waiting[:0]
	mine := -1
	for _, w := range t.waiting {
		if w.org == org {
			mine, w.asked = len(kept), now
		} else if now.Sub(w.asked) > turnKept {
			continue
		}
		kept = append(kept, w)
	}
	t.waiting = kept
	first := len(t.waiting) == 0 || mine == 0
	if t.taken || !first {
		if mine < 0 {
			t.waiting = append(t.waiting, turn{org, now})
		}
		return func() {}, false
	}
	if mine == 0 {
		t.waiting = t.waiting[1:]
	}
	t.taken = true
	return sync.OnceFunc(func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.taken = false
	}), true
}
