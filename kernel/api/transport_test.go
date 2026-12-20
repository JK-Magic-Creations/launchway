package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

type transportBackendFunc func(http.ResponseWriter, *http.Request, api.TransportCall)

func (f transportBackendFunc) ServeTransport(w http.ResponseWriter, r *http.Request, call api.TransportCall) {
	f(w, r, call)
}

type transportAuthnFunc func(context.Context, string) (api.Principal, error)

func (f transportAuthnFunc) AuthenticateTransport(ctx context.Context, header string) (api.Principal, error) {
	return f(ctx, header)
}

type transportAuthzFunc func(context.Context, api.AuthzRequest) error

func (f transportAuthzFunc) Authorize(ctx context.Context, req api.AuthzRequest) error {
	return f(ctx, req)
}

type transportWorld struct {
	cell  *admin.Cell
	scope tenancy.Scope
	rec   *recordtest.MemoryRecorder
	units *work.Checker
}

func newTransportWorld(t *testing.T) *transportWorld {
	t.Helper()
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "acme")
	rec := recordtest.Memory()
	if err := rec.Registry().Declare("example", entry.Spec{Kind: "example.push_recorded", Explain: "A transport push was recorded.", Fields: []entry.Field{
		{Name: "ref", Type: entry.FieldString, Max: 32},
	}}); err != nil {
		t.Fatal(err)
	}
	return &transportWorld{cell: cell, scope: scope, rec: rec, units: wall.Checker(t, cell)}
}

func (w *transportWorld) config(backend api.TransportBackend) api.TransportConfig {
	return api.TransportConfig{Module: "example", Path: "/git/{org}/{name}", Routes: []string{"info/refs", "git-upload-pack", "git-receive-pack"},
		ValidateName: func(string) error { return nil }, Backend: backend, Organizations: api.CellOrganizations(w.cell), Recorder: w.rec, Units: w.units, Clock: clock.NewFake(time.Unix(1_700_000_000, 0)), Reserved: func(word string) bool { return word == "git" },
		Decide: func(context.Context, *work.Unit, string, string, func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
			return uuid.Nil, 0, false, nil
		}}
}

func transportCallMatches(call api.TransportCall, repository uuid.UUID) bool {
	return call.Allowed && call.Repository == repository && call.RepositoryVersion == 7 && !call.StartBy.IsZero() && call.Record != nil
}

func transportPermissionMatches(req api.AuthzRequest, principal api.Principal, org uuid.UUID) bool {
	return req.Principal == principal && req.Permission == "git.push" && req.Organization.ID() == org
}

func transportRecordMatches(id uuid.UUID, repository uuid.UUID, updates map[string]api.RefUpdate) bool {
	return id == repository && updates["refs/heads/main"].Old == "old" && updates["refs/heads/main"].New == "new"
}

