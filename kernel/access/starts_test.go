package access_test

import (
	"fmt"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
)

// Ceremonies started from many addresses and sites, with the server's own limits, keep nothing on the server and stop nobody
// else's sign-in; nor do a colleague's behind the same address.
func TestStartingCeremoniesStopsNobodyElse(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	operator := newBrowser("192.0.2.40")
	p := s.setup(operator, a)
	before, err := s.svc.CountCeremonies(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	start := func(b *browser) {
		t.Helper()
		if got := s.do(b, "POST", "/v1/access/sign-in/start", map[string]any{}); got.status != 200 {
			t.Fatalf("a start from %s: %d %s", b.address, got.status, got.body)
		}
	}
	for i := range 1500 {
		start(newBrowser(fmt.Sprintf("[2001:db8:%x:%x::1]", i%5+1, i%300)))
	}
	// One colleague, many times, from the address the operator is behind.
	for range 150 {
		start(newBrowser("192.0.2.40"))
	}
	if after, cerr := s.svc.CountCeremonies(t.Context()); cerr != nil || after != before {
		t.Fatalf("ceremonies kept after the starts: %d, were %d (%v)", after, before, cerr)
	}
	for i := range 20 {
		b := newBrowser("192.0.2.40")
		got := s.do(b, "POST", "/v1/access/sign-in/start", map[string]any{})
		if got.status != 200 {
			t.Fatalf("the operator's start %d: %d %s", i, got.status, got.body)
		}
		as, aerr := a.Assert(request(t, got), p)
		if aerr != nil {
			t.Fatal(aerr)
		}
		if got = s.do(b, "POST", "/v1/access/sign-in/finish", map[string]any{"credential": as}); got.status != 204 {
			t.Fatalf("the operator's finish %d: %d %s", i, got.status, got.body)
		}
	}
}

// During a rollout two servers answer: a ceremony started on one ends on the other, once on either, and one a server of the
// earlier version started (a row) still ends.
func TestACeremonyEndsOnEitherServerOnce(t *testing.T) {
	w := newWorld(t)
	first, second := w.server(), w.server()
	a := webauthntest.New(origin, "launchway.test")
	p := first.setup(newBrowser("192.0.2.40"), a)
	for name, rows := range map[string]bool{"sealed": false, "a row": true} {
		b := newBrowser("192.0.2.41")
		got := first.do(b, "POST", "/v1/access/sign-in/start", map[string]any{})
		as, err := a.Assert(request(t, got), p)
		if err != nil {
			t.Fatal(err)
		}
		if rows {
			old, oerr := first.svc.AsRowCeremony(t.Context(), b.cookies[access.CeremonyCookie])
			if oerr != nil {
				t.Fatal(oerr)
			}
			b.cookies[access.CeremonyCookie] = old
		}
		cookie := b.cookies[access.CeremonyCookie]
		if got = second.do(b, "POST", "/v1/access/sign-in/finish", map[string]any{"credential": as}); got.status != 204 {
			t.Fatalf("%s, finished on the other server: %d %s", name, got.status, got.body)
		}
		for _, s := range []*server{first, second} {
			replay := newBrowser("192.0.2.44")
			replay.cookies[access.CeremonyCookie] = cookie
			if got = s.do(replay, "POST", "/v1/access/sign-in/finish", map[string]any{"credential": as}); got.status != 401 {
				t.Errorf("%s, a replay: %d", name, got.status)
			}
		}
	}
}
