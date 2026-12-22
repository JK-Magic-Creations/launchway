package access

import (
	"net/netip"
	"strings"
	"sync"
	"time"
)

// codeAddresses is how many places the memory of code tries holds. When it is full, the places whose tries have all come back are
// forgotten; when none has, the one seen longest ago is forgotten, so that nobody can shut new callers out by filling it.
const codeAddresses = 4096

// familyShare is how many times the allowance of one address an IPv6 /48 has: one site may hold many /64s, and without a
// limit of the /48 one holder would have the free tries of each.
const familyShare = 10

// sitePlace marks the key of a /48's count.
const sitePlace = "site "

// addressTries slows the tries of typed and pasted codes, in the memory of one server. A try is counted against the address
// and the code it names (what of the code is not secret), so that people behind one address cannot shut each other out: an
// address has CodeTriesFree tries of one code, and one more comes back each CodeAddressEvery. A try it refuses is never
// compared, never touches the database and is counted with the other refused steps, not written to the trail one by one.
//
// A ceremony that is finished (a passkey's, a provider's) is not counted here: its cookie is random, single-use and signed,
// so there is nothing to guess. A secret that can be guessed (a password) needs a limit by the account and by the address,
// apart from this one and made so that neither can shut the right person out.
type addressTries struct {
	mu    sync.Mutex
	tries map[string]bucket
}

// bucket is the tries a place has left at a moment.
type bucket struct {
	left float64
	at   time.Time
}

func newAddressTries() *addressTries { return &addressTries{tries: map[string]bucket{}} }

// place is one count a try is held against, with its allowance.
type place struct {
	key   string
	free  float64
	every time.Duration
}

// placesOf are the counts of a try from address at the code named of: the address's own and, for IPv6, its /48's. Both are of
// that code alone, so that tries at something else never refuse the right one.
func placesOf(address, of string) []place {
	out := []place{{key: address + " " + of, free: CodeTriesFree, every: CodeAddressEvery}}
	if p, err := netip.ParsePrefix(address); err == nil && p.Addr().Is6() {
		if family, err := p.Addr().Prefix(48); err == nil {
			out = append(out, place{key: sitePlace + family.String() + " " + of, free: CodeTriesFree * familyShare, every: CodeAddressEvery / familyShare})
		}
	}
	return out
}

// take spends one try of the code named of from address at now, if it has one.
func (a *addressTries) take(address, of string, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	places := placesOf(address, of)
	held := make([]bucket, len(places))
	for i, p := range places {
		b, known := a.tries[p.key]
		if !known {
			b = bucket{left: p.free, at: now}
		}
		held[i] = b.refilled(p, now)
		if held[i].left < 1 {
			return false
		}
	}
	for i, p := range places {
		held[i].left--
		a.keepLocked(p.key, held[i], now)
	}
	return true
}

// give gives back a try that was spent, up to the allowance: for a step that succeeded, so only refused steps slow anybody.
func (a *addressTries) give(address, of string, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range placesOf(address, of) {
		if b, known := a.tries[p.key]; known {
			b = b.refilled(p, now)
			b.left = min(p.free, b.left+1)
			a.tries[p.key] = b
		}
	}
}

// keepLocked stores a place, making room when the memory is full.
func (a *addressTries) keepLocked(key string, b bucket, now time.Time) {
	if _, known := a.tries[key]; !known && len(a.tries) >= codeAddresses {
		a.makeRoomLocked(now)
	}
	a.tries[key] = b
}

// makeRoomLocked forgets the places that have all their tries back, or else the one seen longest ago.
func (a *addressTries) makeRoomLocked(now time.Time) {
	oldest, when := "", now
	for key, b := range a.tries {
		p := place{free: CodeTriesFree, every: CodeAddressEvery}
		if strings.HasPrefix(key, sitePlace) {
			p = place{free: CodeTriesFree * familyShare, every: CodeAddressEvery / familyShare}
		}
		switch {
		case b.refilled(p, now).left >= p.free:
			delete(a.tries, key)
		case oldest == "" || b.at.Before(when):
			oldest, when = key, b.at
		}
	}
	if len(a.tries) >= codeAddresses {
		delete(a.tries, oldest)
	}
}

// refilled is the bucket at now: one try back for each of the place's periods since it was last seen, up to its allowance. A
// clock that went back gives nothing back.
func (b bucket) refilled(p place, now time.Time) bucket {
	if now.After(b.at) {
		b.left = min(p.free, b.left+float64(now.Sub(b.at))/float64(p.every))
		b.at = now
	}
	return b
}
