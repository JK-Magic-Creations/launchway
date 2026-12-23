package api_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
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

// protocolWorld is a protocol door of a module in a cell with two Organizations, and the handler its test gives it.
type protocolWorld struct {
	t      *testing.T
	cell   *admin.Cell
	acme   tenancy.Scope
	globex tenancy.Scope
	rec    *recordtest.MemoryRecorder
	clk    *clock.Fake
	// handle is the module's handler of the test; it is called for every request that reaches it.
	handle  func(w http.ResponseWriter, r *http.Request, call *api.ProtocolCall)
	reached int
	limiter *countingLimiter
	authz   func(api.AuthzRequest) error
	person  api.Principal
	limits  api.ProtocolLimits
}

// countingLimiter answers as a test says and keeps the keys it was asked about.
type countingLimiter struct {
	keys  []api.RateKey
	allow func(api.RateKey) bool
}

func (l *countingLimiter) Allow(_ context.Context, key api.RateKey) api.RateDecision {
	l.keys = append(l.keys, key)
	if l.allow != nil && !l.allow(key) {
		return api.RateDecision{RetryAfter: 7 * time.Second}
	}
	return api.RateDecision{Allowed: true}
}

func newProtocolWorld(t *testing.T) *protocolWorld {
	t.Helper()
	cell := wall.NewCell(t)
	rec := recordtest.Memory()
	if err := rec.Registry().Declare("example", entry.Spec{Kind: "example.blob_stored", Explain: "A blob was stored through the protocol.", Fields: []entry.Field{
		{Name: "digest", Type: entry.FieldString, Max: 80},
	}}); err != nil {
		t.Fatal(err)
	}
	w := &protocolWorld{t: t, cell: cell, rec: rec, clk: clock.NewFake(time.Unix(1_700_000_000, 0)), limiter: &countingLimiter{},
		acme: wall.NewOrganization(t, cell, "acme"), globex: wall.NewOrganization(t, cell, "globex"),
		person: api.Principal{ID: uuid.New(), Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: uuid.New()}}
	w.handle = func(rw http.ResponseWriter, _ *http.Request, _ *api.ProtocolCall) {
		rw.WriteHeader(http.StatusNoContent)
	}
	return w
}

type protocolAuthn func(context.Context, string) (api.Principal, error)

func (f protocolAuthn) AuthenticateTransport(ctx context.Context, header string) (api.Principal, error) {
	return f(ctx, header)
}

// say writes a body of the module's own format.
func (w *protocolWorld) say(rw io.Writer, format string, args ...any) {
	if _, err := fmt.Fprintf(rw, format, args...); err != nil {
		w.t.Error(err)
	}
}

func protocolRoutes() []api.ProtocolRoute {
	return []api.ProtocolRoute{
		{Name: "version", Pattern: "", Methods: []string{http.MethodGet}, Anonymous: true},
		{Name: "blob.uploads", Pattern: "{org}/{name...}/blobs/uploads/", Methods: []string{http.MethodPost}, MaxBody: 1 << 10, Permission: "example.push"},
		{Name: "blob.upload", Pattern: "{org}/{name...}/blobs/uploads/{id}", Methods: []string{http.MethodPatch, http.MethodPut}, MaxBody: 1 << 10, Permission: "example.push"},
		{Name: "blob", Pattern: "{org}/{name...}/blobs/{digest}", Methods: []string{http.MethodGet, http.MethodHead}, Anonymous: true, MaxBody: 0, Permissions: []string{"example.read"}},
		{Name: "tags", Pattern: "{org}/{name...}/tags/list", Methods: []string{http.MethodGet}, MaxBody: 0, Permission: "example.read"},
	}
}

func (w *protocolWorld) config() api.ProtocolConfig {
	return api.ProtocolConfig{
		Module: "example",
		ProtocolDecl: api.ProtocolDecl{Prefix: "/v2", Routes: protocolRoutes(),
			Handle: func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
				w.reached++
				w.handle(rw, r, call)
			},
			Refuse: func(rw http.ResponseWriter, _ *http.Request, ref api.ProtocolRefusal) {
				if ref.Kind == api.RefusedUnauthenticated || (ref.Kind == api.RefusedNotFound && ref.Anonymous) {
					rw.Header().Set("WWW-Authenticate", `Bearer realm="https://launchway.example.com/v2/token"`)
					rw.WriteHeader(http.StatusUnauthorized)
					w.say(rw, `{"errors":[{"code":"UNAUTHORIZED","request":%q}]}`, ref.RequestID)
					return
				}
				for _, m := range ref.Allow {
					rw.Header().Add("Allow", m)
				}
				if ref.RetryAfter > 0 {
					rw.Header().Set("Retry-After", fmt.Sprint(int(ref.RetryAfter.Seconds())))
				}
				rw.WriteHeader(ref.Status)
				w.say(rw, `{"errors":[{"code":%q}]}`, strings.ToUpper(string(ref.Kind)))
			}},
		Organizations: api.CellOrganizations(w.cell),
		Authenticator: protocolAuthn(func(_ context.Context, header string) (api.Principal, error) {
			switch header {
			case "Bearer good":
				return w.person, nil
			case "Bearer zero", "Basic bm9ib2R5OmdvbmU=":
				return api.Principal{}, nil
			}
			return api.Principal{}, api.ErrUnauthenticated
		}),
		Authorizer: authzFunc(func(_ context.Context, req api.AuthzRequest) error {
			if w.authz != nil {
				return w.authz(req)
			}
			return nil
		}),
		Limiter: w.limiter, Recorder: w.rec, Units: wall.Checker(w.t, w.cell), Clock: w.clk, Limits: w.limits,
		Reserved: func(word string) bool { return word == "v2" },
	}
}

type authzFunc func(context.Context, api.AuthzRequest) error

func (f authzFunc) Authorize(ctx context.Context, req api.AuthzRequest) error { return f(ctx, req) }

func (w *protocolWorld) door() http.Handler {
	w.t.Helper()
	h, err := api.NewProtocol(w.config())
	if err != nil {
		w.t.Fatal(err)
	}
	return h
}

// realDoor is the door with a clock that stands at the real time and long limits, for a test that serves it on a real connection: the
// deadlines it sets on the connection are instants of the real time, and a fake clock's of 2023 would be long past.
func (w *protocolWorld) realDoor() http.Handler {
	w.t.Helper()
	cfg := w.config()
	cfg.Clock = clock.NewFake(time.Now())
	cfg.Limits = api.ProtocolLimits{IdleTimeout: time.Hour, RateGrace: time.Hour, MaxDuration: time.Hour}
	h, err := api.NewProtocol(cfg)
	if err != nil {
		w.t.Fatal(err)
	}
	return h
}

func (w *protocolWorld) do(h http.Handler, method, target, auth string, body io.Reader, mutate ...func(*http.Request)) *httptest.ResponseRecorder {
	w.t.Helper()
	req := httptest.NewRequestWithContext(w.t.Context(), method, "http://registry.example.com"+target, body)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	for _, m := range mutate {
		m(req)
	}
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	return res
}

