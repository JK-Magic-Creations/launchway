package api

import "sync"

// slotHold is what a request holds against the caps on streams: one release function for each cap it was counted against.
// It is one resource with one owner. Slots are added the moment they are taken, so no path of the request can lose one;
// Release gives them all back, once, from any path; and a slot added after the hold was released is given back at once, so a step
// that outlives its request cannot leak.
type slotHold struct {
	mu       sync.Mutex
	releases []func()
	released bool
	retained bool
}

// add counts a slot as held. When the hold is already released the slot is given back at once and add returns false.
func (h *slotHold) add(release func()) bool {
	h.mu.Lock()
	if h.released {
		h.mu.Unlock()
		release()
		return false
	}
	h.releases = append(h.releases, release)
	h.mu.Unlock()
	return true
}

// retain says that the stream took the slots over: Abandon no longer gives them back, and the stream's handler does by Release.
func (h *slotHold) retain() {
	h.mu.Lock()
	h.retained = true
	h.mu.Unlock()
}

// Abandon gives the slots back unless a stream took them over. It is deferred where the hold is made.
func (h *slotHold) Abandon() {
	h.mu.Lock()
	keep := h.retained
	h.mu.Unlock()
	if !keep {
		h.Release()
	}
}

// Release gives every slot back. It is safe to call again.
func (h *slotHold) Release() {
	h.mu.Lock()
	if h.released {
		h.mu.Unlock()
		return
	}
	h.released = true
	rel := h.releases
	h.releases = nil
	h.mu.Unlock()
	for _, r := range rel {
		r()
	}
}