func TestTheTransportDoorEndsTheDecideUnitBeforeStreamingAndRecordsInAnotherUnit(t *testing.T) {
	w := newTransportWorld(t)
	repository := uuid.New()
	principal := api.Principal{ID: uuid.New(), Kind: entry.ActorPerson, Via: entry.ViaToken}
	var unit *work.Unit
	var recordErr error
	unitEnded, permission, validCall, validNames, validRecord, headerOK := false, false, false, false, false, false
	backend := transportBackendFunc(func(out http.ResponseWriter, _ *http.Request, call api.TransportCall) {
		call = call.Resolve(t.Context())
		unitEnded = errors.Is(unit.Err(), work.ErrUnitEnded)
		validCall = transportCallMatches(call, repository)
		recordErr = call.Record(t.Context(), map[string]api.RefUpdate{"refs/heads/main": {Old: "old", New: "new"}})
		out.WriteHeader(http.StatusOK)
	})
	cfg := w.config(backend)
	cfg.PushEnabled = true
	cfg.Authenticator = transportAuthnFunc(func(_ context.Context, header string) (api.Principal, error) {
		headerOK = header == "test-only-not-a-secret"
		return principal, nil
	})
	cfg.Authorizer = transportAuthzFunc(func(_ context.Context, req api.AuthzRequest) error {
		permission = transportPermissionMatches(req, principal, w.scope.Organization().ID())
		return nil
	})
	cfg.Decide = func(ctx context.Context, u *work.Unit, name, operation string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
		unit = u
		validNames = name == "open" && operation == api.TransportReceive
		return repository, 7, true, authorize(ctx, "git.push")
	}
	cfg.Record = func(ctx context.Context, u *work.Unit, id uuid.UUID, updates map[string]api.RefUpdate) error {
		validRecord = transportRecordMatches(id, repository, updates)
		return u.Record(ctx, entry.Entry{Kind: "example.push_recorded", Target: entry.Ref{Kind: "example.repository", ID: id}, Facts: map[string]any{"ref": "refs/heads/main"}})
	}
	handler, err := api.NewTransport(cfg)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/git/acme/open.git/git-receive-pack", nil)
	req.Header.Set("Authorization", "test-only-not-a-secret")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("the transport answered %d", res.Code)
	}
	for name, ok := range map[string]bool{"unit ended": unitEnded, "permission": permission, "call": validCall, "names": validNames, "record": validRecord, "header": headerOK} {
		if !ok {
			t.Errorf("%s was not proved", name)
		}
	}
	if recordErr != nil {
		t.Errorf("the write unit failed: %v", recordErr)
	}
	if len(w.rec.Entries()) == 0 {
		t.Fatal("the write unit left no ledger entry")
	}
}

func TestTheTransportRefusesCookiesAndEscapedPathsBeforeCallingItsBackend(t *testing.T) {
	w := newTransportWorld(t)
	called := false
	handler, err := api.NewTransport(w.config(transportBackendFunc(func(http.ResponseWriter, *http.Request, api.TransportCall) { called = true })))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ target, cookie string }{
		{"/git/acme/open/info/refs?service=git-upload-pack", "session=test-only-not-a-secret"},
		{"/%2Fgit/acme/open/info/refs?service=git-upload-pack", ""},
		{"/git/acme/%2e%2e/info/refs?service=git-upload-pack", ""},
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, c.target, nil)
		if c.cookie != "" {
			req.Header.Set("Cookie", c.cookie)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != http.StatusForbidden && res.Code != http.StatusBadRequest {
			t.Errorf("%s answered %d", c.target, res.Code)
		}
	}
	if called {
		t.Fatal("an early refusal reached the backend")
	}
}

func TestTheTransportDecideDeadlineReachesTheBackendAsAFailure(t *testing.T) {
	w := newTransportWorld(t)
	var got error
	cfg := w.config(transportBackendFunc(func(out http.ResponseWriter, _ *http.Request, call api.TransportCall) {
		call = call.Resolve(t.Context())
		got = call.Err
		out.WriteHeader(http.StatusServiceUnavailable)
	}))
	cfg.DecideTimeout = 10 * time.Millisecond
	cfg.Decide = func(ctx context.Context, _ *work.Unit, _, _ string, _ func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
		<-ctx.Done()
		return uuid.Nil, 0, false, ctx.Err()
	}
	handler, err := api.NewTransport(cfg)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/git/acme/open/info/refs?service=git-upload-pack", nil)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusServiceUnavailable || !errors.Is(got, context.DeadlineExceeded) {
		t.Fatalf("status %d, error %v", res.Code, got)
	}
}

func TestTheTransportConfigurationIsChecked(t *testing.T) {
	w := newTransportWorld(t)
	valid := w.config(transportBackendFunc(func(http.ResponseWriter, *http.Request, api.TransportCall) {}))
	for _, tune := range []func(*api.TransportConfig){
		func(c *api.TransportConfig) { c.Path = "/git/{org}" },
		func(c *api.TransportConfig) { c.Module = "" },
		func(c *api.TransportConfig) { c.ValidateName = nil },
		func(c *api.TransportConfig) { c.Decide = nil },
		func(c *api.TransportConfig) { c.Backend = nil },
		func(c *api.TransportConfig) { c.Organizations = nil },
		func(c *api.TransportConfig) { c.Recorder = nil },
		func(c *api.TransportConfig) { c.Units = nil },
		func(c *api.TransportConfig) { c.Clock = nil },
		func(c *api.TransportConfig) { c.Routes = nil },
		func(c *api.TransportConfig) { c.Routes = []string{"/info/refs"} },
	} {
		cfg := valid
		tune(&cfg)
		if _, err := api.NewTransport(cfg); err == nil {
			t.Fatal("an invalid transport configuration was accepted")
		}
	}
}

