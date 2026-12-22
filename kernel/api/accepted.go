package api

import (
	"sync"
	"time"
)

// acceptedFor is how long a credential that was accepted is remembered, at least; acceptedMax how many are held at once.
const (
	acceptedFor = 10 * time.Minute
	acceptedMax = 50000
)

// accepted remembers, by their fingerprints, the credentials that were lately accepted, so that the limit on all the refused
// credentials of an address never shuts out one of them: the people of a company, and the Stations of a pool, often share one
// address. Only a credential that was accepted gets in, so nobody can fill it who holds none. It is kept in two halves: the older
// is dropped whole when the newer is full or old.
type accepted struct {
	mu         sync.Mutex
	now, older map[string]struct{}
	since      time.Time
}

func (a *accepted) add(fingerprint string, at time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.now == nil || len(a.now) >= acceptedMax || at.Sub(a.since) >= acceptedFor {
		a.older, a.now, a.since = a.now, map[string]struct{}{}, at
	}
	a.now[fingerprint] = struct{}{}
}

func (a *accepted) has(fingerprint string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, recent := a.now[fingerprint]
	_, before := a.older[fingerprint]
	return recent || before
}
