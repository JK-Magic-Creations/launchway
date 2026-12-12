package crypt

import (
	"bytes"
	"container/list"
	"crypto/rand"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// orgKeys is what the service holds in memory for one Organization: the stored records and the keys unwrapped so far.
type orgKeys struct {
	org      uuid.UUID
	loaded   time.Time
	expires  time.Time
	records  map[keyID]KeyRecord
	active   map[Purpose]uint32
	keys     map[keyID]*heldKey
	shredded bool
	// unwrapping holds a token while one caller asks the provider for a key, so that others who need it wait for the answer. It
	// is a channel, not a mutex, so that a waiter gives up when its context ends or its wait passes the provider's timeout.
	unwrapping chan struct{}
	elem       *list.Element
}

type keyID struct {
	purpose Purpose
	version uint32
}

// heldKey is a key the key service unwrapped, and the moment after which it is not used again without asking the key service once
// more: the time it was unwrapped plus the TTL. A key-encryption key revoked at the key service changes no row of the store, so
// this is how a process that keeps an Organization warm learns of a revocation.
type heldKey struct {
	key   [keyLen]byte
	until time.Time
}

// activeIDs names the active key of each purpose. The entry's records and active versions do not change once it is loaded.
func (o *orgKeys) activeIDs() []keyID {
	ids := make([]keyID, 0, len(o.active))
	for p, v := range o.active {
		ids = append(ids, keyID{p, v})
	}
	return ids
}

func (o *orgKeys) wipe() {
	for _, k := range o.keys {
		clear(k.key[:])
	}
	clear(o.keys)
}

// cache holds the keys of at most max Organizations, each for at most ttl: the least recently used goes first, and an entry
// older than ttl is reloaded. The bound is on Organizations, not on keys, because an Organization has few (MaxKeys at most).
type cache struct {
	mu    sync.Mutex
	clock clock.Clock
	max   int
	ttl   time.Duration
	byOrg map[uuid.UUID]*orgKeys
	order *list.List // front is the most recently used
	// dead holds the Organizations whose keys were destroyed, for as long as the process runs: a transaction whose snapshot
	// is older than the shred still reads live key records, and must never put them back. It costs a few dozen bytes for
	// each Organization shredded.
	dead map[uuid.UUID]struct{}
	// loading holds the Organizations whose keys are being read now, so that many transactions that need the same keys
	// make one read between them.
	loading map[uuid.UUID]*flight
}

// flight is one read of an Organization's keys that others wait for.
type flight struct{ done chan struct{} }

func newCache(c clock.Clock, maxOrgs int, ttl time.Duration) *cache {
	return &cache{clock: c, max: maxOrgs, ttl: ttl, byOrg: map[uuid.UUID]*orgKeys{}, order: list.New(), dead: map[uuid.UUID]struct{}{}, loading: map[uuid.UUID]*flight{}}
}

// jitter is a random part of the TTL (up to a tenth) taken off an entry's life, so that the entries of a busy server do not all
// expire in the same moment. Without a random source it is zero.
func (c *cache) jitter() time.Duration {
	var b [1]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0
	}
	return c.ttl / 10 * time.Duration(b[0]) / 255
}

// get returns the entry of the Organization and whether it is fresh. A stale entry is kept: its unwrapped keys are carried over
// to the entry that replaces it when their wrapped bytes did not change and they were unwrapped less than a TTL ago, so that a
// refresh costs one read, and a key costs one call to the key service a TTL, not one each time the store is read.
func (c *cache) get(org uuid.UUID) (e *orgKeys, fresh bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e = c.byOrg[org]
	if e == nil {
		return nil, false
	}
	if !c.clock.Now().Before(e.expires) {
		return e, false
	}
	c.order.MoveToFront(e.elem)
	return e, true
}

// isDead says the Organization's keys were destroyed.
func (c *cache) isDead(org uuid.UUID) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, dead := c.dead[org]
	return dead
}

// bury records that the Organization's keys were destroyed, and drops what is held of them. It cannot be undone in this process.
func (c *cache) bury(org uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dead[org] = struct{}{}
	if e := c.byOrg[org]; e != nil {
		c.removeLocked(e)
	}
}

