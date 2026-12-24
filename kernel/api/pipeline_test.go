package api_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

const (
	whoamiPath = "/v1/organizations/acme/whoami"
	thingsPath = "/v1/organizations/acme/things"
)

func TestWithNoAuthenticatorEveryRequestThatNeedsOneIsRefused(t *testing.T) {
	w := newWorld(t, options{})
	bare := newWorld(t, options{noAuthn: true})
	if got := bare.do("GET", whoamiPath, "alice", ""); got.status != 401 || got.code(t) != "unauthenticated" {
		t.Errorf("a server with no authenticator answered %d %s", got.status, got.body)
	}
	if got := bare.do("GET", "/v1/health", "", ""); got.status != 200 {
		t.Errorf("the route that declares no authentication was refused: %d", got.status)
	}
	if got := w.do("GET", whoamiPath, "", ""); got.status != 401 {
		t.Errorf("a request with no credential: %d", got.status)
	}
	if got := w.do("GET", whoamiPath, "mallory", ""); got.status != 401 {
		t.Errorf("a credential that is not known: %d", got.status)
	}
}

func TestWithNoAuthorizerNothingIsAllowed(t *testing.T) {
	w := newWorld(t, options{noAuthz: true})
	if got := w.do("GET", whoamiPath, "alice", ""); got.status != 404 {
		t.Errorf("a server with no authorizer answered %d %s", got.status, got.body)
	}
}

func TestAnOrganizationRouteIsServedToAMemberInsideTheBoundTransaction(t *testing.T) {
	w := newWorld(t, options{})
	got := w.do("GET", whoamiPath, "alice", "")
	if got.status != 200 || !strings.Contains(string(got.body), `"slug":"acme"`) || !strings.Contains(string(got.body), `"principal":"alice"`) {
		t.Fatalf("whoami: %d %s", got.status, got.body)
	}
	if got.header.Get("X-Request-Id") == "" || got.header.Get("Cache-Control") != versionedCacheControl || got.header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers: %v", got.header)
	}
}

func TestACallerOfAnotherOrganizationAndAMissingOrganizationAreTheSameAnswer(t *testing.T) {
	w := newWorld(t, options{})
	paths := []string{"/v1/organizations/globex/whoami", "/v1/organizations/nonesuch/whoami"}
	var normal []string
	for _, path := range paths {
		w.orgs.lookups.Store(0)
		w.authz.calls.Store(0)
		got := w.do("GET", path, "alice", "")
		if got.status != 404 || got.code(t) != "not_found" {
			t.Fatalf("%s: %d %s", path, got.status, got.body)
		}
		if w.orgs.lookups.Load() != 1 || w.authz.calls.Load() != 1 {
			t.Errorf("%s: %d lookups and %d authorisations: the two cases must do the same work", path, w.orgs.lookups.Load(), w.authz.calls.Load())
		}
		p := got.problem(t)
		delete(p, "request_id")
		normal = append(normal, strings.Join([]string{got.header.Get("Content-Type"), errString(p)}, "|"))
	}
	if normal[0] != normal[1] {
		t.Errorf("the answers differ:\n%s\n%s", normal[0], normal[1])
	}
}

func errString(p map[string]any) string {
	var parts []string
	for _, k := range []string{"type", "title", "status", "detail", "code"} {
		parts = append(parts, k+"="+fmt.Sprint(p[k]))
	}
	return strings.Join(parts, ";")
}

func TestEveryErrorIsAProblemDocumentThatNamesNoInternals(t *testing.T) {
	w := newWorld(t, options{})
	cases := []struct {
		name, method, path, body string
		status                   int
		code                     string
	}{
		{"a driver error", "POST", thingsPath, `{"name":"driver"}`, 500, "internal_error"},
		{"a panic", "POST", thingsPath, `{"name":"panic"}`, 500, "internal_error"},
		{"a code the contract does not list", "POST", thingsPath, `{"name":"undeclared"}`, 500, "internal_error"},
		{"a denial the handler found at the object", "POST", thingsPath, `{"name":"denied"}`, 404, "not_found"},
		{"a credential the handler found revoked", "POST", thingsPath, `{"name":"revoked"}`, 401, "unauthenticated"},
		{"a cursor the handler refused", "GET", thingsPath + "?limit=3", ``, 400, "invalid_cursor"},
		{"a tenancy error", "POST", thingsPath, `{"name":"suspended"}`, 403, "organization_suspended"},
		{"a rule of the object", "POST", thingsPath, `{"name":"fail"}`, 422, "unprocessable"},
		{"no such route", "GET", "/v1/nothing", ``, 404, "not_found"},
	}
	for _, c := range cases {
		got := w.do(c.method, c.path, "alice", c.body)
		if got.status != c.status || got.code(t) != c.code || got.header.Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s: %d %s %s", c.name, got.status, got.header.Get("Content-Type"), got.body)
		}
		for _, leak := range []string{"violates", "secret", "SQLSTATE", "relation", "pgx", "boom", "goroutine", ".go:"} {
			if strings.Contains(string(got.body), leak) {
				t.Errorf("%s: the answer leaks %q: %s", c.name, leak, got.body)
			}
		}
	}
}

