package role

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// Callers with no sign-in have half the slots together and a few each, so that public repositories cannot take them all.
func TestCallersWithNoSignInCannotTakeEverySlot(t *testing.T) {
	limits, err := Limits{MaxConcurrent: 12}.withDefaults()
	if err != nil {
		t.Fatal(err)
	}
	if limits.MaxAnonymous != 6 || limits.MaxPerAnonymous != 4 || limits.AnonymousMaxDuration != 30*time.Minute {
		t.Fatalf("the defaults: %d, %d, %v", limits.MaxAnonymous, limits.MaxPerAnonymous, limits.AnonymousMaxDuration)
	}
	l := newLimiter(limits, clock.NewFake(time.Unix(0, 0)))
	take := func(caller string) (func(), error) {
		return l.acquireAnonymous(t.Context(), caller, time.Millisecond, nil)
	}
	var first func()
	for i := range 4 {
		release, refused := take("anonymous 192.0.2.1")
		if refused != nil {
			t.Fatalf("slot %d of one address: %v", i+1, refused)
		}
		first = release
	}
	if _, err = take("anonymous 192.0.2.1"); !errors.Is(err, errCallerCap) {
		t.Errorf("a fifth for one address: %v", err)
	}
	for range 2 {
		if _, err = take("anonymous 192.0.2.2"); err != nil {
			t.Fatalf("another address: %v", err)
		}
	}
	if _, err = take("anonymous 192.0.2.3"); !errors.Is(err, errBusy) {
		t.Errorf("past half of the slots: %v", err)
	}
	if _, err = l.acquire(t.Context(), "alice", time.Millisecond, nil); err != nil {
		t.Errorf("a signed-in caller: %v", err)
	}
	first()
	if _, err = take("anonymous 192.0.2.3"); err != nil {
		t.Errorf("after one left: %v", err)
	}
}

// Over HTTP: with its share of the slots taken, an anonymous fetch of a public repository is refused at once, and a signed-in
// one is served.
func TestAnAnonymousFetchPastItsShareIsRefused(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Limits.MaxConcurrent, c.Limits.MaxAnonymous = 4, 1 })
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true})
	advertise := func() int {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, h.url(org, repo)+"/info/refs?service=git-upload-pack", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := h.http.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if err = resp.Body.Close(); err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode
	}
	if got := advertise(); got != http.StatusOK {
		t.Fatalf("with room: %d", got)
	}
	// The first request's place is given back a moment after its answer.
	var release func()
	for tries := 0; release == nil; tries++ {
		if got, err := h.srv.slots.acquireAnonymous(t.Context(), "anonymous 198.51.100.9", time.Second, nil); err == nil {
			release = got
		} else if tries == 5000 {
			t.Fatal("the place did not come back")
		} else if werr := wait.For(t.Context(), "the first request's place", time.Millisecond); werr != nil {
			t.Fatal(werr)
		}
	}
	defer release()
	if got := advertise(); got != http.StatusServiceUnavailable {
		t.Errorf("past the share of those with no sign-in: %d", got)
	}
}