// The bare path serves the whole host: an address is /{organization}/{repository}.git/<route>, anything else (the root, a path of
// the old /git/ prefix, a name without .git) is not the transport's and never reaches the backend.
func TestTheBareAddressIsTheWholeHostAndOnlyItsAddressesReachTheDecision(t *testing.T) {
	w := newTransportWorld(t)
	served := 0
	cfg := w.config(transportBackendFunc(func(rw http.ResponseWriter, _ *http.Request, _ api.TransportCall) {
		served++
		rw.WriteHeader(http.StatusOK)
	}))
	cfg.Path = "/{org}/{name}"
	handler, err := api.NewTransport(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for target, want := range map[string]int{
		"/":                                    http.StatusNotFound,
		"/acme":                                http.StatusNotFound,
		"/git/acme/open.git/info/refs":         http.StatusNotFound,
		"/acme/open/readme":                    http.StatusNotFound,
		"/acme/open.git/HEAD":                  http.StatusForbidden,
		"/acme/open.git/info/refs?service=bad": http.StatusForbidden,
		"/acme/open.git/info/refs?service=git-upload-pack": http.StatusOK, // an address: the backend answers
	} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil))
		if res.Code != want {
			t.Errorf("%s answered %d, want %d", target, res.Code, want)
		}
	}
	if served != 1 {
		t.Errorf("%d backend calls, want 1: only the address of a repository reaches the backend", served)
	}
}

// One door answers at every prefix it is given, longest first, and a path under none of them is not found. With the bare form and
// /git both given, the same repository answers at /acme/open.git/... and at /git/acme/open.git/...; with the bare form alone the
// /git form is not found; and the word of a prefix never begins the bare form, so /git/open.git/... is not the repository open of
// an Organization named git.
func TestOneDoorAnswersAtEveryPrefixItIsGivenAndOnlyThose(t *testing.T) {
	w := newTransportWorld(t)
	served := map[string]int{}
	backend := transportBackendFunc(func(rw http.ResponseWriter, r *http.Request, _ api.TransportCall) {
		served[r.URL.Path]++
		rw.WriteHeader(http.StatusOK)
	})
	door := func(prefixes ...string) http.Handler {
		cfg := w.config(backend)
		cfg.Path = "/{org}/{name}"
		cfg.Prefixes = prefixes
		cfg.Reserved = func(word string) bool { return word == "git" }
		handler, err := api.NewTransport(cfg)
		if err != nil {
			t.Fatal(err)
		}
		return handler
	}
	ask := func(h http.Handler, target string) int {
		res := httptest.NewRecorder()
		h.ServeHTTP(res, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil))
		return res.Code
	}
	const bare, old = "/acme/open.git/info/refs?service=git-upload-pack", "/git/acme/open.git/info/refs?service=git-upload-pack"
	both := door("", "/git")
	if ask(both, bare) != http.StatusOK || ask(both, old) != http.StatusOK {
		t.Errorf("both forms configured: the bare form answered %d and the /git form %d, want 200 for both", ask(both, bare), ask(both, old))
	}
	only := door("")
	if got := ask(only, old); got != http.StatusNotFound {
		t.Errorf("/git form with only the bare form configured: %d, want 404", got)
	}
	before := len(served)
	for _, target := range []string{"/git/open.git/info/refs?service=git-upload-pack", "/git/acme/info/refs?service=git-upload-pack"} {
		if got := ask(both, target); got != http.StatusNotFound && got != http.StatusForbidden {
			t.Errorf("%s: %d, want it refused before any Organization is read", target, got)
		}
	}
	if len(served) != before {
		t.Errorf("the word of a prefix began the bare form: %v", served)
	}
}

