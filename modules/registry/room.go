package registry

import (
	"sync"

	"github.com/google/uuid"
)

// The memory the bodies of manifests being pushed may take on one server, for one Organization of it and for one credential. A manifest is held
// whole while it is checked and written, several times over (as read, as parsed, and sealed), so its sender takes room before a
// byte is read, and one that finds none is told to try again. Senders that are slow hold their room, not the server's memory.
const (
	manifestRoom       = 24 << 20
	manifestRoomPerOrg = 8 << 20
	// One credential has at most half of its Organization's room, so that it cannot shut the others of it out. It holds the
	// largest manifest there is.
	manifestRoomPerCredential = manifestRoomPerOrg / 2
	// leastManifest is what the smallest manifest takes, so that small ones cannot come in any number.
	leastManifest = 64 << 10
)

// room is a number of bytes that requests take and give back.
type room struct {
	mu    sync.Mutex
	taken int64
	held  map[string]int64
	by    map[sender]int64
}

// sender is a credential as it pushes to one Organization.
type sender struct {
	org        string
	credential uuid.UUID
}

func newRoom() *room { return &room{held: map[string]int64{}, by: map[sender]int64{}} }

// enter takes n bytes for the sender, or says there is no room. What it returns gives them back, once.
func (r *room) enter(who sender, n int64) (leave func(), ok bool) {
	n = max(n, leastManifest)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.taken+n > manifestRoom || r.held[who.org]+n > manifestRoomPerOrg || r.by[who]+n > manifestRoomPerCredential {
		return func() {}, false
	}
	r.taken += n
	r.held[who.org] += n
	r.by[who] += n
	return sync.OnceFunc(func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.taken -= n
		if r.held[who.org] -= n; r.held[who.org] == 0 {
			delete(r.held, who.org)
		}
		if r.by[who] -= n; r.by[who] == 0 {
			delete(r.by, who)
		}
	}), true
}
