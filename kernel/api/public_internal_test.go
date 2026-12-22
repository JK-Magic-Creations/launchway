package api

import (
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

func ceremonyPipe(lim RateLimiter, step, address string) *pipe {
	return &pipe{s: &Server{cfg: Config{Limiter: lim}}, rq: &reqState{addr: address}, rt: &route{op: contract.Operation{Ceremony: step}}}
}

// Starting a sign-in needs no credential and keeps a row, so one address starts few; an operator's steps are fewer still. A
// company behind one address signs in in the morning all the same, and another address is not touched by either.
func TestCeremoniesHaveSmallLimitsOfTheirOwnForEachAddress(t *testing.T) {
	t.Parallel()
	for step, burst := range map[string]int{"sign_in_start": 20, "sign_in_finish": 20, "setup_finish": 20, "member_sign_in_start": 60, "invitation_passkey_start": 60} {
		lim := NewTokenBucket(clock.NewFake(time.Unix(0, 0)), DefaultBuckets())
		taken := 0
		for range 100 {
			if ceremonyPipe(lim, step, "192.0.2.1").ceremony(t.Context()) != nil {
				break
			}
			taken++
		}
		if taken != burst {
			t.Errorf("%s: %d at once from one address, want %d", step, taken, burst)
		}
		if e := ceremonyPipe(lim, step, "192.0.2.2").ceremony(t.Context()); e != nil {
			t.Errorf("%s: another address was refused: %v", step, e)
		}
	}
}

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
