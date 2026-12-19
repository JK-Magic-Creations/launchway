package mcp

import (
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// listCache keeps which tools a token may list, for one Organization and one contract, for a short time. It saves the work of
// asking the Authorizer about every tool each time a client lists them. It decides nothing: a call looks at none of it, and the door
// asks again at each call, so a token that was revoked is refused at the call at once, whatever the list said.
type listCache struct {
	mu    sync.Mutex
	clk   clock.Clock
	ttl   time.Duration
	limit int
	m     map[cacheKey]cacheEntry
}

type cacheKey struct{ token, organization, contract string }

type cacheEntry struct {
	names []string
	at    time.Time
}

func newListCache(clk clock.Clock, ttl time.Duration, limit int) *listCache {
	return &listCache{clk: clk, ttl: ttl, limit: limit, m: map[cacheKey]cacheEntry{}}
}

func (c *listCache) get(k cacheKey) ([]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	if !ok || c.clk.Since(e.at) >= c.ttl {
		return nil, false
	}
	return e.names, true
}

func (c *listCache) put(k cacheKey, names []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.clk.Now()
	if len(c.m) >= c.limit {
		for key, e := range c.m {
			if now.Sub(e.at) >= c.ttl {
				delete(c.m, key)
			}
		}
		if len(c.m) >= c.limit {
			clear(c.m)
		}
	}
	c.m[k] = cacheEntry{names: names, at: now}
}