// expire makes the entry stale without losing its keys.
func (c *cache) expire(org uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.byOrg[org]; e != nil {
		e.expires = c.clock.Now()
	}
}

// join says who reads the keys of the Organization: the caller, when nobody else does, or the flight to wait for.
func (c *cache) join(org uuid.UUID) (f *flight, leader bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if f = c.loading[org]; f != nil {
		return f, false
	}
	f = &flight{done: make(chan struct{})}
	c.loading[org] = f
	return f, true
}

// land ends the read the leader made, and wakes those who waited for it.
func (c *cache) land(org uuid.UUID, f *flight) {
	c.mu.Lock()
	delete(c.loading, org)
	c.mu.Unlock()
	close(f.done)
}

// put stores a freshly loaded entry, replacing any older one and evicting the least recently used when full. It refuses an
// Organization whose keys were destroyed. The unwrapped keys of the entry it replaces are carried over for every key whose
// reference and wrapped bytes are the same and whose time is not up; a key carried over keeps the time it had.
func (c *cache) put(e *orgKeys) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, dead := c.dead[e.org]; dead {
		return false
	}
	if old := c.byOrg[e.org]; old != nil {
		now := c.clock.Now()
		for id, k := range old.keys {
			was, is := old.records[id], e.records[id]
			if was.Ref == is.Ref && bytes.Equal(was.Wrapped.b, is.Wrapped.b) && len(is.Wrapped.b) > 0 && now.Before(k.until) {
				kept := *k
				e.keys[id] = &kept
			}
		}
		c.removeLocked(old)
	}
	for len(c.byOrg) >= c.max {
		oldest, ok := c.order.Back().Value.(*orgKeys)
		if !ok {
			return true
		}
		c.removeLocked(oldest)
	}
	e.elem = c.order.PushFront(e)
	c.byOrg[e.org] = e
	return true
}

// drop forgets the Organization.
func (c *cache) drop(org uuid.UUID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.byOrg[org]; e != nil {
		c.removeLocked(e)
	}
}

func (c *cache) removeLocked(e *orgKeys) {
	c.order.Remove(e.elem)
	delete(c.byOrg, e.org)
	e.wipe()
}

// size is the number of Organizations held.
func (c *cache) size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.byOrg)
}

// margin is the least life Warm leaves the keys of an Organization: half a TTL. A transaction that keeps one snapshot is served from
// memory only, so it can seal and open for at least that long after Warm returns.
func (c *cache) margin() time.Duration { return c.ttl / 2 }

// lasts says the entry, and each key named, will be good for at least d from now.
func (c *cache) lasts(e *orgKeys, d time.Duration, ids []keyID) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	end := c.clock.Now().Add(d)
	if c.byOrg[e.org] != e || e.expires.Before(end) {
		return false
	}
	for _, id := range ids {
		if p := e.keys[id]; p == nil || p.until.Before(end) {
			return false
		}
	}
	return true
}

// forgetKey drops one unwrapped key of the entry, so that the next use asks the key service again.
func (c *cache) forgetKey(e *orgKeys, id keyID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p := e.keys[id]; p != nil {
		clear(p.key[:])
		delete(e.keys, id)
	}
}

// keyOf returns the unwrapped key, if the service unwrapped it less than a TTL ago.
func (c *cache) keyOf(e *orgKeys, id keyID) (k [keyLen]byte, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p := e.keys[id]; p != nil && c.clock.Now().Before(p.until) {
		return p.key, true
	}
	return k, false
}

// remember stores a key the key service has just unwrapped in the entry, for a TTL from now, when the entry is still the
// Organization's current one.
func (c *cache) remember(e *orgKeys, id keyID, k *[keyLen]byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byOrg[e.org] != e {
		return
	}
	if old := e.keys[id]; old != nil {
		clear(old.key[:])
	}
	e.keys[id] = &heldKey{key: *k, until: c.clock.Now().Add(c.ttl)}
}
