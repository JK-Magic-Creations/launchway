package api_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// slotLedger is a stream limiter that counts: how many slots are held, and an event for each slot taken and given back, so a
// test can wait for the last of them without waiting for a time.
type slotLedger struct {
	api.RateLimiter
	held   atomic.Int64
	taken  atomic.Int64
	given  atomic.Int64
	events chan struct{}
	after  func()
}

func (l *slotLedger) AcquireStream(_ context.Context, _ api.RateKey) (func(), api.RateDecision) {
	l.held.Add(1)
	l.taken.Add(1)
	l.events <- struct{}{}
	if l.after != nil {
		l.after()
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			l.held.Add(-1)
			l.given.Add(1)
			l.events <- struct{}{}
		})
	}, api.RateDecision{Allowed: true}
}

// stageHooks wraps the hooks of the request path so a test can end the request at a chosen stage.
type stageHooks struct {
	at     string
	cancel atomic.Pointer[context.CancelFunc]
}

func (h *stageHooks) fire(stage string) {
	if h.at != stage {
		return
	}
	if c := h.cancel.Load(); c != nil {
		(*c)()
	}
}

type hookedAuthn struct {
	api.Authenticator
	h *stageHooks
}

func (a hookedAuthn) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	p, err := a.Authenticator.Authenticate(ctx, r)
	a.h.fire("authenticate")
	return p, err
}

type hookedAuthz struct {
	api.Authorizer
	h *stageHooks
}

func (a hookedAuthz) Authorize(ctx context.Context, req api.AuthzRequest) error {
	err := a.Authorizer.Authorize(ctx, req)
	a.h.fire("authorize")
	return err
}

// knownOrgs answers from Organizations looked up beforehand, so a request whose context has ended still reaches every later stage.
type knownOrgs struct {
	api.Organizations
	h     *stageHooks
	known map[string]tenancy.Organization
}

func (o knownOrgs) Organization(_ context.Context, slug string) (tenancy.Organization, error) {
	org, ok := o.known[slug]
	o.h.fire("organization")
	if !ok {
		return org, tenancy.ErrNotFound
	}
	return org, nil
}

type hookedLimiter struct {
	*slotLedger
	h *stageHooks
}

func (l hookedLimiter) Allow(ctx context.Context, key api.RateKey) api.RateDecision {
	d := l.RateLimiter.Allow(ctx, key)
	l.h.fire("limit")
	return d
}

type quiet struct{}

func (quiet) Record(context.Context, api.AuditRecord) error { return nil }

func (l *slotLedger) settle(t *testing.T, want int) {
	t.Helper()
	for range want {
		select {
		case <-l.events:
		case <-t.Context().Done():
			t.Fatal("the test ended while slots were still being counted")
		}
	}
}

// drain keeps the test handler's two signal channels empty while many streams are opened and ended.
func drain(t *testing.T, th *things) func() {
	ctx, stop := context.WithCancel(t.Context())
	task := spawn.Go(ctx, "drain-signals", func(ctx context.Context) error {
		for {
			select {
			case <-th.watching:
			case <-th.ended:
			case <-ctx.Done():
				return nil
			}
		}
	})
	return func() {
		stop()
		if err := task.Wait(t.Context()); err != nil {
			t.Log(err)
		}
	}
}

// requestEndedAt opens the stream route 1,000 times; at the stage the request's context is cancelled (the client leaves) or, when
// expired is set, the context carries a deadline that has passed. Whatever happens, every slot taken is given back.
func requestEndedAt(t *testing.T, stage string, expired bool, rounds int) {
	hooks := &stageHooks{at: stage}
	ledger := &slotLedger{events: make(chan struct{}, 8)}
	w := newWorld(t, options{tweak: func(w *world, cfg *api.Config) {
		ledger.RateLimiter = api.NewTokenBucket(w.clk, api.BucketConfig{Caller: api.Bucket{PerSecond: 1e9, Burst: 1 << 30}, Organization: api.Bucket{PerSecond: 1e9, Burst: 1 << 30}, StreamsPerCaller: 100, StreamsPerOrganization: 100, MaxKeys: 100})
		cfg.Limiter = hookedLimiter{slotLedger: ledger, h: hooks}
		cfg.Authenticator = hookedAuthn{Authenticator: cfg.Authenticator, h: hooks}
		cfg.Authorizer = hookedAuthz{Authorizer: cfg.Authorizer, h: hooks}
		acme, err := w.orgs.Organization(t.Context(), "acme")
		if err != nil {
			t.Fatal(err)
		}
		cfg.Organizations = knownOrgs{Organizations: cfg.Organizations, h: hooks, known: map[string]tenancy.Organization{"acme": acme}}
		cfg.Auditor = quiet{}
		ledger.after = func() { hooks.fire("slots") }
	}})
	stop := drain(t, w.things)
	defer stop()
	for i := range rounds {
		ctx, cancel := context.WithCancel(t.Context())
		if expired {
			cancel()
			ctx, cancel = context.WithDeadline(t.Context(), time.Unix(0, 0))
		}
		hooks.cancel.Store(&cancel)
		req := httptest.NewRequestWithContext(ctx, "GET", watchPath, nil).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer alice")
		rec := httptest.NewRecorder()
		w.srv.ServeHTTP(rec, req)
		cancel()
		if _, err := io.Copy(io.Discard, rec.Body); err != nil {
			t.Fatal(err)
		}
		// Every stage runs whatever the context says, so two slots are taken and two given back, in this round or after it.
		ledger.settle(t, 4)
		if got := ledger.held.Load(); got != 0 {
			t.Fatalf("round %d: %d stream slots are still held", i, got)
		}
	}
	if ledger.taken.Load() != ledger.given.Load() {
		t.Fatalf("slots taken %d, given back %d", ledger.taken.Load(), ledger.given.Load())
	}
}

func TestAStreamSlotIsGivenBackWhenTheClientLeavesAtAnyStageOfTheAccept(t *testing.T) {
	for _, stage := range []string{"authenticate", "limit", "organization", "authorize", "slots"} {
		t.Run(stage, func(t *testing.T) { requestEndedAt(t, stage, false, 1000) })
	}
}

func TestAStreamSlotIsGivenBackWhenTheRequestTimesOutAtAnyStageOfTheAccept(t *testing.T) {
	for _, stage := range []string{"authenticate", "limit", "organization", "authorize", "slots"} {
		t.Run(stage, func(t *testing.T) { requestEndedAt(t, stage, true, 1000) })
	}
}
