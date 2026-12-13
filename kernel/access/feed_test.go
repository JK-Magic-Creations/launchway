package access_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
)

// A session revoked on one server is refused on every other within two seconds: at the latest at the next read of the feed,
// which each server makes every second, and on a server that has not read the feed for two seconds at once, since it then reads
// every session from the database.
func TestARevokedSessionIsRefusedOnEveryServerWithinTwoSeconds(t *testing.T) {
	for _, polling := range []bool{true, false} {
		t.Run(map[bool]string{true: "the other server reads the feed", false: "the other server cannot read the feed"}[polling], func(t *testing.T) {
			w := newWorld(t)
			a, b := w.server(), w.server()
			a.run()
			b.run()
			auth := webauthntest.New(origin, "launchway.test")
			user := newBrowser("192.0.2.100")
			p := a.setup(user, auth)
			admin := newBrowser("192.0.2.101")
			a.signIn(admin, auth, p)
			w.tick(a, b)
			if status, _ := b.me(user); status != 200 {
				t.Fatalf("the other server before the revoke: %d", status)
			}
			_, me := a.me(user)
			if got := a.do(admin, "DELETE", "/v1/access/sessions/"+me.Session.String(), nil); got.status != 204 {
				t.Fatalf("revoke: %d %s", got.status, got.body)
			}
			if status, _ := a.me(user); status != 401 {
				t.Errorf("the server that revoked: %d", status)
			}
			running := []*server{a}
			if polling {
				running = append(running, b)
			}
			refused := false
			for elapsed := time.Second; elapsed <= 2*time.Second; elapsed += time.Second {
				w.tick(running...)
				if status, _ := b.me(user); status == 401 {
					refused = true
					break
				}
			}
			if !refused {
				t.Error("the other server still let the session in two seconds after the revoke")
			}
		})
	}
}