func TestAddressesOfSeveralSegmentsAreReadBackFromTheRightAndTheRouteNamesTheShape(t *testing.T) {
	w := newProtocolWorld(t)
	var got []string
	w.handle = func(rw http.ResponseWriter, _ *http.Request, call *api.ProtocolCall) {
		got = append(got, fmt.Sprintf("%s %s|%s|%s|%s", call.Route(), call.Param("org"), call.Param("name"), call.Param("digest"), call.Param("id")))
		rw.WriteHeader(http.StatusNoContent)
	}
	door := w.door()
	for target, method := range map[string]string{
		"/v2/acme/team/proj/app/blobs/sha256:abc":      http.MethodGet,
		"/v2/acme/app/blobs/blobs/sha256:abc":          http.MethodHead,
		"/v2/acme/team/app/blobs/uploads/":             http.MethodPost,
		"/v2/acme/team/app/blobs/uploads/7f3e":         http.MethodPatch,
		"/v2/acme/blobs/tags/list":                     http.MethodGet,
		"/v2/":                                         http.MethodGet,
		"/v2":                                          http.MethodGet,
		"/v2/acme/a/b/c/d/e/f/g/h/blobs/uploads/a-b_c": http.MethodPut,
	} {
		if res := w.do(door, method, target, "Bearer good", nil); res.Code != http.StatusNoContent {
			t.Errorf("%s %s answered %d", method, target, res.Code)
		}
	}
	want := []string{"blob.upload acme|a/b/c/d/e/f/g/h||a-b_c", "blob.uploads acme|team/app||", "blob.upload acme|team/app||7f3e", "tags acme|blobs||",
		"blob acme|team/proj/app|sha256:abc|", "blob acme|app/blobs|sha256:abc|", "version |||", "version |||"}
	if len(got) != len(want) {
		t.Fatalf("the handler saw %d requests: %v", len(got), got)
	}
	seen := map[string]int{}
	for _, g := range got {
		seen[g]++
	}
	for _, g := range want {
		if seen[g] == 0 {
			t.Errorf("the handler never saw %q; it saw %v", g, got)
		}
	}
}

func TestAddressesThatNoRouteOrNoMethodServesAreRefusedInTheModulesOwnFormat(t *testing.T) {
	w := newProtocolWorld(t)
	door := w.door()
	for name, try := range map[string]struct {
		method, target string
		status         int
		allow          string
	}{
		"an unknown route":                {http.MethodGet, "/v2/acme/app/other/x", http.StatusNotFound, ""},
		"a method of another route":       {http.MethodDelete, "/v2/acme/app/blobs/sha256:abc", http.StatusMethodNotAllowed, "GET, HEAD"},
		"a missing trailing slash":        {http.MethodPost, "/v2/acme/app/blobs/uploads", http.StatusMethodNotAllowed, "GET, HEAD"},
		"a path outside the prefix":       {http.MethodGet, "/v3/acme/app/blobs/sha256:abc", http.StatusNotFound, ""},
		"an empty segment":                {http.MethodGet, "/v2/acme//app/blobs/sha256:abc", http.StatusBadRequest, ""},
		"a dot segment":                   {http.MethodGet, "/v2/acme/../app/blobs/sha256:abc", http.StatusBadRequest, ""},
		"an escaped character":            {http.MethodGet, "/v2/acme/ap%70/blobs/sha256:abc", http.StatusBadRequest, ""},
		"a backslash":                     {http.MethodGet, "/v2/acme/ap%5Cp/blobs/sha256:abc", http.StatusBadRequest, ""},
		"a url longer than the door lets": {http.MethodGet, "/v2/acme/" + strings.Repeat("a/", 3000) + "blobs/sha256:abc", http.StatusRequestURITooLong, ""},
	} {
		res := w.do(door, try.method, try.target, "Bearer good", nil)
		if res.Code != try.status || !strings.Contains(res.Body.String(), `"errors"`) || res.Header().Get("X-Request-Id") == "" {
			t.Errorf("%s: %d %q (request id %q), want %d in the module's format", name, res.Code, res.Body.String(), res.Header().Get("X-Request-Id"), try.status)
		}
		if try.allow != "" && !strings.Contains(strings.Join(res.Header().Values("Allow"), ", "), "GET") {
			t.Errorf("%s: Allow = %q", name, res.Header().Values("Allow"))
		}
	}
	if w.reached != 0 {
		t.Errorf("%d refused requests reached the handler", w.reached)
	}
}

func TestACookieOrACredentialInTheQueryIsRefusedBeforeTheHandlerOrAnyCredentialIsRead(t *testing.T) {
	w := newProtocolWorld(t)
	asked := 0
	cfg := w.config()
	cfg.Authenticator = protocolAuthn(func(context.Context, string) (api.Principal, error) { asked++; return w.person, nil })
	door, err := api.NewProtocol(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cookie := func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "session", Value: "test-only-not-a-secret", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	}
	for name, try := range map[string]struct {
		target string
		mutate []func(*http.Request)
		status int
	}{
		"a session cookie":             {"/v2/acme/app/blobs/sha256:abc", []func(*http.Request){cookie}, http.StatusForbidden},
		"a token in the query":         {"/v2/acme/app/blobs/sha256:abc?token=x", nil, http.StatusBadRequest},
		"an access token in the query": {"/v2/acme/app/blobs/sha256:abc?access_token=x", nil, http.StatusBadRequest},
		"a password in the query":      {"/v2/acme/app/blobs/sha256:abc?Password=x", nil, http.StatusBadRequest},
		"two authorization headers":    {"/v2/acme/app/blobs/sha256:abc", []func(*http.Request){func(r *http.Request) { r.Header.Add("Authorization", "Bearer second") }}, http.StatusBadRequest},
	} {
		res := w.do(door, http.MethodGet, try.target, "Bearer good", nil, try.mutate...)
		if res.Code != try.status {
			t.Errorf("%s: %d, want %d", name, res.Code, try.status)
		}
	}
	if w.reached != 0 || asked != 0 {
		t.Errorf("the handler was reached %d times and the credential read %d times", w.reached, asked)
	}
	// An ordinary query is no credential.
	if res := w.do(door, http.MethodGet, "/v2/acme/app/blobs/sha256:abc?digest=sha256:abc&mount=x", "Bearer good", nil); res.Code != http.StatusNoContent {
		t.Errorf("an ordinary query answered %d", res.Code)
	}
}

func TestACallerWithNoCredentialReachesOnlyTheRoutesThatAllowItAndOneWithABadCredentialNeverDoes(t *testing.T) {
	w := newProtocolWorld(t)
	var anonymous []bool
	w.handle = func(rw http.ResponseWriter, _ *http.Request, call *api.ProtocolCall) {
		anonymous = append(anonymous, call.Anonymous())
		rw.WriteHeader(http.StatusNoContent)
	}
	door := w.door()
	blob := "/v2/acme/app/blobs/sha256:abc"
	if res := w.do(door, http.MethodPost, "/v2/acme/app/blobs/uploads/", "", nil); res.Code != http.StatusUnauthorized || res.Header().Get("WWW-Authenticate") == "" {
		t.Errorf("a route that needs a credential, with none: %d, challenge %q", res.Code, res.Header().Get("WWW-Authenticate"))
	}
	if res := w.do(door, http.MethodGet, blob, "", nil); res.Code != http.StatusNoContent {
		t.Errorf("a route that allows no credential: %d", res.Code)
	}
	for name, auth := range map[string]string{"a refused credential": "Bearer bad", "a scheme that is neither": "Digest x", "a bare word": "good"} {
		if res := w.do(door, http.MethodGet, blob, auth, nil); res.Code != http.StatusUnauthorized {
			t.Errorf("%s on a route that allows none: %d, want 401", name, res.Code)
		}
	}
	// A credential that stands for no one is a refused credential, on any route.
	for _, target := range []string{"/v2/acme/app/blobs/uploads/", blob} {
		method := http.MethodPost
		if target == blob {
			method = http.MethodGet
		}
		if res := w.do(door, method, target, "Bearer zero", nil); res.Code != http.StatusUnauthorized {
			t.Errorf("a credential that stands for nobody at %s: %d, want 401", target, res.Code)
		}
	}
	if len(anonymous) != 1 || !anonymous[0] {
		t.Errorf("the handler's calls: anonymous = %v, want exactly one anonymous call", anonymous)
	}
	// An Authorization header that is there and empty is a credential that is refused, not the absence of one.
	empty := func(r *http.Request) { r.Header["Authorization"] = []string{""} }
	if res := w.do(door, http.MethodGet, blob, "", nil, empty); res.Code != http.StatusUnauthorized || len(anonymous) != 1 {
		t.Errorf("an empty Authorization header on a route that allows anonymous callers: %d, calls %v, want 401 and no handler call", res.Code, anonymous)
	}
	// A request with a credential is a known caller, never anonymous.
	anonymous = nil
	w.do(door, http.MethodGet, blob, "Bearer good", nil)
	if len(anonymous) != 1 || anonymous[0] {
		t.Errorf("a call with a credential: anonymous = %v", anonymous)
	}
}

