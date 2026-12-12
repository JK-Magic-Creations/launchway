package crypt

import (
	"container/list"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// orgKeys is what the service holds in memory for one Organization: the stored records and the keys unwrapped so far.
type orgKeys struct {
	org      uuid.UUID
	loaded   time.Time
	records  map[keyID]KeyRecord
	active   map[Purpose]uint32
	keys     map[keyID]*[keyLen]byte
	shredded bool
	elem     *list.Element
}

type keyID struct {
	purpose Purpose
	version uint32
}

func (o *orgKeys) wipe() {
	for _, k := range o.keys {
		clear(k[:])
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
}

func newCache(c clock.Clock, maxOrgs int, ttl time.Duration) *cache {
	return &cache{clock: c, max: maxOrgs, ttl: ttl, byOrg: map[uuid.UUID]*orgKeys{}, order: list.New()}
}

// get returns the entry of the Organization when it is there and fresh.
func (c *cache) get(org uuid.UUID) *orgKeys {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.byOrg[org]
	if e == nil {
		return nil
	}
	if c.clock.Since(e.loaded) > c.ttl {
		c.removeLocked(e)
		return nil
	}
	c.order.MoveToFront(e.elem)
	return e
}

// put stores a freshly loaded entry, replacing any older one and evicting the least recently used when full.
func (c *cache) put(e *orgKeys) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old := c.byOrg[e.org]; old != nil {
		c.removeLocked(old)
	}
	for len(c.byOrg) >= c.max {
		oldest, ok := c.order.Back().Value.(*orgKeys)
		if !ok {
			return
		}
		c.removeLocked(oldest)
	}
	e.elem = c.order.PushFront(e)
	c.byOrg[e.org] = e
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

// keyOf returns the unwrapped key, if the service has unwrapped it already.
func (c *cache) keyOf(e *orgKeys, id keyID) (k [keyLen]byte, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p := e.keys[id]; p != nil {
		return *p, true
	}
	return k, false
}

// remember stores an unwrapped key in the entry, when the entry is still the Organization's current one.
func (c *cache) remember(e *orgKeys, id keyID, k *[keyLen]byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byOrg[e.org] != e {
		return
	}
	if old := e.keys[id]; old != nil {
		clear(old[:])
	}
	kept := *k
	e.keys[id] = &kept
}