// A session's end that commits long after its transaction began, and after a later end committed, is still read by the other
// server: the feed is read from the last snapshot's xmin, not from a time.
func TestAnEndThatCommitsLateIsReadByEveryServer(t *testing.T) {
	w := newWorld(t)
	a, b := w.server(), w.server()
	auth := webauthntest.New(origin, "launchway.test")
	first, second, admin := newBrowser("192.0.2.130"), newBrowser("192.0.2.131"), newBrowser("192.0.2.132")
	p := a.setup(first, auth)
	a.signIn(second, auth, p)
	a.signIn(admin, auth, p)
	poll := func() {
		w.clk.Advance(time.Second)
		if err := b.svc.Poll(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	poll()
	_, one := a.me(first)
	_, two := a.me(second)
	for _, br := range []*browser{first, second} {
		if status, _ := b.me(br); status != 200 {
			t.Fatalf("the other server before the ends: %d", status)
		}
	}
	commit := a.svc.EndSessionHeld(t.Context(), one.Operator, one.Session)
	t.Cleanup(func() {
		if err := commit(); err != nil {
			t.Error(err)
		}
	})
	if got := a.do(admin, "DELETE", "/v1/access/sessions/"+two.Session.String(), nil); got.status != 204 {
		t.Fatalf("a later end: %d %s", got.status, got.body)
	}
	for range 20 {
		poll()
	}
	if status, _ := b.me(second); status != 401 {
		t.Errorf("the end that committed first: %d", status)
	}
	if err := commit(); err != nil {
		t.Fatal(err)
	}
	poll()
	if status, _ := b.me(first); status != 401 {
		t.Errorf("the end that committed twenty seconds after it began: %d", status)
	}
}

// A session the memory holds is read again from the database once it was read thirty seconds ago, so an end that never reached
// the feed is still seen.
func TestASessionInMemoryIsReadAgainAfterThirtySeconds(t *testing.T) {
	w := newWorld(t)
	a, b := w.server(), w.server()
	auth := webauthntest.New(origin, "launchway.test")
	user := newBrowser("192.0.2.135")
	a.setup(user, auth)
	poll := func() {
		w.clk.Advance(time.Second)
		if err := b.svc.Poll(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	poll()
	_, me := a.me(user)
	if status, _ := b.me(user); status != 200 {
		t.Fatalf("before: %d", status)
	}
	if err := a.svc.EndSessionUnfed(t.Context(), me.Operator, me.Session); err != nil {
		t.Fatal(err)
	}
	for range 30 {
		poll()
	}
	if status, _ := b.me(user); status != 401 {
		t.Errorf("thirty seconds after an end the feed never told: %d", status)
	}
}

// A server whose memory is not trusted (its last good read of the feed started more than two seconds ago) answers 503 with
// Retry-After: 1 when it cannot read the session from the database in time, rather than answer from its memory; one that has
// not read the feed for more than five seconds also empties its memory, so a good read later does not bring back what it held.
func TestAServerThatCannotReadTheFeedReadsThroughACappedLimiterThenAnswers503(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	auth := webauthntest.New(origin, "launchway.test")
	user := newBrowser("192.0.2.110")
	s.setup(user, auth)
	if err := s.svc.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if status, _ := s.me(user); status != 200 {
		t.Fatal(status)
	}
	release := s.svc.HoldReads()
	if status, _ := s.me(user); status != 200 {
		t.Fatalf("a fresh memory needs no read: %d", status)
	}
	w.clk.Advance(3 * time.Second)
	got := s.do(user, "GET", "/v1/access/me", nil)
	if got.status != 503 || got.header.Get("Retry-After") != "1" || got.code(t) != "unavailable" {
		t.Fatalf("a memory not trusted and no place to read: %d %v %s", got.status, got.header, got.body)
	}
	release()
	if status, _ := s.me(user); status != 200 {
		t.Fatalf("with a place to read: %d", status)
	}
	w.clk.Advance(6 * time.Second)
	failed, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.svc.Poll(failed); err == nil {
		t.Fatal("a read with no context succeeded")
	}
	if err := s.svc.Poll(t.Context()); err != nil {
		t.Fatal(err)
	}
	release = s.svc.HoldReads()
	defer release()
	if got = s.do(user, "GET", "/v1/access/me", nil); got.status != 503 {
		t.Errorf("a memory emptied after five seconds without the feed answered %d", got.status)
	}
}

// The identity part's secrets are sealed under the directory's key: when the key service cannot be reached, a server that does
// not hold the key refuses every sign-in and every session with 503 and Retry-After: 1 (it fails closed and says the server is
// unavailable), and works again when the key service is back. A session id nobody has is answered the same, after the same
// work with the key, so neither the answer nor its time tells whether an id is a session's.
func TestSignInFailsClosedWhenTheKeyServiceIsUnavailable(t *testing.T) {
	w := newWorld(t)
	first := w.server()
	auth := webauthntest.New(origin, "launchway.test")
	user := newBrowser("192.0.2.120")
	p := first.setup(user, auth)
	other := w.server()
	other.provider.setDown(true)
	nobody := newBrowser("192.0.2.123")
	nobody.cookies[access.SessionCookie] = access.NewTokenText(t)
	for name, got := range map[string]reply{
		"a session":              other.do(user, "GET", "/v1/access/me", nil),
		"a session nobody has":   other.do(nobody, "GET", "/v1/access/me", nil),
		"the start of a sign-in": other.do(newBrowser("192.0.2.121"), "POST", "/v1/access/sign-in/start", map[string]any{}),
	} {
		if got.status != 503 || got.header.Get("Retry-After") != "1" || got.code(t) != "unavailable" {
			t.Errorf("%s with the key service down: %d %s", name, got.status, got.body)
		}
	}
	b := newBrowser("192.0.2.122")
	start := first.do(b, "POST", "/v1/access/sign-in/start", map[string]any{})
	var o access.RequestOptions
	if err := json.Unmarshal(start.body, &o); err != nil {
		t.Fatal(err)
	}
	as, err := auth.Assert(o.Challenge, p)
	if err != nil {
		t.Fatal(err)
	}
	if got := other.do(b, "POST", "/v1/access/sign-in/finish", map[string]any{"credential": as}); got.status != 503 || got.code(t) != "unavailable" {
		t.Errorf("the end of a sign-in with the key service down: %d %s", got.status, got.body)
	}
	other.provider.setDown(false)
	if status, _ := other.me(user); status != 200 {
		t.Errorf("a session with the key service back: %d", status)
	}
}
