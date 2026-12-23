package access

import (
	"container/heap"
	"errors"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// errReplaysFull is a request a server cannot take now because it has no room to remember its assertion. It is not a refusal of the
// credential: the API answers that the caller could not be identified and is to try again (503 with Retry-After), and a Station or
// a replica, which would take a refusal to mean that it was revoked, goes on.
var errReplaysFull = errors.New("access: the memory of accepted assertions is full")

// forgetAtOnce is the most expired ids one question drops. It drops them under the lock every request of its kind waits for, and each
// question adds at most one, so what expired together is still forgotten over the questions that follow.
const forgetAtOnce = 64

// replays remembers the ids of the assertions a server accepted, until they expire, to accept each once. The memory is bounded as a
// whole and for each principal (a Station or a replica): one that fills its own share is turned away alone, and the others are served.
// A server keeps one for each kind of credential, so one kind never uses the room of the other. A full memory never forgets an id
// that is still accepted: it takes no new one.
type replays struct {
	mu   sync.Mutex
	seen map[string]struct{}
	per  map[string]int
	// expiry holds what seen holds, the one that expires first at its head, so forgetting costs what has expired and no more: a full
	// memory is not walked on every request.
	expiry expiry
	max    int
	share  int
}

type replay struct {
	until      time.Time
	owner, key string
}

type expiry []replay

func (e expiry) Len() int           { return len(e) }
func (e expiry) Less(i, j int) bool { return e[i].until.Before(e[j].until) }
func (e expiry) Swap(i, j int)      { e[i], e[j] = e[j], e[i] }
func (e *expiry) Push(x any) {
	if r, ok := x.(replay); ok {
		*e = append(*e, r)
	}
}
func (e *expiry) Pop() any {
	old := *e
	last := old[len(old)-1]
	old[len(old)-1] = replay{}
	*e = old[:len(old)-1]
	return last
}

func newReplays(limit, share int) *replays {
	return &replays{seen: map[string]struct{}{}, per: map[string]int{}, max: limit, share: min(max(share, 1), limit)}
}

// admit remembers the id of the principal's assertion until until. One that was admitted before is api.ErrUnauthenticated; with the
// principal at its share or the memory at its limit, after what expired is forgotten, it is errReplaysFull and nothing is kept.
func (r *replays) admit(owner, id string, until, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.forget(now)
	key := owner + "/" + id
	if _, ok := r.seen[key]; ok {
		return api.ErrUnauthenticated
	}
	if r.per[owner] >= r.share || len(r.seen) >= r.max {
		return errReplaysFull
	}
	r.seen[key] = struct{}{}
	r.per[owner]++
	heap.Push(&r.expiry, replay{until: until, owner: owner, key: key})
	return nil
}

// forget drops ids that expired, the oldest first, at most forgetAtOnce of them.
func (r *replays) forget(now time.Time) {
	for dropped := 0; dropped < forgetAtOnce && len(r.expiry) > 0 && !r.expiry[0].until.After(now); dropped++ {
		gone, ok := heap.Pop(&r.expiry).(replay)
		if !ok {
			return
		}
		delete(r.seen, gone.key)
		if r.per[gone.owner]--; r.per[gone.owner] <= 0 {
			delete(r.per, gone.owner)
		}
	}
}