func TestEveryUnitTheHandlerOpensIsBoundToTheOrganizationTheAddressNames(t *testing.T) {
	w := newProtocolWorld(t)
	seen := map[string]uuid.UUID{}
	w.handle = func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
		err := call.Read(r.Context(), func(_ context.Context, u *work.Unit) error { seen[u.Slug()] = u.Organization(); return nil })
		if err != nil || call.OrganizationID() != seen[call.Param("org")] {
			t.Errorf("a read unit: %v, call organization %v, unit %v", err, call.OrganizationID(), seen)
		}
		rw.WriteHeader(http.StatusNoContent)
	}
	door := w.door()
	w.do(door, http.MethodGet, "/v2/acme/app/blobs/sha256:abc", "Bearer good", nil)
	w.do(door, http.MethodGet, "/v2/globex/app/blobs/sha256:abc", "Bearer good", nil)
	if seen["acme"] != w.acme.Organization().ID() || seen["globex"] != w.globex.Organization().ID() || len(seen) != 2 {
		t.Fatalf("the units were for %v, want acme and globex each for its own", seen)
	}
}

func TestAnOrganizationThatIsNotThereOrIsNotTheCredentialsIsAnsweredAsOneThatDoesNotExist(t *testing.T) {
	w := newProtocolWorld(t)
	door := w.door()
	bound := w.person
	bound.Organization = w.globex.Organization().ID().String()
	w.person = bound
	known := w.do(door, http.MethodGet, "/v2/nowhere/app/blobs/sha256:abc", "Bearer good", nil)
	elsewhere := w.do(door, http.MethodGet, "/v2/acme/app/blobs/sha256:abc", "Bearer good", nil)
	badSlug := w.do(door, http.MethodGet, "/v2/NO/app/blobs/sha256:abc", "Bearer good", nil)
	for name, res := range map[string]*httptest.ResponseRecorder{"an unknown Organization": known, "one the credential is bound away from": elsewhere, "a slug that is no slug": badSlug} {
		if res.Code != http.StatusNotFound || res.Body.String() != known.Body.String() {
			t.Errorf("%s: %d %q, want the one answer %q", name, res.Code, res.Body.String(), known.Body.String())
		}
	}
	// An anonymous caller is told in the module's way for it, which the door only lets the module choose.
	if res := w.do(door, http.MethodGet, "/v2/nowhere/app/blobs/sha256:abc", "", nil); res.Code != http.StatusUnauthorized || res.Header().Get("WWW-Authenticate") == "" {
		t.Errorf("an unknown Organization asked anonymously: %d, challenge %q", res.Code, res.Header().Get("WWW-Authenticate"))
	}
	if w.reached != 0 {
		t.Errorf("%d requests for an Organization that is not there reached the handler", w.reached)
	}
}

func TestNoBodyMovesWhileAUnitIsOpenAndNoUnitOpensInsideAnother(t *testing.T) {
	w := newProtocolWorld(t)
	outcomes := map[string]error{}
	w.handle = func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
		if err := call.Read(r.Context(), func(ctx context.Context, _ *work.Unit) error {
			_, outcomes["write"] = rw.Write([]byte("bytes of a response"))
			_, outcomes["read"] = r.Body.Read(make([]byte, 8))
			outcomes["nested read"] = call.Read(ctx, func(context.Context, *work.Unit) error { return nil })
			outcomes["nested write"] = call.Write(ctx, "example.push", func(context.Context, *work.Unit) error { return nil })
			return nil
		}); err != nil {
			t.Error(err)
		}
		_, outcomes["write after"] = rw.Write([]byte("ok"))
		_, outcomes["read after"] = r.Body.Read(make([]byte, 8))
	}
	door := w.door()
	w.do(door, http.MethodPatch, "/v2/acme/app/blobs/uploads/abc", "Bearer good", strings.NewReader("chunk of a blob"))
	for _, name := range []string{"write", "read", "nested read", "nested write"} {
		if !errors.Is(outcomes[name], api.ErrUnitOpen) {
			t.Errorf("%s inside a unit: %v, want ErrUnitOpen", name, outcomes[name])
		}
	}
	for _, name := range []string{"write after", "read after"} {
		if outcomes[name] != nil {
			t.Errorf("%s the unit ended: %v, want it to move", name, outcomes[name])
		}
	}
}

func TestAWriteUnitRecordsInTheCallersNameAndAnAnonymousCallerOrAPublicRouteHasNone(t *testing.T) {
	w := newProtocolWorld(t)
	var publicWrite error
	w.handle = func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
		err := call.Write(r.Context(), "example.push", func(ctx context.Context, u *work.Unit) error {
			return u.Record(ctx, entry.Entry{Kind: "example.blob_stored", Target: entry.Ref{Kind: "example.blob", ID: uuid.New()}, Facts: map[string]any{"digest": call.Param("id")}})
		})
		if call.Route() == "blob" {
			publicWrite = err
		} else if err != nil {
			t.Errorf("a write unit: %v", err)
		}
		rw.WriteHeader(http.StatusNoContent)
	}
	door := w.door()
	w.do(door, http.MethodPatch, "/v2/acme/app/blobs/uploads/abc", "Bearer good", nil)
	w.do(door, http.MethodGet, "/v2/acme/app/blobs/sha256:def", "", nil)
	if !errors.Is(publicWrite, api.ErrProtocolReadOnly) {
		t.Errorf("a write unit of a route that is public to read: %v, want ErrProtocolReadOnly", publicWrite)
	}
	if res := w.do(door, http.MethodPatch, "/v2/acme/app/blobs/uploads/abc", "", nil); res.Code != http.StatusUnauthorized {
		t.Errorf("an anonymous caller of a route that changes things: %d", res.Code)
	}
	var stored []entry.Row
	for _, e := range w.rec.Entries() {
		if e.Kind == "example.blob_stored" {
			stored = append(stored, e)
		}
	}
	if len(stored) != 1 || stored[0].Actor.Ref != w.person.ID || stored[0].Operation != "protocol/example/blob.upload" || stored[0].Request == "" {
		t.Errorf("the ledger holds %+v, want one entry in the caller's name with the route as the operation and the request id", stored)
	}
}

