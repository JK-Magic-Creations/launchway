package access_test

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"sync"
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

// A finish that is refused writes nothing and leaves the ceremony to be finished; of twenty finishes of it at once, one passes.
func TestOnlyAVerifiedFinishIsKeptAndItPassesOnce(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	p := s.setup(newBrowser("192.0.2.40"), a)
	count := func() int {
		t.Helper()
		n, err := s.svc.CountCeremonies(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()
	b := newBrowser("192.0.2.41")
	start := s.do(b, "POST", "/v1/access/sign-in/start", map[string]any{})
	good, err := a.Assert(request(t, start), p)
	if err != nil {
		t.Fatal(err)
	}
	cookie := b.cookies[access.CeremonyCookie]
	bad := good
	bad.Response.Signature = strings.Repeat("A", len(good.Response.Signature))
	for range 3 {
		if got := s.do(b, "POST", "/v1/access/sign-in/finish", map[string]any{"credential": bad}); got.status != 401 && got.status != 400 {
			t.Fatalf("a finish that does not verify: %d %s", got.status, got.body)
		}
		b.cookies[access.CeremonyCookie] = cookie
	}
	if n := count(); n != before {
		t.Fatalf("%d ceremonies are kept after refused finishes, were %d", n, before)
	}
	statuses := make(chan int, 20)
	var replays sync.WaitGroup
	for i := range 20 {
		replay := newBrowser(fmt.Sprintf("192.0.2.%d", 100+i))
		replay.cookies[access.CeremonyCookie] = cookie
		replays.Go(func() {
			statuses <- s.do(replay, "POST", "/v1/access/sign-in/finish", map[string]any{"credential": good}).status
		})
	}
	replays.Wait()
	passed := 0
	for range 20 {
		switch status := <-statuses; status {
		case 204:
			passed++
		case 401:
		default:
			t.Errorf("a replay: %d", status)
		}
	}
	if passed != 1 {
		t.Errorf("%d of twenty passed", passed)
	}
	if n := count(); n != before+1 {
		t.Errorf("%d ceremonies are kept, want one more than %d", n, before)
	}
}

// A cookie that names a key there is none of yet is refused like any other bad cookie.
func TestACookieOfAKeyThereIsNoneOfIsRefused(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	b := newBrowser("192.0.2.40")
	start := s.do(b, "POST", "/v1/access/sign-in/start", map[string]any{})
	if start.status != 200 {
		t.Fatalf("a start: %d %s", start.status, start.body)
	}
	raw, err := base64.RawURLEncoding.DecodeString(b.cookies[access.CeremonyCookie])
	if err != nil {
		t.Fatal(err)
	}
	for at := 16; at < 24; at++ {
		changed := slices.Clone(raw)
		changed[at] = 0x7f
		forged := newBrowser("192.0.2.41")
		forged.cookies[access.CeremonyCookie] = base64.RawURLEncoding.EncodeToString(changed)
		got := s.do(forged, "POST", "/v1/access/sign-in/finish", map[string]any{"credential": map[string]any{
			"id": "AAAAAAAAAAAAAAAAAAAAAA", "rawId": "AAAAAAAAAAAAAAAAAAAAAA", "type": "public-key",
			"response": map[string]any{"clientDataJSON": "e30", "authenticatorData": "AAAA", "signature": "AAAA", "userHandle": "AAAA"}}})
		if got.status != 401 {
			t.Errorf("byte %d of the envelope changed: %d %s", at, got.status, got.body)
		}
	}
}

// A return path as long as one may be, of characters that an encoder for HTML would write as six, still fits the trip's cookie, which a
// browser keeps only up to 4096 bytes with its name and attributes, and the contract takes only up to 2048.
func TestTheLongestReturnPathFitsItsCookie(t *testing.T) {
	w, s := newProviderWorld(t)
	_, _, c, _, _ := w.linked(s)
	b := newBrowser("192.0.2.66")
	long := "/?" + strings.Repeat("&", 510)
	in := w.trip(s, b, "/v1/access/member/sign-in/provider/start", map[string]string{"organization": "acme", "connection": c.String(), "return_to": long})
	if n := len(b.cookies[access.ProviderCookie]); n < len(long) || n > 2048 {
		t.Errorf("the trip's cookie is %d long", n)
	} else {
		t.Logf("the trip's cookie is %d long", n)
	}
	done := read[access.ProviderDoneJSON](t, must(t, s.finish(b, in), 200))
	if done.ReturnTo != long {
		t.Errorf("came back to %q", done.ReturnTo)
	}
}
