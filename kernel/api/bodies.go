package api

import (
	"container/list"
	"net/netip"
	"sync"
	"time"
)

// The bodies being read of requests that need no credential. A body that is waited for holds a connection and no database
// connection, so there is room for many; it is given little time, for every one of them is small. A full pool never refuses a
// newcomer because of what others do: it drops the body that has waited longest of whoever holds the most.
const (
	anonymousBodies           = 4096
	anonymousBodiesPerAddress = 64
	anonymousBodiesPerSite    = 256
	anonymousBodyTime         = 2 * time.Second
)

// waitingBody is a body being read: who sends it, and how to stop waiting for it.
type waitingBody struct {
	address, site string
	drop          func()
}

// bodyPool holds the bodies being read, the longest waiting first.
type bodyPool struct {
	mu                           sync.Mutex
	all                          *list.List
	byAddress, bySite            map[string]int
	total, perAddress, perSiteOf int
}

func newBodyPool(total, perAddress, perSite int) *bodyPool {
	return &bodyPool{all: list.New(), byAddress: map[string]int{}, bySite: map[string]int{}, total: total, perAddress: perAddress, perSiteOf: perSite}
}

// siteOf is what holds an address together with its neighbours: the /48 of an IPv6 address (counted as its /64), and an IPv4
// address alone.
func siteOf(address string) string {
	if p, err := netip.ParsePrefix(address); err == nil && p.Addr().Is6() {
		if site, serr := p.Addr().Prefix(48); serr == nil {
			return site.String()
		}
	}
	return address
}

// enter takes a body in, dropping others where there is no room. drop is called at most once, only before release returns;
// release may be called more than once.
func (b *bodyPool) enter(address string, drop func()) (release func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	w := &waitingBody{address: address, site: siteOf(address), drop: drop}
	if b.byAddress[w.address] >= b.perAddress {
		b.dropOldest(func(o *waitingBody) bool { return o.address == w.address })
	}
	if b.bySite[w.site] >= b.perSiteOf {
		b.dropOldest(func(o *waitingBody) bool { return o.site == w.site })
	}
	if b.all.Len() >= b.total {
		most, held := "", 0
		for site, n := range b.bySite {
			if n > held {
				most, held = site, n
			}
		}
		b.dropOldest(func(o *waitingBody) bool { return o.site == most })
	}
	e := b.all.PushBack(w)
	b.byAddress[w.address]++
	b.bySite[w.site]++
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.removeLocked(e)
	}
}

// dropOldest stops waiting for the body that has waited longest of those that match.
func (b *bodyPool) dropOldest(match func(*waitingBody) bool) {
	for e := b.all.Front(); e != nil; e = e.Next() {
		if w, ok := e.Value.(*waitingBody); ok && match(w) {
			b.removeLocked(e)
			w.drop()
			return
		}
	}
}

// removeLocked forgets a body, once: an element already removed holds nothing.
func (b *bodyPool) removeLocked(e *list.Element) {
	w, ok := e.Value.(*waitingBody)
	if !ok {
		return
	}
	b.all.Remove(e)
	e.Value = nil
	if b.byAddress[w.address]--; b.byAddress[w.address] <= 0 {
		delete(b.byAddress, w.address)
	}
	if b.bySite[w.site]--; b.bySite[w.site] <= 0 {
		delete(b.bySite, w.site)
	}
}