func TestAMemberWithoutTheRoutePermissionGetsNoUnitAndNoHandlerCall(t *testing.T) {
	w := newProtocolWorld(t)
	var asked []string
	w.authz = func(req api.AuthzRequest) error {
		asked = append(asked, req.Permission+"@"+req.Organization.Slug())
		if req.Permission == "example.push" {
			return api.ErrDenied
		}
		return nil
	}
	units := 0
	w.handle = func(rw http.ResponseWriter, _ *http.Request, _ *api.ProtocolCall) {
		units++
		rw.WriteHeader(http.StatusNoContent)
	}
	door := w.door()
	denied := w.do(door, http.MethodPatch, "/v2/acme/app/blobs/uploads/abc", "Bearer good", strings.NewReader("x"))
	missing := w.do(door, http.MethodPatch, "/v2/nowhere/app/blobs/uploads/abc", "Bearer good", strings.NewReader("x"))
	if denied.Code != http.StatusNotFound || denied.Body.String() != missing.Body.String() || w.reached != 0 || units != 0 {
		t.Errorf("a caller without the permission: %d %q, handler reached %d times; want the answer for an Organization that is not there (%d %q)", denied.Code, denied.Body.String(), w.reached, missing.Code, missing.Body.String())
	}
	if len(asked) != 1 || asked[0] != "example.push@acme" {
		t.Errorf("the Authorizer was asked %v, want the route's permission for the Organization of the address, once", asked)
	}
	if res := w.do(door, http.MethodGet, "/v2/acme/app/tags/list", "Bearer good", nil); res.Code != http.StatusNoContent || w.reached != 1 {
		t.Errorf("a caller who holds the permission of another route: %d, reached %d", res.Code, w.reached)
	}
	w.authz = func(api.AuthzRequest) error { return errors.New("the permission store is down") }
	if res := w.do(door, http.MethodPatch, "/v2/acme/app/blobs/uploads/abc", "Bearer good", strings.NewReader("x")); res.Code != http.StatusServiceUnavailable || w.reached != 1 {
		t.Errorf("an Authorizer that fails: %d, reached %d, want unavailable and no handler", res.Code, w.reached)
	}
}

func TestAReadOnlyTokenCannotWriteAndAPermissionOfNoRouteIsNeverAsked(t *testing.T) {
	w := newProtocolWorld(t)
	w.authz = func(req api.AuthzRequest) error {
		if req.Permission == "example.write" {
			return api.ErrDenied
		}
		return nil
	}
	got := map[string]error{}
	ran := false
	w.handle = func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
		run := func(context.Context, *work.Unit) error { ran = true; return nil }
		got["listed but denied"] = call.Write(r.Context(), "example.write", run)
		got["not listed"] = call.Write(r.Context(), "example.admin", run)
		got["the route's own"] = call.Write(r.Context(), "example.read", run)
		got["none named"] = call.Write(r.Context(), "", run)
		rw.WriteHeader(http.StatusNoContent)
	}
	cfg := w.config()
	cfg.Routes = []api.ProtocolRoute{{Name: "change", Pattern: "{org}/change", Methods: []string{http.MethodPost}, Permission: "example.read", Permissions: []string{"example.write"}}}
	door, err := api.NewProtocol(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w.do(door, http.MethodPost, "/v2/acme/change", "Bearer good", nil)
	if !errors.Is(got["listed but denied"], api.ErrDenied) || !errors.Is(got["not listed"], api.ErrProtocolPermission) || !errors.Is(got["none named"], api.ErrProtocolPermission) || got["the route's own"] != nil {
		t.Errorf("the write units: %v", got)
	}
	if !ran {
		t.Error("the unit of the permission the caller holds did not run")
	}
}

func TestACredentialNarrowedToRepositoriesIsRefusedAtTheDoorOnEveryRoute(t *testing.T) {
	w := newProtocolWorld(t)
	door := w.door()
	for name, kind := range map[string]entry.ActorKind{"an item credential": entry.ActorItem, "a deploy key": entry.ActorDeployKey} {
		w.person.Kind = kind
		w.person.Repositories = &api.RepositoryScope{IDs: []uuid.UUID{uuid.New()}}
		for _, target := range []string{"/v2/acme/app/blobs/sha256:abc", "/v2/acme/app/tags/list", "/v2/"} {
			if res := w.do(door, http.MethodGet, target, "Bearer good", nil); res.Code != http.StatusForbidden {
				t.Errorf("%s at %s: %d, want 403", name, target, res.Code)
			}
		}
	}
	if w.reached != 0 {
		t.Errorf("a narrowed credential reached the handler %d times", w.reached)
	}
	w.person.Kind, w.person.Repositories = entry.ActorPerson, nil
	if res := w.do(door, http.MethodGet, "/v2/acme/app/tags/list", "Bearer good", nil); res.Code != http.StatusNoContent {
		t.Errorf("a person: %d", res.Code)
	}
}

func TestARouteThatDeclaresNeitherAnonymousNorAPermissionOrBothIsRefusedWhenTheModuleLoads(t *testing.T) {
	w := newProtocolWorld(t)
	for name, route := range map[string]api.ProtocolRoute{
		"neither":                     {Name: "a", Pattern: "{org}/a", Methods: []string{"GET"}},
		"both":                        {Name: "a", Pattern: "{org}/a", Methods: []string{"GET"}, Anonymous: true, Permission: "example.read"},
		"a permission and no org":     {Name: "a", Pattern: "a", Methods: []string{"GET"}, Permission: "example.read"},
		"a permission not a code":     {Name: "a", Pattern: "{org}/a", Methods: []string{"GET"}, Permission: "Example Read"},
		"a further one twice":         {Name: "a", Pattern: "{org}/a", Methods: []string{"GET"}, Permission: "example.read", Permissions: []string{"example.read"}},
		"a further one that is empty": {Name: "a", Pattern: "{org}/a", Methods: []string{"GET"}, Permission: "example.read", Permissions: []string{""}},
	} {
		cfg := w.config()
		cfg.Routes = []api.ProtocolRoute{route}
		if _, err := api.NewProtocol(cfg); !errors.Is(err, api.ErrProtocolRoute) {
			t.Errorf("%s: NewProtocol = %v, want ErrProtocolRoute", name, err)
		}
		if err := api.CheckProtocol(api.ProtocolDecl{Prefix: "/v2", Routes: []api.ProtocolRoute{route}, Handle: cfg.Handle, Refuse: cfg.Refuse}); !errors.Is(err, api.ErrProtocolRoute) {
			t.Errorf("%s: CheckProtocol = %v, want ErrProtocolRoute", name, err)
		}
	}
}

func TestARouteWithNoOrganizationHasNoUnit(t *testing.T) {
	w := newProtocolWorld(t)
	var got error
	w.handle = func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
		got = call.Read(r.Context(), func(context.Context, *work.Unit) error { return nil })
		if call.OrganizationID() != uuid.Nil {
			t.Errorf("the version check names the Organization %v", call.OrganizationID())
		}
		rw.WriteHeader(http.StatusNoContent)
	}
	w.do(w.door(), http.MethodGet, "/v2/", "", nil)
	if !errors.Is(got, api.ErrProtocolNoOrganization) {
		t.Errorf("a unit of a route that names no Organization: %v", got)
	}
}

