package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"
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
		ValidateName: func(string) error { return nil }, Backend: backend, Permissions: map[string][]string{api.TransportFetch: {"git.read"}, api.TransportReceive: {"git.push", "git.read"}}, Organizations: api.CellOrganizations(w.cell), Recorder: w.rec, Units: w.units, Clock: clock.NewFake(time.Unix(1_700_000_000, 0)), Reserved: func(word string) bool { return word == "git" },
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

// A token has a limit of its own on the transport: once it has used its burst a request of it is refused before any Organization is
// read, with an error the backend can tell; another token and an anonymous caller are not held by it.
func TestATokenHasALimitOfItsOwnOnTheTransport(t *testing.T) {
	w := newTransportWorld(t)
	busy := api.Principal{ID: uuid.New(), Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: uuid.New()}
	other := api.Principal{ID: busy.ID, Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: uuid.New()}
	var errs []error
	cfg := w.config(transportBackendFunc(func(out http.ResponseWriter, _ *http.Request, call api.TransportCall) {
		call = call.Resolve(t.Context())
		errs = append(errs, call.Err)
		out.WriteHeader(http.StatusOK)
	}))
	cfg.Limiter = api.NewTokenBucket(cfg.Clock, api.BucketConfig{Token: api.Bucket{PerSecond: 1, Burst: 2}, MaxKeys: 100})
	cfg.Authenticator = transportAuthnFunc(func(_ context.Context, header string) (api.Principal, error) {
		switch header {
		case "busy":
			return busy, nil
		case "other":
			return other, nil
		}
		return api.Principal{}, nil
	})
	handler, err := api.NewTransport(cfg)
	if err != nil {
		t.Fatal(err)
	}
	send := func(header string) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/git/acme/open/info/refs?service=git-upload-pack", nil)
		req.Header.Set("Authorization", header)
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}
	for _, header := range []string{"busy", "busy", "busy", "other", "", "", ""} {
		send(header)
	}
	if len(errs) != 7 {
		t.Fatalf("%d requests reached the backend", len(errs))
	}
	for i, want := range []bool{false, false, true, false, false, false, false} {
		if got := errors.Is(errs[i], api.ErrRateLimited); got != want {
			t.Errorf("request %d: rate limited %v, want %v (%v)", i, got, want, errs[i])
		}
	}
}

// The Authorizer is asked outside the decision's unit: one that reads a grant opens a transaction of its own, which inside the unit's
// is refused. A caller whose Authorizer does so is allowed or refused as it answers, never failed.
func TestTheTransportAsksItsAuthorizerOutsideTheDecideUnit(t *testing.T) {
	w := newTransportWorld(t)
	principal := api.Principal{ID: uuid.New(), Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: uuid.New()}
	var asked int
	var inDecide bool
	cfg := w.config(transportBackendFunc(func(out http.ResponseWriter, _ *http.Request, call api.TransportCall) {
		call = call.Resolve(t.Context())
		if call.Err != nil || !call.Allowed {
			t.Errorf("the decision: allowed %v, error %v", call.Allowed, call.Err)
		}
		out.WriteHeader(http.StatusOK)
	}))
	cfg.Authenticator = transportAuthnFunc(func(context.Context, string) (api.Principal, error) { return principal, nil })
	cfg.Authorizer = transportAuthzFunc(func(ctx context.Context, _ api.AuthzRequest) error {
		asked++
		if inDecide {
			t.Error("the Authorizer was asked while the decide unit held its connection")
		}
		return wall.InOrg(ctx, w.scope, tenancy.Options{ReadOnly: true}, func(context.Context, tenancy.Tx) error { return nil })
	})
	cfg.Decide = func(ctx context.Context, _ *work.Unit, _ string, _ string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
		inDecide = true
		defer func() { inDecide = false }()
		if err := authorize(ctx, "git.read"); err != nil {
			return uuid.Nil, 0, false, err
		}
		if err := authorize(ctx, "git.admin"); !errors.Is(err, api.ErrDenied) {
			t.Errorf("a permission the transport was not told of: %v", err)
		}
		return uuid.New(), 1, true, nil
	}
	handler, err := api.NewTransport(cfg)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/git/acme/open/info/refs?service=git-upload-pack", nil)
	req.Header.Set("Authorization", "test-only-not-a-secret")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK || asked != 1 {
		t.Errorf("the transport answered %d after asking the Authorizer %d times (once, for the one permission the fetch asks first)", res.Code, asked)
	}
}

