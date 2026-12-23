package idprovider

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
)

// The places in which a step waits for a provider. This file is the one owner of their bounds.
const (
	// places is how many steps may be waiting for providers at once on one server, placesOrganization how many of one Organization's and
	// placesConnection how many of one connection's. They are counted by who waits and never by the issuer or its host, which anyone can
	// type: an Organization that connects another's issuer, or many issuers, fills its own places and no one else's.
	places             = 64
	placesOrganization = 8
	placesConnection   = 4
	// Of a connection's places, the steps of one client address hold one (Party.From): starting and ending a sign-in need no
	// credential, so without this one address would hold them all.
	//
	// placeWait is how long a step waits for a place before it is told that there is none.
	placeWait = 2 * time.Second
)

// seat is one client address at one connection.
type seat struct {
	connection uuid.UUID
	from       string
}

// Place is a place held for a step, taken before the step so that whoever is told there is none has given nothing up.
type Place struct {
	c     *Client
	party Party
	once  sync.Once
}

// Hold takes one of the connection's places, waiting a short while for one, or says that there is none (ReasonBusy). Of the party only
// the Organization, the connection and From count. The place is held until Free.
func (c *Client) Hold(ctx context.Context, p Party) (*Place, error) {
	ctx, cancel := context.WithTimeout(ctx, placeWait)
	defer cancel()
	for {
		entered, left := c.enter(p)
		if entered {
			return &Place{c: c, party: p}, nil
		}
		// Somebody leaving is what makes room: nothing is asked again before that.
		select {
		case <-left:
		case <-ctx.Done():
			return nil, problem(ReasonBusy, "Too many sign-ins are waiting for this provider. Try again.")
		}
	}
}

// Free gives the place back. More than one call gives back one place.
func (h *Place) Free() { h.once.Do(func() { h.c.leave(h.party) }) }

// enter takes a place if there is one. If there is none, left is closed when somebody leaves.
func (c *Client) enter(p Party) (entered bool, left <-chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	mine := seat{connection: p.Connection, from: p.From}
	if c.total >= places || c.waiting[p.Organization] >= placesOrganization || c.waiting[p.Connection] >= placesConnection || c.seated[mine] {
		return false, c.left
	}
	c.total++
	c.waiting[p.Organization]++
	c.waiting[p.Connection]++
	if p.From != "" {
		c.seated[mine] = true
	}
	return true, nil
}

func (c *Client) leave(p Party) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.total--
	for _, id := range []uuid.UUID{p.Organization, p.Connection} {
		if c.waiting[id]--; c.waiting[id] == 0 {
			delete(c.waiting, id)
		}
	}
	delete(c.seated, seat{connection: p.Connection, from: p.From})
	close(c.left)
	c.left = make(chan struct{})
}