func TestEveryMutatingRequestIsAuditedOnceAndAReadIsNot(t *testing.T) {
	w := newWorld(t, options{})
	w.do("GET", whoamiPath, "alice", "")
	w.do("POST", thingsPath, "alice", `{"name":"one"}`)
	w.do("POST", thingsPath, "", `{"name":"two"}`)
	w.do("POST", thingsPath, "alice", `{"name":"fail"}`)
	recs := w.audit.all()
	if len(recs) != 3 {
		t.Fatalf("%d records, want 3: %+v", len(recs), recs)
	}
	ok, noAuth, rejected := recs[0], recs[1], recs[2]
	if ok.Outcome != "succeeded" || ok.Principal != pid("alice").String() || ok.OperationID != "createThing" || ok.Organization == "" || ok.RequestID == "" || ok.Status != 201 {
		t.Errorf("the first record: %+v", ok)
	}
	if noAuth.Outcome != "rejected" || noAuth.Principal != "" || noAuth.Status != 401 || rejected.Outcome != "rejected" || rejected.Status != 422 {
		t.Errorf("the refused records: %+v %+v", noAuth, rejected)
	}
}

func TestReadinessChecksTheDependenciesAndHealthDoesNot(t *testing.T) {
	failing := errors.New("the database is gone")
	w := newWorld(t, options{ready: []api.ReadyCheck{{Name: "database", Check: func(context.Context) error { return failing }}}})
	if got := w.do("GET", "/v1/ready", "", ""); got.status != 503 || got.code(t) != "unavailable" || strings.Contains(string(got.body), "database") {
		t.Errorf("readiness: %d %s", got.status, got.body)
	}
	if got := w.do("GET", "/v1/health", "", ""); got.status != 200 {
		t.Errorf("health: %d", got.status)
	}
	ok := newWorld(t, options{})
	if got := ok.do("GET", "/v1/ready", "", ""); got.status != 200 {
		t.Errorf("readiness with no checks: %d", got.status)
	}
}

func TestTheContractIsServedAtAStablePath(t *testing.T) {
	w := newWorld(t, options{})
	got := w.do("GET", "/v1/openapi.json", "", "")
	if got.status != 200 || !strings.Contains(string(got.body), `"openapi":"3.1.0"`) || !strings.Contains(string(got.body), `"operationId":"echo"`) {
		t.Errorf("contract: %d %.200s", got.status, got.body)
	}
}

func TestAConditionalGetAnswersNotModified(t *testing.T) {
	w := newWorld(t, options{})
	first := w.do("GET", whoamiPath, "alice", "")
	tag := first.header.Get("ETag")
	if first.status != 200 || tag == "" {
		t.Fatalf("first: %d %v", first.status, first.header)
	}
	if got := w.do("GET", whoamiPath, "alice", "", "If-None-Match", tag); got.status != 304 || len(got.body) != 0 || got.header.Get("ETag") != tag {
		t.Errorf("conditional: %d %q", got.status, got.body)
	}
	if got := w.do("GET", whoamiPath, "alice", "", "If-None-Match", `"other"`); got.status != 200 {
		t.Errorf("another tag: %d", got.status)
	}
	if got := w.do("GET", whoamiPath, "bob", "", "If-None-Match", tag); got.status != 200 {
		t.Errorf("the tag of another caller must not match: %d", got.status)
	}
}

func TestAnUpdateNeedsTheVersionItChanges(t *testing.T) {
	w := newWorld(t, options{})
	path := "/v1/organizations/acme/things/0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10"
	body := `{"name":"renamed"}`
	if got := w.do("PUT", path, "alice", body); got.status != 428 || got.code(t) != "precondition_required" {
		t.Errorf("no If-Match: %d %s", got.status, got.body)
	}
	if got := w.do("PUT", path, "alice", body, "If-Match", `"stale"`); got.status != 412 || got.code(t) != "precondition_failed" {
		t.Errorf("stale If-Match: %d %s", got.status, got.body)
	}
	tag := w.do("PUT", path, "alice", body, "If-Match", "*").header.Get("ETag")
	if got := w.do("PUT", path, "alice", body, "If-Match", tag); got.status != 200 {
		t.Errorf("current If-Match: %d %s", got.status, got.body)
	}
}

// A CDN that transforms an answer makes its ETag weak, and the page sends back what it was given.
func TestAnUpdateAcceptsTheWeakFormOfTheTagItWasGiven(t *testing.T) {
	w := newWorld(t, options{})
	path := "/v1/organizations/acme/things/0192f6c2-7c4a-7b1e-9d1a-3f8f0e2a4b10"
	body := `{"name":"renamed"}`
	tag := w.do("PUT", path, "alice", body, "If-Match", "*").header.Get("ETag")
	if got := w.do("PUT", path, "alice", body, "If-Match", "W/"+tag); got.status != 200 {
		t.Errorf("weak form of the current tag: %d %s", got.status, got.body)
	}
	if got := w.do("PUT", path, "alice", body, "If-Match", `W/"stale"`); got.status != 412 || got.code(t) != "precondition_failed" {
		t.Errorf("weak form of another tag: %d %s", got.status, got.body)
	}
}

func TestACreateAnswersWithItsStatusAndLocation(t *testing.T) {
	w := newWorld(t, options{})
	got := w.do("POST", thingsPath, "alice", `{"name":"made"}`)
	if got.status != http.StatusCreated || !strings.HasPrefix(got.header.Get("Location"), "/v1/organizations/acme/things/") {
		t.Errorf("create: %d %v", got.status, got.header)
	}
}