// transportHandler is a transport that answers 200 to every request it is let serve, with the authenticator and Authorizer given.
func transportHandler(t *testing.T, w *transportWorld, authn api.TransportAuthenticator, authz api.Authorizer, tune func(*api.TransportConfig)) http.Handler {
	t.Helper()
	cfg := w.config(transportBackendFunc(func(out http.ResponseWriter, _ *http.Request, call api.TransportCall) {
		call.Resolve(t.Context())
		out.WriteHeader(http.StatusOK)
	}))
	cfg.Authenticator, cfg.Authorizer = authn, authz
	cfg.Decide = func(ctx context.Context, _ *work.Unit, _ string, _ string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
		if err := authorize(ctx, "git.read"); err != nil {
			return uuid.Nil, 0, false, err
		}
		return uuid.New(), 1, true, nil
	}
	if tune != nil {
		tune(&cfg)
	}
	handler, err := api.NewTransport(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func transportGet(handler http.Handler, remote string, header http.Header) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/git/acme/open/info/refs?service=git-upload-pack", nil)
	req.RemoteAddr = remote
	for name, values := range header {
		req.Header[name] = values
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	return res
}

// The authenticator is told the address the request is counted against, as the API door tells its own, so the use of a token over
// this transport is noted from where it came: the peer's, or, from a peer the server trusts, the client the proxy names.
func TestTheTransportTellsItsAuthenticatorWhereTheRequestCameFrom(t *testing.T) {
	w := newTransportWorld(t)
	var got string
	authn := transportAuthnFunc(func(ctx context.Context, _ string) (api.Principal, error) {
		got = api.RequestAddress(ctx)
		return api.Principal{}, nil
	})
	tune := func(cfg *api.TransportConfig) {
		network, err := forwarded.New([][]netip.Prefix{{netip.MustParsePrefix("192.0.2.0/24")}})
		if err != nil {
			t.Fatal(err)
		}
		cfg.TrustedProxies = network
	}
	handler := transportHandler(t, w, authn, api.DenyAll(), tune)
	for name, c := range map[string]struct {
		remote, forwarded, want string
	}{
		"the peer":                         {"198.51.100.4:5000", "", "198.51.100.4"},
		"a peer that is not trusted":       {"198.51.100.4:5000", "203.0.113.9", "198.51.100.4"},
		"the client a trusted proxy names": {"192.0.2.7:5000", "203.0.113.9", "203.0.113.9"},
	} {
		header := http.Header{"Authorization": {"test-only-not-a-secret"}}
		if c.forwarded != "" {
			header.Set("X-Forwarded-For", c.forwarded)
		}
		got = ""
		transportGet(handler, c.remote, header)
		if got != c.want {
			t.Errorf("%s: the authenticator was told %q, want %q", name, got, c.want)
		}
	}
}

// A request with more than one Authorization header is refused before any credential is read, as the API door refuses it: which of
// them is the credential is not for the server to guess.
func TestTheTransportRefusesMoreThanOneAuthorizationHeader(t *testing.T) {
	w := newTransportWorld(t)
	asked := 0
	authn := transportAuthnFunc(func(context.Context, string) (api.Principal, error) {
		asked++
		return api.Principal{}, nil
	})
	handler := transportHandler(t, w, authn, api.DenyAll(), nil)
	res := transportGet(handler, "198.51.100.4:5000", http.Header{"Authorization": {"one", "two"}})
	if res.Code != http.StatusBadRequest || asked != 0 {
		t.Errorf("two Authorization headers: %d after %d credential checks", res.Code, asked)
	}
	if res = transportGet(handler, "198.51.100.4:5000", http.Header{"Authorization": {"one"}}); res.Code == http.StatusBadRequest || asked != 1 {
		t.Errorf("one Authorization header: %d after %d credential checks", res.Code, asked)
	}
}

// An anonymous caller is never put to the Authorizer: only a caller who has authenticated is asked.
func TestTheTransportNeverAsksItsAuthorizerAboutAnAnonymousCaller(t *testing.T) {
	w := newTransportWorld(t)
	asked := 0
	authz := transportAuthzFunc(func(context.Context, api.AuthzRequest) error {
		asked++
		return nil
	})
	authn := transportAuthnFunc(func(context.Context, string) (api.Principal, error) { return api.Principal{}, nil })
	handler := transportHandler(t, w, authn, authz, nil)
	transportGet(handler, "198.51.100.4:5000", http.Header{})
	transportGet(handler, "198.51.100.4:5000", http.Header{"Authorization": {"test-only-not-a-secret"}})
	if asked != 0 {
		t.Errorf("the Authorizer was asked %d times about an anonymous caller", asked)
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

// An Authorizer that fails, and does not refuse, when what the pusher holds is asked does not lose the record of a push that is on disk:
// the push is recorded holding nothing, marked as not read.
func TestAPushIsRecordedWhenWhatThePusherHoldsCannotBeRead(t *testing.T) {
	w := newTransportWorld(t)
	repository := uuid.New()
	principal := api.Principal{ID: uuid.New(), Kind: entry.ActorPerson, Via: entry.ViaToken}
	var recorded []api.RefUpdate
	backend := transportBackendFunc(func(out http.ResponseWriter, _ *http.Request, call api.TransportCall) {
		call = call.Resolve(t.Context())
		if err := call.Record(t.Context(), map[string]api.RefUpdate{"refs/heads/main": {Old: "old", New: "new"}}); err != nil {
			t.Errorf("the record was lost: %v", err)
		}
		out.WriteHeader(http.StatusOK)
	})
	cfg := w.config(backend)
	cfg.PushEnabled = true
	cfg.RecordPermissions = []string{"pipelines.run"}
	cfg.Authenticator = transportAuthnFunc(func(context.Context, string) (api.Principal, error) { return principal, nil })
	cfg.Authorizer = transportAuthzFunc(func(_ context.Context, req api.AuthzRequest) error {
		if req.Permission == "pipelines.run" {
			return errors.New("the authorizer is busy")
		}
		return nil
	})
	cfg.Decide = func(ctx context.Context, _ *work.Unit, _, _ string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
		return repository, 7, true, authorize(ctx, "git.push")
	}
	cfg.Record = func(_ context.Context, _ *work.Unit, _ uuid.UUID, updates map[string]api.RefUpdate) error {
		for _, u := range updates {
			recorded = append(recorded, u)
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
	if len(recorded) != 1 || len(recorded[0].Held) != 0 || !recorded[0].HeldUnknown {
		t.Errorf("what was recorded: %+v", recorded)
	}
}

// Each decision holds a database connection, so only so many are made at once; the rest wait, and are told to come back when
// their time runs out.
func TestTheTransportDecidesOnlySoManyAtOnce(t *testing.T) {
	w := newTransportWorld(t)
	inside, leave := make(chan struct{}), make(chan struct{})
	authn := transportAuthnFunc(func(context.Context, string) (api.Principal, error) {
		inside <- struct{}{}
		<-leave
		return api.Principal{}, nil
	})
	var errs sync.Map
	cfg := w.config(transportBackendFunc(func(out http.ResponseWriter, r *http.Request, call api.TransportCall) {
		errs.Store(r.RemoteAddr, call.Resolve(r.Context()).Err)
		out.WriteHeader(http.StatusOK)
	}))
	cfg.Authenticator, cfg.MaxDeciding, cfg.DecideTimeout = authn, 1, time.Second
	handler, err := api.NewTransport(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var first sync.WaitGroup
	first.Go(func() { transportGet(handler, "198.51.100.4:1", nil) })
	<-inside
	transportGet(handler, "198.51.100.5:1", nil)
	close(leave)
	first.Wait()
	got, _ := errs.Load("198.51.100.5:1")
	if refusal, ok := got.(error); !ok || !errors.Is(refusal, api.ErrRateLimited) {
		t.Errorf("a decision past the cap: %v", got)
	}
}

// A refused token over Git counts against its address as over the API: past the limit no more are looked at, and one lately
// accepted still is.
func TestRefusedTokensOverGitAreCountedByAddress(t *testing.T) {
	w := newTransportWorld(t)
	asked := 0
	good := api.Principal{ID: uuid.New(), Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: uuid.New()}
	authn := transportAuthnFunc(func(_ context.Context, header string) (api.Principal, error) {
		asked++
		if header == "good" {
			return good, nil
		}
		return api.Principal{}, api.ErrUnauthenticated
	})
	tune := func(cfg *api.TransportConfig) {
		cfg.Limiter = api.NewTokenBucket(cfg.Clock, api.BucketConfig{Token: api.Bucket{PerSecond: 100, Burst: 100}, AuthFailure: api.Bucket{PerSecond: 100, Burst: 100}, AuthFailureAddress: api.Bucket{PerSecond: 0.001, Burst: 3}, MaxKeys: 100})
	}
	handler := transportHandler(t, w, authn, api.DenyAll(), tune)
	send := func(token string) { transportGet(handler, "198.51.100.4:1", http.Header{"Authorization": {token}}) }
	send("good")
	for i := range 10 {
		send("junk-" + strconv.Itoa(i))
	}
	if asked != 4 {
		t.Errorf("%d credentials were looked at, want the good one and three refused", asked)
	}
	send("good")
	if asked != 5 {
		t.Errorf("the accepted token was not looked at: %d", asked)
	}
}