func TestOnlyThePermissionsOfTheRouteAreAskedAndADenialIsNotAnError(t *testing.T) {
	w := newProtocolWorld(t)
	var asked []string
	w.authz = func(req api.AuthzRequest) error {
		asked = append(asked, req.Permission+"@"+req.Organization.Slug()+" "+req.OperationID)
		if req.Permission == "example.read" {
			return api.ErrDenied
		}
		return nil
	}
	got := map[string]bool{}
	var failure error
	w.handle = func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
		for _, p := range []string{"example.read", "example.push", "example.admin"} {
			ok, err := call.Allowed(r.Context(), p)
			got[p] = ok
			failure = errors.Join(failure, err)
		}
		rw.WriteHeader(http.StatusNoContent)
	}
	door := w.door()
	w.do(door, http.MethodGet, "/v2/acme/app/blobs/sha256:abc", "Bearer good", nil)
	if failure != nil || got["example.read"] || got["example.push"] || got["example.admin"] {
		t.Fatalf("holds %v, error %v: read is denied, push is not on the route, admin is not listed", got, failure)
	}
	if len(asked) != 1 || asked[0] != "example.read@acme protocol/example/blob" {
		t.Errorf("the Authorizer was asked %v, want only the listed permission, for the route and the Organization", asked)
	}
	// An anonymous caller holds nothing and the Authorizer is not asked.
	asked = nil
	w.do(door, http.MethodGet, "/v2/acme/app/blobs/sha256:abc", "", nil)
	if len(asked) != 0 || got["example.read"] {
		t.Errorf("an anonymous caller asked the Authorizer %v", asked)
	}
	w.authz = func(api.AuthzRequest) error { return errors.New("the permission store is down") }
	got = map[string]bool{}
	failure = nil
	w.do(door, http.MethodGet, "/v2/acme/app/blobs/sha256:abc", "Bearer good", nil)
	if failure == nil {
		t.Error("a failure of the Authorizer was taken for a denial")
	}
}

func TestTheLimiterIsAskedAboutTheAddressOfACallerWithNoCredentialAndTheTokenOfOthers(t *testing.T) {
	w := newProtocolWorld(t)
	door := w.door()
	blob := "/v2/acme/app/blobs/sha256:abc"
	if res := w.do(door, http.MethodGet, blob, "Bearer good", nil); res.Code != http.StatusNoContent {
		t.Fatalf("an unlimited request: %d", res.Code)
	}
	if res := w.do(door, http.MethodGet, blob, "", nil); res.Code != http.StatusNoContent {
		t.Fatalf("an unlimited anonymous request: %d", res.Code)
	}
	var tokens, addresses []api.RateKey
	for _, k := range w.limiter.keys {
		if k.Token != "" {
			tokens = append(tokens, k)
		}
		if k.Address != "" && k.Token == "" && !k.Failed {
			addresses = append(addresses, k)
		}
	}
	if len(tokens) != 1 || tokens[0].Token != w.person.TokenRef.String() || len(addresses) != 1 {
		t.Fatalf("the limiter was asked about tokens %v and addresses %v: one token, and one address for the anonymous request", tokens, addresses)
	}
}

func TestAnAddressOrATokenOverItsLimitAndARefusedCredentialAreEachRefusedWithTheWait(t *testing.T) {
	w := newProtocolWorld(t)
	door := w.door()
	blob := "/v2/acme/app/blobs/sha256:abc"
	reached := w.reached
	w.limiter.allow = func(k api.RateKey) bool { return k.Token == "" }
	if res := w.do(door, http.MethodGet, blob, "Bearer good", nil); res.Code != http.StatusTooManyRequests || res.Header().Get("Retry-After") != "7" {
		t.Errorf("a token over its limit: %d, retry %q", res.Code, res.Header().Get("Retry-After"))
	}
	w.limiter.allow = func(k api.RateKey) bool { return k.Address == "" }
	if res := w.do(door, http.MethodGet, blob, "", nil); res.Code != http.StatusTooManyRequests {
		t.Errorf("an address over its limit: %d", res.Code)
	}
	if res := w.do(door, http.MethodGet, blob, "Bearer good", nil); res.Code != http.StatusTooManyRequests {
		t.Errorf("an address that has been refused too many credentials: %d", res.Code)
	}
	w.limiter.keys, w.limiter.allow = nil, nil
	w.do(door, http.MethodGet, blob, "Bearer bad", nil)
	if len(w.limiter.keys) < 2 || !w.limiter.keys[len(w.limiter.keys)-1].Failed || w.limiter.keys[len(w.limiter.keys)-1].Peek {
		t.Errorf("a refused credential was not counted against its address: %v", w.limiter.keys)
	}
	if w.reached != reached {
		t.Errorf("%d limited requests reached the handler", w.reached-reached)
	}
}

func TestAHeaderCountOrSizeOverTheBoundIsRefused(t *testing.T) {
	w := newProtocolWorld(t)
	w.limits = api.ProtocolLimits{MaxHeaderValues: 20, MaxHeaderBytes: 1 << 10, MaxAuthorization: 64}
	door := w.door()
	blob := "/v2/acme/app/blobs/sha256:abc"
	many := func(r *http.Request) {
		for i := range 30 {
			r.Header.Set(fmt.Sprintf("X-Extra-%d", i), "v")
		}
	}
	big := func(r *http.Request) { r.Header.Set("X-Big", strings.Repeat("v", 2000)) }
	for name, try := range map[string]struct {
		mutate func(*http.Request)
		auth   string
		status int
	}{"too many values": {many, "Bearer good", http.StatusRequestHeaderFieldsTooLarge}, "too many bytes": {big, "Bearer good", http.StatusRequestHeaderFieldsTooLarge},
		"an authorization that is too long": {func(*http.Request) {}, "Bearer " + strings.Repeat("a", 100), http.StatusBadRequest}} {
		if res := w.do(door, http.MethodGet, blob, try.auth, nil, try.mutate); res.Code != try.status {
			t.Errorf("%s: %d, want %d", name, res.Code, try.status)
		}
	}
}

func TestABodyPastTheRoutesLimitIsRefusedAtOnceOrFailsToReadAndAHandlerCanOnlyNarrowTheLimit(t *testing.T) {
	w := newProtocolWorld(t)
	var read int64
	var readErr error
	narrow := int64(-1)
	w.handle = func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
		if narrow >= 0 {
			if err := call.LimitBody(narrow); err != nil {
				t.Error(err)
			}
		}
		if err := call.LimitBody(1 << 30); err != nil { // never widens
			t.Error(err)
		}
		read, readErr = io.Copy(io.Discard, r.Body)
		if readErr != nil {
			call.Fail(rw, r, readErr)
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	}
	door := w.door()
	target := "/v2/acme/app/blobs/uploads/abc"
	if res := w.do(door, http.MethodPatch, target, "Bearer good", bytes.NewReader(make([]byte, 2000))); res.Code != http.StatusRequestEntityTooLarge || w.reached != 0 {
		t.Errorf("a body announced past the limit: %d, reached %d", res.Code, w.reached)
	}
	// No length announced (chunked): the body fails to read at the limit, and Fail says so without internals.
	chunked := func(r *http.Request) { r.ContentLength = -1 }
	res := w.do(door, http.MethodPatch, target, "Bearer good", bytes.NewReader(make([]byte, 2000)), chunked)
	if !errors.Is(readErr, api.ErrBodyTooLarge) || read != 1<<10 || res.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("a body that runs past the limit: read %d, %v, answered %d", read, readErr, res.Code)
	}
	narrow = 100
	w.do(door, http.MethodPatch, target, "Bearer good", bytes.NewReader(make([]byte, 500)), chunked)
	if !errors.Is(readErr, api.ErrBodyTooLarge) || read != 100 {
		t.Errorf("a body past a limit the handler narrowed: read %d, %v", read, readErr)
	}
	narrow = -1
	if res = w.do(door, http.MethodPatch, target, "Bearer good", bytes.NewReader(make([]byte, 1<<10)), chunked); res.Code != http.StatusNoContent || read != 1<<10 {
		t.Errorf("a body at the limit: %d, read %d", res.Code, read)
	}
}

