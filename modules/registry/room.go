package registry

import "sync"

// The memory the bodies of manifests being pushed may take on one server, and for one Organization of it. A manifest is held
// whole while it is checked and written, several times over (as read, as parsed, and sealed), so its sender takes room before a
// byte is read, and one that finds none is told to try again. Senders that are slow hold their room, not the server's memory.
const (
	manifestRoom       = 24 << 20
	manifestRoomPerOrg = 8 << 20
	// leastManifest is what the smallest manifest takes, so that small ones cannot come in any number.
	leastManifest = 64 << 10
)

// room is a number of bytes that requests take and give back.
type room struct {
	mu    sync.Mutex
	taken int64
	held  map[string]int64
}

func newRoom() *room { return &room{held: map[string]int64{}} }

// enter takes n bytes for the Organization, or says there is no room. What it returns gives them back, once.
func (r *room) enter(org string, n int64) (leave func(), ok bool) {
	n = max(n, leastManifest)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.taken+n > manifestRoom || r.held[org]+n > manifestRoomPerOrg {
		return func() {}, false
	}
	r.taken += n
	r.held[org] += n
	return sync.OnceFunc(func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.taken -= n
		if r.held[org] -= n; r.held[org] == 0 {
			delete(r.held, org)
		}
	}), true
}
