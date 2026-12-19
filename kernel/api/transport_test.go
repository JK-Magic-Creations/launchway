package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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
		ValidateName: func(string) error { return nil }, Backend: backend, Organizations: api.CellOrganizations(w.cell), Recorder: w.rec, Units: w.units, Clock: clock.NewFake(time.Unix(1_700_000_000, 0)),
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

func transportRecordMatches(id uuid.UUID, repository uuid.UUID, updates map[string][2]string) bool {
	return id == repository && updates["refs/heads/main"] == [2]string{"old", "new"}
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
		recordErr = call.Record(t.Context(), map[string][2]string{"refs/heads/main": {"old", "new"}})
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
	cfg.Record = func(ctx context.Context, u *work.Unit, id uuid.UUID, updates map[string][2]string) error {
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
// the old /git/ prefix, a name without .git) is not the transport's and never reaches the decision or the backend.
func TestTheBareAddressIsTheWholeHostAndOnlyItsAddressesReachTheDecision(t *testing.T) {
	w := newTransportWorld(t)
	decided, served := 0, 0
	cfg := w.config(transportBackendFunc(func(rw http.ResponseWriter, _ *http.Request, _ api.TransportCall) {
		served++
		rw.WriteHeader(http.StatusOK)
	}))
	cfg.Path = "/{org}/{name}"
	cfg.Decide = func(context.Context, *work.Unit, string, string, func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
		decided++
		return uuid.Nil, 0, false, nil
	}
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
		"/acme/open.git/info/refs?service=git-upload-pack": http.StatusNotFound, // the decision says no such repository
	} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil))
		if res.Code != want {
			t.Errorf("%s answered %d, want %d", target, res.Code, want)
		}
	}
	if decided != 1 || served != 0 {
		t.Errorf("%d decisions and %d backend calls, want 1 and 0: only the address of a repository is decided", decided, served)
	}
}