// deadlineWriter is a response writer that has deadlines to set, as a connection has, and keeps them.
type deadlineWriter struct {
	*httptest.ResponseRecorder
	reads, writes []time.Time
}

func (d *deadlineWriter) SetReadDeadline(t time.Time) error { d.reads = append(d.reads, t); return nil }
func (d *deadlineWriter) SetWriteDeadline(t time.Time) error {
	d.writes = append(d.writes, t)
	return nil
}

func TestEachByteMovedGivesTheConnectionAnotherIdleTime(t *testing.T) {
	w := newProtocolWorld(t)
	w.limits = api.ProtocolLimits{IdleTimeout: 45 * time.Second, RateGrace: time.Hour}
	w.handle = func(rw http.ResponseWriter, r *http.Request, _ *api.ProtocolCall) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Error(err)
		}
		w.clk.Advance(10 * time.Second)
		w.say(rw, "done")
	}
	door := w.door()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPatch, "http://registry.example.com/v2/acme/app/blobs/uploads/abc", strings.NewReader("chunk"))
	req.Header.Set("Authorization", "Bearer good")
	dw := &deadlineWriter{ResponseRecorder: httptest.NewRecorder()}
	start := w.clk.Now()
	door.ServeHTTP(dw, req)
	if len(dw.reads) == 0 || dw.reads[0] != start.Add(45*time.Second) {
		t.Errorf("read deadlines %v, want the first at %v", dw.reads, start.Add(45*time.Second))
	}
	// One for the write, and one more as the request ends for the answer to be sent in.
	sent := start.Add(10 * time.Second).Add(45 * time.Second)
	if len(dw.writes) != 2 || dw.writes[0] != sent || dw.writes[1] != sent {
		t.Errorf("write deadlines %v, want two at %v", dw.writes, sent)
	}
	if last := dw.reads[len(dw.reads)-1]; !last.IsZero() {
		t.Errorf("the body was read to its end and the last read deadline is %v, want none", last)
	}
}

func TestAPanicOfTheHandlerIsAnInternalErrorThatTellsTheClientNothingOfItAndAWriterOutlivingTheRequestIsShut(t *testing.T) {
	w := newProtocolWorld(t)
	var leakedWriter http.ResponseWriter
	var leakedBody io.Reader
	w.handle = func(rw http.ResponseWriter, r *http.Request, _ *api.ProtocolCall) {
		leakedWriter, leakedBody = rw, r.Body
		panic("test-only secret internal detail")
	}
	door := w.door()
	res := w.do(door, http.MethodGet, "/v2/acme/app/blobs/sha256:abc", "Bearer good", nil)
	if res.Code != http.StatusInternalServerError || strings.Contains(res.Body.String(), "secret") || res.Header().Get("X-Request-Id") == "" {
		t.Errorf("a panic: %d %q, request id %q", res.Code, res.Body.String(), res.Header().Get("X-Request-Id"))
	}
	// The writer and the body the handler kept are shut: a goroutine of the handler that outlives the request writes nowhere.
	before := res.Body.String()
	if _, err := leakedWriter.Write([]byte("late")); err == nil {
		t.Error("a write to the writer of a request that ended succeeded")
	}
	leakedWriter.Header().Set("X-Late", "1")
	leakedWriter.WriteHeader(http.StatusTeapot)
	if _, err := leakedBody.Read(make([]byte, 1)); err == nil {
		t.Error("a read of the body of a request that ended succeeded")
	}
	if res.Body.String() != before || res.Header().Get("X-Late") != "" || res.Code != http.StatusInternalServerError {
		t.Errorf("the answer changed after the request ended: %d %q %v", res.Code, res.Body.String(), res.Header())
	}
	// A panic after the answer was begun leaves the answer as it was: no second status is written over it.
	w.handle = func(rw http.ResponseWriter, _ *http.Request, _ *api.ProtocolCall) {
		rw.WriteHeader(http.StatusAccepted)
		panic("after the header")
	}
	if res = w.do(door, http.MethodGet, "/v2/acme/app/blobs/sha256:abc", "Bearer good", nil); res.Code != http.StatusAccepted {
		t.Errorf("a panic after the header: %d, want the answer begun to stand", res.Code)
	}
	// The next request is served as before.
	w.handle = func(rw http.ResponseWriter, _ *http.Request, _ *api.ProtocolCall) {
		rw.WriteHeader(http.StatusNoContent)
	}
	if res = w.do(door, http.MethodGet, "/v2/acme/app/blobs/sha256:abc", "Bearer good", nil); res.Code != http.StatusNoContent {
		t.Errorf("the request after a panic: %d", res.Code)
	}
}

func TestFailAnswersEachFailureWithItsOwnKindAndNoInternals(t *testing.T) {
	w := newProtocolWorld(t)
	var err error
	w.handle = func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) { call.Fail(rw, r, err) }
	door := w.door()
	for name, try := range map[string]struct {
		err    error
		status int
	}{
		"a body too large":      {api.ErrBodyTooLarge, http.StatusRequestEntityTooLarge},
		"a rate limit":          {api.RateLimited{RetryAfter: 3 * time.Second}, http.StatusTooManyRequests},
		"a suspended":           {tenancy.ErrSuspended, http.StatusServiceUnavailable},
		"a deadline":            {fmt.Errorf("unit: %w", context.DeadlineExceeded), http.StatusRequestTimeout},
		"a denial":              {api.ErrDenied, http.StatusForbidden},
		"anything else":         {errors.New("pq: password for 10.0.0.7 failed"), http.StatusInternalServerError},
		"a unit held in stream": {api.ErrUnitOpen, http.StatusInternalServerError},
	} {
		err = try.err
		res := w.do(door, http.MethodGet, "/v2/acme/app/blobs/sha256:abc", "Bearer good", nil)
		if res.Code != try.status || strings.Contains(res.Body.String(), "pq:") || strings.Contains(res.Body.String(), "10.0.0.7") {
			t.Errorf("%s: %d %q, want %d", name, res.Code, res.Body.String(), try.status)
		}
	}
}

