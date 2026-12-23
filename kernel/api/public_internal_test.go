package api

import "testing"

// Requests that need no credential are held to a cap of their own, and one address cannot have all of it.
func TestRequestsWithoutACredentialAreCappedAndOneAddressCannotHaveThemAll(t *testing.T) {
	t.Parallel()
	s := &Server{anonymous: newFlight(6, 4)}
	enter := func(address string) (*reqState, bool) {
		rq := &reqState{addr: address, flight: &slotHold{}}
		return rq, s.enterAnonymous(rq)
	}
	held := []*reqState{}
	for range 4 {
		rq, ok := enter("192.0.2.1")
		if !ok {
			t.Fatal("refused under the address's share")
		}
		held = append(held, rq)
	}
	if _, ok := enter("192.0.2.1"); ok {
		t.Fatal("one address had more than its share")
	}
	for range 2 {
		if _, ok := enter("192.0.2.2"); !ok {
			t.Fatal("another address was refused while there was room")
		}
	}
	if _, ok := enter("192.0.2.3"); ok {
		t.Fatal("more were served than the cap")
	}
	held[0].flight.Release()
	if _, ok := enter("192.0.2.3"); !ok {
		t.Error("the room of one that ended was not given back")
	}
}
