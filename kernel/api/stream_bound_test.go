package api_test

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// flaky is an authenticator that can be made to fail to answer, as an identity service that is down does.
type flaky struct {
	api.Authenticator
	down atomic.Bool
}

func (f *flaky) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	if f.down.Load() {
		return api.Principal{}, errors.New("the identity service does not answer")
	}
	return f.Authenticator.Authenticate(ctx, r)
}

// passTime lets d pass, fires one heartbeat, waits until the stream has handled it (the heartbeat is the last thing it does), and
// then sends an event so the stream is never idle.
func passTime(w *world, s *sse, d time.Duration) {
	w.tick(d)
	if f := s.next(); f.event != "#" || f.data != "heartbeat" {
		w.t.Fatalf("the stream was expected to go on, and sent %+v", f)
	}
	w.things.feed <- feedItem{Event: "thing", Data: map[string]string{"name": "x"}}
	if err := <-w.things.sendErr; err != nil {
		w.t.Fatal(err)
	}
	s.nextEvent()
}

func flakyWorld(t *testing.T, tweak func(*api.Config)) (*world, *flaky) {
	idp := &flaky{}
	w := newWorld(t, options{tweak: func(_ *world, cfg *api.Config) {
		idp.Authenticator = cfg.Authenticator
		cfg.Authenticator = idp
		if tweak != nil {
			tweak(cfg)
		}
	}})
	return w, idp
}

func TestAStreamThatCannotBeCheckedAgainFewTimesInARowGoesOnAndOneThatKeepsFailingIsClosedAsUnverified(t *testing.T) {
	w, idp := flakyWorld(t, nil)
	s := w.watch("alice")
	idp.down.Store(true)
	for range 2 {
		passTime(w, s, 2100*time.Millisecond)
	}
	// One check that works resets the count: two more failures are again survived.
	idp.down.Store(false)
	passTime(w, s, 2100*time.Millisecond)
	idp.down.Store(true)
	for range 2 {
		passTime(w, s, 2100*time.Millisecond)
	}
	// The third failure in a row closes it, with a reason the client may retry at once.
	w.tick(2100 * time.Millisecond)
	closedWith(t, s, api.ReasonUnverified)
}

func TestAStreamThatWasNotCheckedForTooLongIsClosedAsUnverifiedWhateverTheNumberOfFailures(t *testing.T) {
	w, idp := flakyWorld(t, func(cfg *api.Config) {
		cfg.StreamRecheckFailures = 1000
		cfg.StreamUnverifiedMax = 3 * time.Second
	})
	s := w.watch("alice")
	idp.down.Store(true)
	passTime(w, s, 2100*time.Millisecond)
	w.tick(2100 * time.Millisecond)
	closedWith(t, s, api.ReasonUnverified)
}

func TestAStreamIsRefusedAtAcceptWhenTheOrganizationIsNotActiveAndThatIsNotRetryable(t *testing.T) {
	w := newWorld(t, options{})
	org, err := w.orgs.Organization(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.cell.Suspend(t.Context(), org.ID()); err != nil {
		t.Fatal(err)
	}
	_, refused := w.openStream(watchPath, "alice")
	if refused == nil || refused.status != 403 || refused.code(t) != "organization_suspended" || refused.header.Get("Retry-After") != "" {
		t.Fatalf("a stream of a suspended Organization: %+v", refused)
	}
	// Whoever may not use the Organization still learns nothing about it.
	if _, refused = w.openStream("/v1/organizations/globex/thing-events", "alice"); refused == nil || refused.status != 404 {
		t.Errorf("a stranger asking about a stream: %+v", refused)
	}
}