func TestADoorIsRefusedWhenItsDeclarationCannotServe(t *testing.T) {
	w := newProtocolWorld(t)
	base := w.config()
	ok := func(r api.ProtocolRoute) api.ProtocolRoute { return r }
	with := func(mutate func(*api.ProtocolConfig)) api.ProtocolConfig {
		cfg := w.config()
		mutate(&cfg)
		return cfg
	}
	for name, cfg := range map[string]api.ProtocolConfig{
		"a prefix an Organization may hold": with(func(c *api.ProtocolConfig) { c.Reserved = func(string) bool { return false } }),
		"the API's own prefix":              with(func(c *api.ProtocolConfig) { c.Prefix = "/v1" }),
		"a prefix of two words":             with(func(c *api.ProtocolConfig) { c.Prefix = "/v2/x" }),
		"a word the kernel does not allow":  with(func(c *api.ProtocolConfig) { c.Prefix = "/v3"; c.Reserved = func(string) bool { return true } }),
		"no prefix":                         with(func(c *api.ProtocolConfig) { c.Prefix = "" }),
		"no handler":                        with(func(c *api.ProtocolConfig) { c.Handle = nil }),
		"no refusal":                        with(func(c *api.ProtocolConfig) { c.Refuse = nil }),
		"no routes":                         with(func(c *api.ProtocolConfig) { c.Routes = nil }),
		"no Organizations":                  with(func(c *api.ProtocolConfig) { c.Organizations = nil }),
		"no recorder":                       with(func(c *api.ProtocolConfig) { c.Recorder = nil }),
		"a route named twice": with(func(c *api.ProtocolConfig) {
			c.Routes = append(base.Routes, ok(api.ProtocolRoute{Name: "tags", Pattern: "x", Methods: []string{"GET"}}))
		}),
		"two routes of one shape": with(func(c *api.ProtocolConfig) {
			c.Routes = append(base.Routes, api.ProtocolRoute{Name: "other", Pattern: "{org}/{n...}/tags/list", Methods: []string{"GET"}})
		}),
		"a method that is not one": with(func(c *api.ProtocolConfig) {
			c.Routes = []api.ProtocolRoute{{Name: "a", Pattern: "x", Methods: []string{"TRACE"}}}
		}),
		"a negative body limit": with(func(c *api.ProtocolConfig) {
			c.Routes = []api.ProtocolRoute{{Name: "a", Pattern: "x", Methods: []string{"GET"}, MaxBody: -1}}
		}),
		"an org that is not first": with(func(c *api.ProtocolConfig) {
			c.Routes = []api.ProtocolRoute{{Name: "a", Pattern: "x/{org}", Methods: []string{"GET"}}}
		}),
		"two segments that take several": with(func(c *api.ProtocolConfig) {
			c.Routes = []api.ProtocolRoute{{Name: "a", Pattern: "{org}/{a...}/{b...}", Methods: []string{"GET"}}}
		}),
		"a literal that is not a word": with(func(c *api.ProtocolConfig) {
			c.Routes = []api.ProtocolRoute{{Name: "a", Pattern: "{org}/a b", Methods: []string{"GET"}}}
		}),
		"a name that is not a code": with(func(c *api.ProtocolConfig) {
			c.Routes = []api.ProtocolRoute{{Name: "A B", Pattern: "x", Methods: []string{"GET"}}}
		}),
	} {
		if _, err := api.NewProtocol(cfg); err == nil {
			t.Errorf("%s: the door was made", name)
		}
	}
	if err := api.CheckProtocol(api.ProtocolDecl{Prefix: "/v2", Routes: base.Routes, Handle: base.Handle, Refuse: base.Refuse}); err != nil {
		t.Errorf("a declaration that serves was refused: %v", err)
	}
}

