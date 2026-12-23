package api_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// holder lets everyone in as the world's authorizer does, and refuses them in the transaction of the change once it is told to: a caller
// who was removed between the two.
type holder struct {
	api.UnitAuthorizer
	gone  atomic.Bool
	asked atomic.Int64
}

func (h *holder) HoldCaller(_ context.Context, _ tenancy.Tx, req api.AuthzRequest) error {
	h.asked.Add(1)
	if h.gone.Load() || req.OperationID == "" || req.Organization.IsZero() {
		return api.ErrDenied
	}
	return nil
}

// The caller of a change is asked about once more in its transaction, before the handler and before a stored answer is given again. A read
// asks once.
func TestTheCallerOfAChangeIsHeldInItsTransaction(t *testing.T) {
	h := &holder{}
	w := newWorld(t, options{tweak: func(w *world, cfg *api.Config) {
		h.UnitAuthorizer = w.authz
		cfg.Authorizer = api.RefuseAgentDecisions(h)
	}})
	post := func() reply { return w.do("POST", thingsPath, "alice", `{"name":"one"}`, keyHeader, "key-0000021") }
	if r := post(); r.status != 201 || h.asked.Load() != 1 {
		t.Fatalf("a change: %d %s, asked %d times", r.status, r.body, h.asked.Load())
	}
	if r := w.do("GET", thingsPath, "alice", ""); r.status != 200 || h.asked.Load() != 1 {
		t.Errorf("a read: %d, asked %d times", r.status, h.asked.Load())
	}
	h.gone.Store(true)
	made := w.things.created.Load()
	if r := post(); r.status != 404 {
		t.Errorf("the stored answer after the caller was removed: %d %s", r.status, r.body)
	}
	if r := w.do("POST", thingsPath, "alice", `{"name":"two"}`, keyHeader, "key-0000022"); r.status != 404 || w.things.created.Load() != made {
		t.Errorf("a change after the caller was removed: %d %s", r.status, r.body)
	}
}

// fickle is the world's authorizer that refuses from a number of questions on: the caller lost the right between two of them.
type fickle struct {
	api.Authorizer
	good  int64
	asked atomic.Int64
}

func (f *fickle) Authorize(ctx context.Context, req api.AuthzRequest) error {
	if f.asked.Add(1) > f.good {
		return api.ErrDenied
	}
	return f.Authorizer.Authorize(ctx, req)
}

// How long a body takes is up to whoever sends it, so the caller is asked about again once it is there, before anything is said of it.
func TestTheCallerIsAskedAboutAgainOnceTheBodyIsRead(t *testing.T) {
	f := &fickle{good: 1}
	w := newWorld(t, options{tweak: func(w *world, cfg *api.Config) {
		f.Authorizer = w.authz
		cfg.Authorizer = f
	}})
	for _, body := range []string{`{"name":"one"}`, `{"not":"of the contract"}`} {
		f.asked.Store(0)
		if r := w.do("POST", thingsPath, "alice", body, keyHeader, "key-0000031"); r.status != 404 || w.things.created.Load() != 0 {
			t.Errorf("%s: %d %s", body, r.status, r.body)
		}
	}
	f.asked.Store(0)
	if r := w.do("GET", thingsPath, "alice", ""); r.status != 200 {
		t.Errorf("a request without a body is asked about once: %d %s", r.status, r.body)
	}
}

// revocable is the world's authenticator whose credentials can end while a request is under way.
type revocable struct {
	api.Authenticator
	ended atomic.Pointer[error]
	asked atomic.Int64
}

func (r *revocable) RecheckCredential(context.Context, api.Principal) error {
	r.asked.Add(1)
	if err := r.ended.Load(); err != nil {
		return *err
	}
	return nil
}

// Whether the credential still holds is asked once the body is there, before what the caller may do: one that ended is answered as it would
// be at the start, and a failure to ask lets nobody through. A request with no body is not asked about again.
func TestTheCredentialIsAskedAboutAgainOnceTheBodyIsRead(t *testing.T) {
	r := &revocable{}
	w := newWorld(t, options{tweak: func(_ *world, cfg *api.Config) {
		r.Authenticator = cfg.Authenticator
		cfg.Authenticator = r
	}})
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{{api.ErrUnauthenticated, 401, "unauthenticated"}, {errors.New("the database is away"), 503, "unavailable"}} {
		r.ended.Store(&c.err)
		if got := w.do("POST", thingsPath, "alice", `{"name":"one"}`, keyHeader, "key-0000041"); got.status != c.status || got.code(t) != c.code || w.things.created.Load() != 0 {
			t.Errorf("%v: %d %s", c.err, got.status, got.body)
		}
	}
	if n := r.asked.Load(); n != 2 {
		t.Errorf("asked %d times", n)
	}
	if got := w.do("GET", thingsPath, "alice", ""); got.status != 200 || r.asked.Load() != 2 {
		t.Errorf("a request without a body: %d, asked %d times", got.status, r.asked.Load())
	}
}
