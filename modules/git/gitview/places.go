package gitview

import (
	"sync"

	"github.com/google/uuid"
)

// Places are a small number of places for work that holds memory, disk or a connection for as long as its caller likes: so many at
// once for the server, and so many for one Organization.
type Places struct {
	mu            sync.Mutex
	total, perOrg int
	taken         int
	held          map[uuid.UUID]int
}

// NewPlaces makes total places, perOrg of them at most for one Organization.
func NewPlaces(total, perOrg int) *Places {
	return &Places{total: total, perOrg: perOrg, held: map[uuid.UUID]int{}}
}

// Enter takes a place for the Organization, or says there is none. What it returns gives the place back, once.
func (p *Places) Enter(org uuid.UUID) (leave func(), ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.taken >= p.total || p.held[org] >= p.perOrg {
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

// The places of archives on one server: what makes one reads every file of a ref, and what downloads it holds its file and a
// connection, so both count.
const (
	ArchivesAtOnce       = 2
	ArchivesPerOrgAtOnce = 1
)