func TestTheServerServesADoorAtItsPrefixAndRefusesPrefixesThatShadowOneAnotherOrTheAPI(t *testing.T) {
	w := newProtocolWorld(t)
	door := w.door()
	cfg := baseConfig()
	cfg.Web = http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(http.StatusTeapot) })
	cfg.Protocols = []api.ProtocolMount{{Prefix: "/v2", Handler: door}}
	srv, err := api.NewServer(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	for target, want := range map[string]int{"/v2/": http.StatusNoContent, "/v2": http.StatusNoContent, "/v2x": http.StatusTeapot, "/v1/health": http.StatusOK, "/": http.StatusTeapot} {
		res := httptest.NewRecorder()
		srv.ServeHTTP(res, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://server.test"+target, nil))
		if res.Code != want && (target != "/v1/health" || res.Code == http.StatusTeapot) {
			t.Errorf("%s: %d, want %d", target, res.Code, want)
		}
	}
	for name, mounts := range map[string][]api.ProtocolMount{
		"the API's prefix":                {{Prefix: "/v1", Handler: door}},
		"a prefix twice":                  {{Prefix: "/v2", Handler: door}, {Prefix: "/v2", Handler: door}},
		"a door inside another":           {{Prefix: "/v2", Handler: door}, {Prefix: "/v2/x", Handler: door}},
		"a door with no handler":          {{Prefix: "/v2"}},
		"a prefix of two words":           {{Prefix: "/a/b", Handler: door}},
		"a word not on the kernel's list": {{Prefix: "/v3", Handler: door}},
		"a prefix that is no word":        {{Prefix: "v2", Handler: door}},
	} {
		bad := baseConfig()
		bad.Protocols = mounts
		if _, err = api.NewServer(t.Context(), bad); !errors.Is(err, api.ErrConfig) {
			t.Errorf("%s: NewServer = %v, want ErrConfig", name, err)
		}
	}
	if !api.OverlapsPrefix("/v2", "/v2") || !api.OverlapsPrefix("/v2", "/v2/x") || api.OverlapsPrefix("/v2", "/v20") {
		t.Error("OverlapsPrefix does not tell a prefix from a longer word")
	}
}

func TestTheQueryRefusesEveryNameThatCouldHoldACredentialInAnyCase(t *testing.T) {
	w := newProtocolWorld(t)
	door := w.door()
	for _, name := range []string{"token", "Access_Token", "private_token", "PASSWORD", "api_key", "api-key", "apikey", "jwt", "auth", "key", "secret", "client_secret", "signature", "sig",
		"X-Amz-Signature", "x-amz-credential", "X-Amz-Security-Token", "X-Goog-Signature", "x-goog-credential"} {
		if res := w.do(door, http.MethodGet, "/v2/acme/app/blobs/sha256:abc?"+name+"=x", "Bearer good", nil); res.Code != http.StatusBadRequest {
			t.Errorf("the query parameter %s: %d, want 400", name, res.Code)
		}
	}
	for _, name := range []string{"digest", "mount", "from", "n", "last", "_state", "tag", "keyed", "design"} {
		if res := w.do(door, http.MethodGet, "/v2/acme/app/blobs/sha256:abc?"+name+"=x", "Bearer good", nil); res.Code != http.StatusNoContent {
			t.Errorf("the query parameter %s: %d, want it served", name, res.Code)
		}
	}
}

func TestTheHandlerNeverSeesTheAuthorizationHeader(t *testing.T) {
	w := newProtocolWorld(t)
	var seen []string
	w.handle = func(rw http.ResponseWriter, r *http.Request, _ *api.ProtocolCall) {
		seen = append(seen, r.Header.Get("Authorization"), strings.Join(r.Header.Values("authorization"), ","))
		rw.WriteHeader(http.StatusNoContent)
	}
	if res := w.do(w.door(), http.MethodGet, "/v2/acme/app/blobs/sha256:abc", "Bearer good", nil); res.Code != http.StatusNoContent || len(seen) != 2 || seen[0] != "" || seen[1] != "" {
		t.Errorf("the handler saw the Authorization header %q: %d", seen, res.Code)
	}
}

func TestBasicCredentialsAreRefusedOverPlainHTTPByTheDoorItselfAndBehindATrustedProxyThatSaysHTTPS(t *testing.T) {
	w := newProtocolWorld(t)
	asked := 0
	cfg := w.config()
	network, err := forwarded.New([][]netip.Prefix{{netip.MustParsePrefix("192.0.2.0/24")}})
	if err != nil {
		t.Fatal(err)
	}
	cfg.TrustedProxies = network
	cfg.Authenticator = protocolAuthn(func(context.Context, string) (api.Principal, error) { asked++; return w.person, nil })
	door, err := api.NewProtocol(cfg)
	if err != nil {
		t.Fatal(err)
	}
	basic := "Basic " + base64.StdEncoding.EncodeToString([]byte("anyone:a-token"))
	target := "/v2/acme/app/blobs/sha256:abc"
	secure := func(r *http.Request) { r.TLS = &tls.ConnectionState{} }
	proxied := func(peer, proto string) func(*http.Request) {
		return func(r *http.Request) { r.RemoteAddr = peer + ":4000"; r.Header.Set("X-Forwarded-Proto", proto) }
	}
	for name, try := range map[string]struct {
		mutate func(*http.Request)
		status int
	}{
		"plain HTTP":                                {nil, http.StatusBadRequest},
		"TLS to the door itself":                    {secure, http.StatusNoContent},
		"a trusted proxy that says it ended TLS":    {proxied("192.0.2.9", "https"), http.StatusNoContent},
		"a trusted proxy that says it did not":      {proxied("192.0.2.9", "http"), http.StatusBadRequest},
		"a peer that is no proxy saying it did":     {proxied("198.51.100.7", "https"), http.StatusBadRequest},
		"a trusted proxy that says it twice, wrong": {proxied("192.0.2.9", "https, http"), http.StatusBadRequest},
	} {
		var mutate []func(*http.Request)
		if try.mutate != nil {
			mutate = append(mutate, try.mutate)
		}
		before := asked
		if res := w.do(door, http.MethodGet, target, basic, nil, mutate...); res.Code != try.status {
			t.Errorf("%s: %d, want %d", name, res.Code, try.status)
		} else if try.status == http.StatusBadRequest && asked != before {
			t.Errorf("%s: the refused password was given to the authenticator", name)
		}
	}
	// A bearer token needs no TLS of its own to be read: the door refuses only the form that carries a password.
	if res := w.do(door, http.MethodGet, target, "Bearer a-token", nil); res.Code != http.StatusNoContent {
		t.Errorf("a bearer token over plain HTTP: %d", res.Code)
	}
}

func TestASegmentOfMoreThan255BytesIsRefusedAndOneOf255IsServed(t *testing.T) {
	w := newProtocolWorld(t)
	door := w.door()
	if res := w.do(door, http.MethodGet, "/v2/acme/app/blobs/"+strings.Repeat("a", 255), "Bearer good", nil); res.Code != http.StatusNoContent {
		t.Errorf("a segment of 255 bytes: %d, want it served", res.Code)
	}
	for name, target := range map[string]string{
		"a digest of 256 bytes":          "/v2/acme/app/blobs/" + strings.Repeat("a", 256),
		"a name segment of 256":          "/v2/acme/" + strings.Repeat("n", 256) + "/blobs/sha256:abc",
		"a name segment of 4,000":        "/v2/acme/" + strings.Repeat("n", 4000) + "/blobs/sha256:abc",
		"a later segment of a long name": "/v2/acme/app/" + strings.Repeat("m", 300) + "/blobs/sha256:abc",
	} {
		w.reached = 0
		if res := w.do(door, http.MethodGet, target, "Bearer good", nil); res.Code != http.StatusNotFound && res.Code != http.StatusBadRequest || w.reached != 0 {
			t.Errorf("%s: %d, reached %d, want a refusal before the handler", name, res.Code, w.reached)
		}
	}
}

func TestTwoRoutesThatShareAMethodAndSomeAddressAreRefusedWhenTheModuleLoadsWhateverTheOrderTheyAreDeclaredIn(t *testing.T) {
	w := newProtocolWorld(t)
	read := func(name, pattern string, methods ...string) api.ProtocolRoute {
		return api.ProtocolRoute{Name: name, Pattern: pattern, Methods: methods, Permission: "example.read"}
	}
	for name, pair := range map[string][2]api.ProtocolRoute{
		"a literal and a parameter in the same place":          {read("a", "{org}/tags/list", "GET"), read("b", "{org}/{name}/list", "GET")},
		"a name of several segments over a longer literal run": {read("a", "{org}/{name...}/tags/list", "GET"), read("b", "{org}/x/tags/{what}/list", "GET", "HEAD")},
		"two names of several segments in different places":    {read("a", "{org}/{name...}/blobs/{digest}", "GET"), read("b", "{org}/{name...}/{kind}/latest", "GET")},
		"a parameter against a name of several segments":       {read("a", "{org}/{one}/{two}", "GET"), read("b", "{org}/{name...}", "GET")},
	} {
		for order, routes := range map[string][]api.ProtocolRoute{"as written": {pair[0], pair[1]}, "reversed": {pair[1], pair[0]}} {
			cfg := w.config()
			cfg.Routes = routes
			if _, err := api.NewProtocol(cfg); !errors.Is(err, api.ErrProtocolRoute) || !errors.Is(err, api.ErrProtocolAmbiguous) {
				t.Errorf("%s, %s: NewProtocol = %v, want ErrProtocolRoute and ErrProtocolAmbiguous", name, order, err)
			}
		}
	}
	// Routes whose addresses never meet, or that share no method, are not ambiguous.
	for name, routes := range map[string][]api.ProtocolRoute{
		"another literal at the end": {read("a", "{org}/{name...}/tags/list", "GET"), read("b", "{org}/{name...}/blobs/{digest}", "GET")},
		"one has a trailing slash":   {read("a", "{org}/{name...}/blobs/uploads/", "POST"), read("b", "{org}/{name...}/blobs/{digest}", "POST")},
		"literals that never meet":   {read("a", "{org}/a/b", "GET"), read("b", "{org}/c/{x}", "GET")},
		"disjoint methods":           {read("a", "{org}/{name}", "GET"), read("b", "{org}/{other...}", "POST")},
	} {
		cfg := w.config()
		cfg.Routes = routes
		if _, err := api.NewProtocol(cfg); err != nil {
			t.Errorf("%s: NewProtocol = %v, want the routes accepted", name, err)
		}
	}
}

// A handler about to make something lasting has the Authorizer asked again: what it said when the request came is not enough for a
// caller removed since. It is asked outside any unit only.
func TestAProtocolCallAsksTheAuthorizerAgain(t *testing.T) {
	w := newProtocolWorld(t)
	gone := false
	w.authz = func(api.AuthzRequest) error {
		if gone {
			return api.ErrDenied
		}
		return nil
	}
	w.handle = func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
		first, err := call.Allowed(r.Context(), "example.read")
		gone = true
		cached, cerr := call.Allowed(r.Context(), "example.read")
		again, aerr := call.Reask(r.Context(), "example.read")
		after, ferr := call.Allowed(r.Context(), "example.read")
		if failed := errors.Join(err, cerr, aerr, ferr); failed != nil || !first || !cached || again || after {
			t.Errorf("first %v, cached %v, asked again %v, then %v, error %v", first, cached, again, after, failed)
		}
		if uerr := call.Read(r.Context(), func(ctx context.Context, _ *work.Unit) error {
			_, rerr := call.Reask(ctx, "example.read")
			return rerr
		}); !errors.Is(uerr, api.ErrUnitOpen) {
			t.Errorf("asked again inside a unit: %v", uerr)
		}
		rw.WriteHeader(http.StatusNoContent)
	}
	gone = false
	if res := w.do(w.door(), http.MethodGet, "/v2/acme/app/blobs/sha256:abc", "Bearer good", nil); res.Code != http.StatusNoContent {
		t.Errorf("answered %d", res.Code)
	}
}