// The door is not made with a prefix whose first word an Organization may hold, with a prefix that is not one word, with the same
// prefix twice, or with no way to say what is reserved.
func TestADoorWithAPrefixAnOrganizationMayHoldIsNotMade(t *testing.T) {
	w := newTransportWorld(t)
	for name, tune := range map[string]func(*api.TransportConfig){
		"a word an Organization may take": func(c *api.TransportConfig) { c.Prefixes = []string{"", "/acme"} },
		"no way to say what is reserved":  func(c *api.TransportConfig) { c.Prefixes, c.Reserved = []string{"", "/git"}, nil },
		"two words":                       func(c *api.TransportConfig) { c.Prefixes = []string{"/git/more"} },
		"no slash":                        func(c *api.TransportConfig) { c.Prefixes = []string{"git"} },
		"upper case":                      func(c *api.TransportConfig) { c.Prefixes = []string{"/Git"} },
		"the same prefix twice":           func(c *api.TransportConfig) { c.Prefixes = []string{"", "/git", "/git"} },
	} {
		cfg := w.config(transportBackendFunc(func(http.ResponseWriter, *http.Request, api.TransportCall) {}))
		cfg.Path = "/{org}/{name}"
		cfg.Reserved = func(word string) bool { return word == "git" }
		tune(&cfg)
		if _, err := api.NewTransport(cfg); !errors.Is(err, api.ErrTransportPrefix) {
			t.Errorf("%s: %v, want a refusal of the prefix", name, err)
		}
	}
}

// The record of a push is told which of the permissions the config names the pusher holds, and nobody holds none: a permission the
// Authorizer refuses is not held, and one it fails on fails the record.
func TestThePushRecordIsToldWhichPermissionsThePusherHolds(t *testing.T) {
	for name, c := range map[string]struct {
		allow []string
		want  []string
	}{
		"holds both": {[]string{"pipelines.run", "git.push", "other.read"}, []string{"pipelines.run", "other.read"}},
		"holds one":  {[]string{"git.push", "other.read"}, []string{"other.read"}},
		"holds none": {[]string{"git.push"}, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newTransportWorld(t)
			repository := uuid.New()
			principal := api.Principal{ID: uuid.New(), Kind: entry.ActorPerson, Via: entry.ViaToken}
			var got []string
			backend := transportBackendFunc(func(out http.ResponseWriter, _ *http.Request, call api.TransportCall) {
				call = call.Resolve(t.Context())
				if err := call.Record(t.Context(), map[string]api.RefUpdate{"refs/heads/main": {Old: "old", New: "new"}, "refs/tags/v1": {Old: "a", New: "b"}}); err != nil {
					t.Errorf("the record: %v", err)
				}
				out.WriteHeader(http.StatusOK)
			})
			cfg := w.config(backend)
			cfg.PushEnabled = true
			cfg.RecordPermissions = []string{"pipelines.run", "other.read"}
			cfg.Authenticator = transportAuthnFunc(func(context.Context, string) (api.Principal, error) { return principal, nil })
			cfg.Authorizer = transportAuthzFunc(func(_ context.Context, req api.AuthzRequest) error {
				if slices.Contains(c.allow, req.Permission) {
					return nil
				}
				return api.ErrDenied
			})
			cfg.Decide = func(ctx context.Context, _ *work.Unit, _, _ string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
				return repository, 7, true, authorize(ctx, "git.push")
			}
			cfg.Record = func(_ context.Context, _ *work.Unit, _ uuid.UUID, updates map[string]api.RefUpdate) error {
				for _, u := range updates {
					got = u.Held
				}
				return nil
			}
			handler, err := api.NewTransport(cfg)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/git/acme/open.git/git-receive-pack", nil)
			req.Header.Set("Authorization", "test-only-not-a-secret")
			handler.ServeHTTP(httptest.NewRecorder(), req)
			if !slices.Equal(got, c.want) {
				t.Errorf("held %v, want %v", got, c.want)
			}
		})
	}
}
