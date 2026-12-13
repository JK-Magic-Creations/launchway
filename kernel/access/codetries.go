package access

import (
	"sync"
	"time"
)

// codeAddresses is how many addresses the memory of code tries holds. An address whose tries have all come back is forgotten
// first; when every place holds an address still slowed, a try from a new address is refused uncompared, which fails closed.
const codeAddresses = 4096

// addressTries slows the tries of host codes address by address, in the memory of one server: an address has CodeTriesFree
// tries, and one more comes back each CodeAddressEvery. A try it refuses is never compared, never touches the database and is
// counted with the other refused steps, not written to the trail one by one.
type addressTries struct {
	mu    sync.Mutex
	tries map[string]bucket
}

// bucket is the tries an address has left at a moment.
type bucket struct {
	left float64
	at   time.Time
}

func newAddressTries() *addressTries { return &addressTries{tries: map[string]bucket{}} }

// take spends one try of the address at now, if it has one.
func (a *addressTries) take(address string, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	b, known := a.tries[address]
	if !known {
		if len(a.tries) >= codeAddresses && !a.forgetLocked(now) {
			return false
		}
		b = bucket{left: CodeTriesFree, at: now}
	}
	b = b.refilled(now)
	if b.left < 1 {
		a.tries[address] = b
		return false
	}
	b.left--
	a.tries[address] = b
	return true
}

// give gives the address back a try it spent, up to CodeTriesFree: for a step that succeeded, so only refused steps slow it.
func (a *addressTries) give(address string, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if b, known := a.tries[address]; known {
		b = b.refilled(now)
		b.left = min(float64(CodeTriesFree), b.left+1)
		a.tries[address] = b
	}
}

// forgetLocked forgets the addresses whose tries have all come back, and says whether a place is free.
func (a *addressTries) forgetLocked(now time.Time) bool {
	for address, b := range a.tries {
		if b.refilled(now).left >= CodeTriesFree {
			delete(a.tries, address)
		}
	}
	return len(a.tries) < codeAddresses
}

// refilled is the bucket at now: one try back for each CodeAddressEvery since it was last seen, up to CodeTriesFree. A clock
// that went back gives nothing back.
func (b bucket) refilled(now time.Time) bucket {
	if now.After(b.at) {
		b.left = min(float64(CodeTriesFree), b.left+float64(now.Sub(b.at))/float64(CodeAddressEvery))
		b.at = now
	}
	return b
}
