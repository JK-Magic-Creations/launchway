package gitview

import (
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// Places are a small number of places for work that holds memory, disk or a connection for as long as its caller likes: so many at
// once for the server, and so many for one Organization. When the server's places are taken, those that free go to the
// Organizations in the order in which they asked: one that is told there is none keeps its turn while it asks again, so that no
// Organizations that ask again at once keep the places among themselves.
type Places struct {
	clock         clock.Clock
	waiting       []turn
	mu            sync.Mutex
	total, perOrg int
	taken         int
	held          map[uuid.UUID]int
}

// turn is an Organization that waits: when it asked last.
type turn struct {
	org   uuid.UUID
	asked time.Time
}

// TurnKept is how long a turn is kept for an Organization that does not ask again. It is longer than the time a caller is told to
// wait.
const TurnKept = 30 * time.Second

// NewPlaces makes total places, perOrg of them at most for one Organization. The clock times the turns.
func NewPlaces(total, perOrg int, clk clock.Clock) *Places {
	return &Places{total: total, perOrg: perOrg, clock: clk, held: map[uuid.UUID]int{}}
}

// Enter takes a place for the Organization, or says there is none. What it returns gives the place back, once.
func (p *Places) Enter(org uuid.UUID) (leave func(), ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// One that holds all it may waits for no one and nobody waits for it.
	if p.held[org] >= p.perOrg || !p.turnOf(org) {
		return func() {}, false
	}
	p.taken++
	p.held[org]++
	return sync.OnceFunc(func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.taken--
		if p.held[org]--; p.held[org] == 0 {
			delete(p.held, org)
		}
	}), true
}

// turnOf says whether a free place is the Organization's to take: there is one for it and for each that waits before it. Otherwise
// it keeps, or is given, its turn. The turns nobody asked for again are dropped.
func (p *Places) turnOf(org uuid.UUID) bool {
	now := p.clock.Now()
	p.waiting = slices.DeleteFunc(p.waiting, func(w turn) bool { return w.org != org && now.Sub(w.asked) > TurnKept })
	at := slices.IndexFunc(p.waiting, func(w turn) bool { return w.org == org })
	ahead := at
	if at < 0 {
		ahead = len(p.waiting)
	}
	if ahead < p.total-p.taken {
		if at >= 0 {
			p.waiting = slices.Delete(p.waiting, at, at+1)
		}
		return true
	}
	if at < 0 {
		p.waiting = append(p.waiting, turn{org, now})
	} else {
		p.waiting[at].asked = now
	}
	return false
}

// The places of archives on one server: what makes one reads every file of a ref, and what downloads it holds its file and a
// connection, so both count.
const (
	ArchivesAtOnce       = 2
	ArchivesPerOrgAtOnce = 1
)
