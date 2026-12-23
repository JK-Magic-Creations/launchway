package access_test

import (
	"context"
	"fmt"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/idprovider/idprovidertest"
)

// junkFinishes starts a sign-in from each browser and finishes it, at once, with a code the provider never gave, which it takes its
// time to refuse. It returns once the provider holds exchanges of them, and fails the test if that many never come. done releases
// them and waits.
func (w *world) junkFinishes(s *server, connection uuid.UUID, browsers []*browser, exchanges int) (done func()) {
	w.t.Helper()
	trips := make([]back, len(browsers))
	for i, b := range browsers {
		trips[i] = maps.Clone(w.signInTrip(s, b, connection))
		trips[i]["code"] = "junk"
	}
	w.idp.Break(idprovidertest.SlowUnknownCode)
	var all sync.WaitGroup
	for i, b := range browsers {
		// Each request has a browser of its own, so that nothing is shared between them.
		own := newBrowser(b.address)
		maps.Copy(own.cookies, b.cookies)
		all.Go(func() { s.finish(own, trips[i]) })
	}
	soon, cancel := context.WithTimeout(w.t.Context(), 30*time.Second)
	defer cancel()
	for reached := range exchanges {
		select {
		case <-w.idp.Holds():
		case <-soon.Done():
			w.t.Fatalf("%d of %d junk exchanges reached the provider", reached, exchanges)
		}
	}
	return func() {
		w.idp.Release()
		all.Wait()
	}
}

// Start and finish need no credential. One address that sends junk finishes holds one of a connection's places and no more.
func TestJunkFromOneAddressLeavesAnotherPersonsSignInWorking(t *testing.T) {
	w, s := newProviderWorld(t)
	_, _, c, _, _ := w.linked(s)
	honest := newBrowser("192.0.2.40")
	in := w.signInTrip(s, honest, c)
	// Eight browsers, one address. Each has its own trip cookie.
	var attacker []*browser
	for range 8 {
		attacker = append(attacker, newBrowser("198.51.100.9"))
	}
	done := w.junkFinishes(s, c, attacker, 1) // the places one address may hold
	defer done()
	must(t, s.finish(honest, in), 200)
}

// The place is taken before the trip is used: a person who is told to try again still can.
func TestAPersonToldBusyCanTryAgainWithTheSameTrip(t *testing.T) {
	w, s := newProviderWorld(t)
	_, _, c, _, _ := w.linked(s)
	honest := newBrowser("192.0.2.41")
	in := w.signInTrip(s, honest, c)
	done := w.junkFinishes(s, c, []*browser{newBrowser("198.51.100.1"), newBrowser("198.51.100.2"), newBrowser("198.51.100.3"), newBrowser("198.51.100.4")}, 4)
	must(t, s.finish(honest, in), 503)
	done()
	must(t, s.finish(honest, in), 200)
}

// A request that waits for a place with the provider holds one of the server's few places for requests with no credential, which
// every Organization's sign-in runs in. So few may wait: one connection, full and pushed from many addresses, stops nobody else.
func TestAFullConnectionLeavesOtherOrganizationsTheirSignIn(t *testing.T) {
	w, _ := newProviderWorld(t)
	w.anonymousAtOnce = 6 // what the program allows with its default pool
	s := w.server()
	_, _, c, _, _ := w.linked(s)
	s.org("globex")
	var attacker []*browser
	for i := range 6 {
		attacker = append(attacker, newBrowser(fmt.Sprintf("198.51.100.%d", 20+i)))
	}
	done := w.junkFinishes(s, c, attacker, 4)
	defer done()
	// The two that found no place are given time to start waiting for one.
	settled, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	<-settled.Done()
	must(t, s.do(newBrowser("192.0.2.50"), "POST", "/v1/access/member/sign-in/start", map[string]string{"organization": "globex"}), 200)
}
