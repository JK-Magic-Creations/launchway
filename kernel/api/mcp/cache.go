package mcp

import (
	"container/list"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// listCache keeps which tools a token may list, for one Organization and one contract, for a short time. It saves the work of
// asking the Authorizer about every group of tools each time a client lists them. It decides nothing: a call looks at none of it, and
// the door asks again at each call, so a token that was revoked is refused at the call at once, whatever the list said.
//
// It is held in this process only (each server instance has its own), and it holds at most limit lists: when it is full the one used
// longest ago goes, and no other.
type listCache struct {
	mu    sync.Mutex
	clk   clock.Clock
	ttl   time.Duration
	limit int
	order *list.List
	m     map[cacheKey]*list.Element
}

type cacheKey struct{ token, organization, contract string }

type cacheEntry struct {
	key   cacheKey
	names []string
	at    time.Time
}

func newListCache(clk clock.Clock, ttl time.Duration, limit int) *listCache {
	return &listCache{clk: clk, ttl: ttl, limit: limit, order: list.New(), m: map[cacheKey]*list.Element{}}
}

func (c *listCache) get(k cacheKey) ([]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.m[k]
	if !ok {
		return nil, false
	}
	e, ok := el.Value.(cacheEntry)
	if !ok || c.clk.Since(e.at) >= c.ttl {
		c.order.Remove(el)
		delete(c.m, k)
		return nil, false
	}
	c.order.MoveToFront(el)
	return e.names, true
}

func (c *listCache) put(k cacheKey, names []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.m[k]; ok {
		c.order.Remove(el)
	}
	c.m[k] = c.order.PushFront(cacheEntry{key: k, names: names, at: c.clk.Now()})
	for c.order.Len() > c.limit {
		oldest := c.order.Back()
		c.order.Remove(oldest)
		if e, ok := oldest.Value.(cacheEntry); ok {
			delete(c.m, e.key)
		}
	}
}
