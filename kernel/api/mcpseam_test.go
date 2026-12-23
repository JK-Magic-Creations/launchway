package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// probe is the tools endpoint of these tests: it makes the one request its test names through the door, as the caller, and says what
// the door answered. It is the seam of the server and nothing of the protocol (kernel/api/mcp tests that).
type probe struct {
	requests func(in *api.Inner) []api.InnerRequest
	answers  chan []api.InnerAnswer
}

func (p *probe) Serve(ctx context.Context, in *api.Inner, _ []byte) (int, []byte, error) {
	var got []api.InnerAnswer
	for _, rq := range p.requests(in) {
		rq.MaxAnswer = 1 << 20
		a, err := in.Do(ctx, rq)
		if err != nil {
			return 0, nil, err
		}
		got = append(got, a)
	}
	p.answers <- got
	return http.StatusOK, []byte(`{"jsonrpc":"2.0","id":1,"result":{}}`), nil
}

// tokened gives the principals of the test authenticator a token id, which is what the per-token limit counts.
type tokened struct{ api.Authenticator }

func (t tokened) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	p, err := t.Authenticator.Authenticate(ctx, r)
	if err == nil {
		p.TokenRef = uuid.NewSHA1(uuid.NameSpaceURL, []byte("token:"+nameOf(p.ID)))
	}
	return p, err
}

// seen keeps the headers of every request the authenticator was asked about, by path.
type seen struct {
	api.Authenticator
	mu   sync.Mutex
	logs map[string][]http.Header
}

func (s *seen) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	s.mu.Lock()
	s.logs[r.URL.Path] = append(s.logs[r.URL.Path], r.Header.Clone())
	s.mu.Unlock()
	return s.Authenticator.Authenticate(ctx, r)
}

// keyed counts the keys the rate limiter was asked about, apart from the checks that only look.
type keyed struct {
	api.RateLimiter
	mu     sync.Mutex
	tokens map[string]int
	people map[string]int
}

func (k *keyed) Allow(ctx context.Context, key api.RateKey) api.RateDecision {
	k.mu.Lock()
	if !key.Peek {
		if key.Token != "" {
			k.tokens[key.Token]++
		}
		if key.Caller != "" && key.Organization == "" {
			k.people[key.Caller]++
		}
	}
	k.mu.Unlock()
	return k.RateLimiter.Allow(ctx, key)
}

const (
	mcpPath    = "/v1/organizations/acme/mcp"
	decisionOf = "/v1/organizations/acme/agentry-decisions"
)

// seamWorld is a world whose tools endpoint is the probe.
func seamWorld(t *testing.T, requests func(in *api.Inner) []api.InnerRequest, tweak func(w *world, cfg *api.Config)) (*world, *probe) {
	t.Helper()
	return seamWorldOf(t, agentModule{}, requests, tweak)
}

func seamWorldOf(t *testing.T, m agentModule, requests func(in *api.Inner) []api.InnerRequest, tweak func(w *world, cfg *api.Config)) (*world, *probe) {
	t.Helper()
	p := &probe{requests: requests, answers: make(chan []api.InnerAnswer, 4)}
	w := newWorld(t, options{modules: []api.Module{m}, tweak: func(w *world, cfg *api.Config) {
		cfg.MCP = p
		cfg.Authenticator = tokened{kindOf{cfg.Authenticator}}
		cfg.Authorizer = api.RefuseAgentDecisions(w.authz)
		if tweak != nil {
			tweak(w, cfg)
		}
	}})
	for _, name := range []string{"agent-ann", "service-ann"} {
		w.creds.Store(name, true)
		w.authz.of[name] = []string{"acme"}
	}
	return w, p
}

func decisionRequest(*api.Inner) []api.InnerRequest {
	return []api.InnerRequest{{Tool: "agentry_decide", Operation: "agentryDecide", Method: http.MethodDelete, Path: decisionOf}}
}

// A decision is refused to every call that comes through the tools endpoint, whoever holds the token: the same person's call over the
// plain API is allowed. The refusal is a denial like any other, recorded in the person's name and as made through MCP.
func TestADecisionIsRefusedAtTheDoorWhenItComesThroughMCPAndNotOtherwise(t *testing.T) {
	w, p := seamWorld(t, decisionRequest, nil)
	if r := w.do(http.MethodPost, mcpPath, "alice", `{}`); r.status != http.StatusOK {
		t.Fatalf("the endpoint: %d %s", r.status, r.body)
	}
	if got := <-p.answers; len(got) != 1 || got[0].Status != http.StatusNotFound {
		t.Fatalf("a decision through MCP: %+v", got)
	}
	if got := w.awaitDenials(1); got[api.DenialRecorded] != 1 {
		t.Fatalf("what became of the denial: %v", got)
	}
	rows := w.entriesOfKind(api.KindDenied)
	if len(rows) != 1 || rows[0].Actor.Via != entry.ViaMCP || rows[0].Actor.Kind != entry.ActorPerson || rows[0].Actor.Ref != pid("alice") {
		t.Errorf("the denial: %+v", rows)
	}
	if r := w.do(http.MethodDelete, decisionOf, "alice", ""); r.status != http.StatusOK {
		t.Errorf("the same person over the plain API: %d %s", r.status, r.body)
	}
}

// What an operation itself refuses a call through the tools endpoint is in the ledger as what the door refuses is, bounded in the same way; an
// answer that is no refusal is not, and neither is the same refusal over the plain API.
func TestWhatAnOperationRefusesAToolIsRecorded(t *testing.T) {
	const do = "/v1/organizations/acme/agentry/change"
	for name, c := range map[string]struct {
		err    error
		denied bool
	}{
		"a decision on the way": {api.NewError("forbidden", "An agent may not."), true}, "a missing passkey": {api.NewError("step_up_required", "Use a passkey."), true},
		"no right": {fmt.Errorf("in the way: %w", api.ErrDenied), true}, "a thing that is not there": {api.NewError("not_found", "There is none."), false},
	} {
		t.Run(name, func(t *testing.T) {
			w, p := seamWorldOf(t, agentModule{refuse: c.err}, func(*api.Inner) []api.InnerRequest {
				return []api.InnerRequest{{Tool: "agentry_do", Operation: "agentryDo", Method: http.MethodDelete, Path: do}, {Tool: "agentry_decide", Operation: "agentryDecide", Method: http.MethodDelete, Path: decisionOf}}
			}, nil)
			w.do(http.MethodDelete, do, "alice", "")
			if r := w.do(http.MethodPost, mcpPath, "alice", `{}`); r.status != http.StatusOK {
				t.Fatalf("the endpoint: %d %s", r.status, r.body)
			}
			if got := <-p.answers; got[0].Status < 400 {
				t.Fatalf("the tool: %+v", got)
			}
			want := 1 // the decision, which the door refuses after it, so what is recorded before is all there is
			if c.denied {
				want = 2
			}
			w.awaitDenials(want)
			if rows := w.entriesOfKind(api.KindDenied); len(rows) != want || rows[0].Actor.Via != entry.ViaMCP {
				t.Errorf("the denials: %+v", rows)
			}
		})
	}
}

// A push that an operation made and the rules of the refs refused is answered in the words of the refusal and keeps its own entry; those of one
// caller are bounded as the denials are, however the caller came in.
func TestTheRefusedPushesOfAMinuteAreRecordedAndTheRestCounted(t *testing.T) {
	const do = "/v1/organizations/acme/agentry/change"
	record := entry.Entry{Kind: api.KindRead, Target: entry.TargetOfCall(uuid.New()), Outcome: entry.Denied, Facts: map[string]any{"limit": int64(7)}}
	w, _ := seamWorldOf(t, agentModule{refuse: &api.RefusedPush{Message: "The push was refused.", Record: &record}}, func(*api.Inner) []api.InnerRequest { return nil }, nil)
	const extra = 3
	for range api.DeniedIndividually + extra {
		if r := w.do(http.MethodDelete, do, "alice", ""); r.status != http.StatusUnprocessableEntity || !strings.Contains(string(r.body), "The push was refused.") {
			t.Fatalf("the answer: %d %s", r.status, r.body)
		}
	}
	if got := w.awaitDenials(api.DeniedIndividually + extra); got[api.DenialRecorded] != api.DeniedIndividually || got[api.DenialCounted] != extra {
		t.Errorf("what became of them: %v", got)
	}
	if rows := w.entriesOfKind(api.KindRead); len(rows) != api.DeniedIndividually {
		t.Errorf("%d entries", len(rows))
	}
}

// What a call through the tools endpoint changes is recorded as made through MCP, in the caller's name; the same change over the
// plain API is recorded as made with a token.
func TestACallThroughMCPIsRecordedAsMadeThroughMCP(t *testing.T) {
	create := func(*api.Inner) []api.InnerRequest {
		return []api.InnerRequest{{Tool: "create_thing", Operation: "createThing", Method: http.MethodPost, Path: "/v1/organizations/acme/things", Body: []byte(`{"name":"viaone"}`), IdempotencyKey: "key-viaone-1"}}
	}
	w, p := seamWorld(t, create, nil)
	if r := w.do(http.MethodPost, mcpPath, "alice", `{}`); r.status != http.StatusOK {
		t.Fatalf("the endpoint: %d %s", r.status, r.body)
	}
	if got := <-p.answers; len(got) != 1 || got[0].Status != http.StatusCreated {
		t.Fatalf("the call: %+v", got)
	}
	w.expectVia(entry.ViaMCP, "viaone")
	if r := w.do(http.MethodPost, "/v1/organizations/acme/things", "alice", `{"name":"plain"}`); r.status != http.StatusCreated {
		t.Fatalf("the plain call: %d %s", r.status, r.body)
	}
	w.expectVia(entry.ViaToken, "plain")
}

// expectVia says every entry of the thing named was written in the name of alice by the way given.
func (w *world) expectVia(via, name string) {
	w.t.Helper()
	target := uuid.NewSHA1(uuid.NameSpaceURL, []byte(name))
	found := 0
	for _, r := range w.rec.Entries() {
		if r.Target.ID != target || r.Kind != thingCreated {
			continue
		}
		found++
		if r.Actor.Via != via || r.Actor.Ref != pid("alice") || r.Actor.TokenRef == uuid.Nil {
			w.t.Errorf("the entry of %s was written as %+v, want via %s", name, r.Actor, via)
		}
	}
	if found != 1 {
		w.t.Errorf("entries of %s: %d", name, found)
	}
}

// A header an outside client sends, whatever it says, never makes a call a call through MCP, and never reaches the call a tool makes:
// the request of a tool is made from nothing but the method, the path, the query and the three headers a tool may set, and the
// credential of the call that made it.
func TestAnOutsideHeaderCannotSetViaMCPAndNeverReachesTheInnerRequest(t *testing.T) {
	create := func(*api.Inner) []api.InnerRequest {
		return []api.InnerRequest{{Tool: "create_thing", Operation: "createThing", Method: http.MethodPost, Path: "/v1/organizations/acme/things", Body: []byte(`{"name":"headers"}`), IdempotencyKey: "key-headers-1", IfMatch: "\"x\""}}
	}
	log := &seen{logs: map[string][]http.Header{}}
	w, p := seamWorld(t, create, func(_ *world, cfg *api.Config) {
		log.Authenticator = cfg.Authenticator
		cfg.Authenticator = log
	})
	r := w.do(http.MethodPost, mcpPath, "alice", `{}`, "X-Launchway-Via", "mcp", "X-Evil", "1", "X-Forwarded-For", "203.0.113.9", "Idempotency-Key", "outside-key-1", "If-Match", "\"outside\"", "Accept-Language", "de")
	if r.status != http.StatusOK {
		t.Fatalf("the endpoint: %d %s", r.status, r.body)
	}
	<-p.answers
	inner := log.logs["/v1/organizations/acme/things"]
	if len(inner) != 1 {
		t.Fatalf("inner requests: %v", log.logs)
	}
	for name := range inner[0] {
		switch name {
		case "Authorization", "Accept", "Content-Type", "Idempotency-Key", "If-Match":
		default:
			t.Errorf("the inner request carries the header %s", name)
		}
	}
	if got := inner[0].Get("Idempotency-Key"); got != "key-headers-1" || inner[0].Get("If-Match") != `"x"` {
		t.Errorf("the key and the ETag are the tool's, and are %q %q", got, inner[0].Get("If-Match"))
	}
	// The header of the outside client changes nothing of a plain call: the entry is made with a token.
	if r := w.do(http.MethodPost, "/v1/organizations/acme/things", "alice", `{"name":"liar"}`, "X-Launchway-Via", "mcp"); r.status != http.StatusCreated {
		t.Fatalf("the plain call: %d %s", r.status, r.body)
	}
	w.expectVia(entry.ViaToken, "liar")
	if r := w.do(http.MethodPost, "/v1/organizations/acme/things", "alice", `{"name":"cliar"}`, "X-Launchway-Via", "cli"); r.status != http.StatusCreated {
		t.Fatalf("the plain call: %d %s", r.status, r.body)
	}
	w.expectVia(entry.ViaToken, "cliar")
}

// The call a tool makes is counted by the limits of its own: the caller's, once more; the limit of the token was spent once, by the
// call of the endpoint that made it.
func TestTheInnerCallIsCountedByItsOwnLimitsAndTheOuterByTheTokens(t *testing.T) {
	list := func(*api.Inner) []api.InnerRequest {
		return []api.InnerRequest{{Tool: "list_things", Operation: "listThings", Method: http.MethodGet, Path: "/v1/organizations/acme/things"}}
	}
	count := &keyed{tokens: map[string]int{}, people: map[string]int{}}
	w, p := seamWorld(t, list, func(w *world, cfg *api.Config) {
		count.RateLimiter = api.NewTokenBucket(w.clk, api.DefaultBuckets())
		cfg.Limiter = count
	})
	if r := w.do(http.MethodPost, mcpPath, "alice", `{}`); r.status != http.StatusOK {
		t.Fatalf("the endpoint: %d %s", r.status, r.body)
	}
	if got := <-p.answers; len(got) != 1 || got[0].Status != http.StatusOK {
		t.Fatalf("the call: %+v", got)
	}
	token := uuid.NewSHA1(uuid.NameSpaceURL, []byte("token:alice")).String()
	count.mu.Lock()
	defer count.mu.Unlock()
	if count.tokens[token] != 1 || count.people[pid("alice").String()] != 2 {
		t.Errorf("the token's limit was asked %d times and the caller's %d: want 1 and 2", count.tokens[token], count.people[pid("alice").String()])
	}
}

// A tool cannot call the endpoint, and a request that only looks like one a tool made, from outside, is not one.
func TestAToolCannotCallTheEndpointItself(t *testing.T) {
	again := func(*api.Inner) []api.InnerRequest {
		return []api.InnerRequest{{Tool: "mcp_call", Operation: "mcpCall", Method: http.MethodPost, Path: mcpPath, Body: []byte(`{}`)}}
	}
	w, p := seamWorld(t, again, nil)
	if r := w.do(http.MethodPost, mcpPath, "alice", `{}`); r.status != http.StatusOK {
		t.Fatalf("the endpoint: %d %s", r.status, r.body)
	}
	if got := <-p.answers; len(got) != 1 || got[0].Status != http.StatusNotFound {
		t.Errorf("the endpoint called through itself: %+v", got)
	}
}

// The route needs a bearer token (401 says how), takes a POST only, and a body over its class's limit is refused before it is read.
func TestTheEndpointIsPostOnlyBearerOnlyAndBounded(t *testing.T) {
	w, _ := seamWorld(t, decisionRequest, nil)
	r := w.do(http.MethodPost, mcpPath, "", `{}`)
	if r.status != http.StatusUnauthorized || r.header.Get("WWW-Authenticate") != `Bearer realm="launchway"` {
		t.Errorf("without a credential: %d %v", r.status, r.header)
	}
	if r := w.do(http.MethodGet, mcpPath, "alice", ""); r.status != http.StatusMethodNotAllowed || r.header.Get("Allow") != "POST" {
		t.Errorf("a GET: %d %v", r.status, r.header)
	}
	big := `{"x":"` + strings.Repeat("a", 1<<20) + `"}`
	if r := w.do(http.MethodPost, mcpPath, "alice", big); r.status != http.StatusRequestEntityTooLarge {
		t.Errorf("a body over 1 MiB: %d", r.status)
	}
	if r := w.do(http.MethodPost, "/v1/organizations/globex/mcp", "alice", `{}`); r.status != http.StatusNotFound {
		t.Errorf("another Organization's endpoint: %d", r.status)
	}
}

// Without an endpoint the server has no such route.
func TestWithoutAnEndpointThereIsNoToolsRoute(t *testing.T) {
	w := newWorld(t, options{})
	if r := w.do(http.MethodPost, mcpPath, "alice", `{}`); r.status != http.StatusNotFound {
		t.Errorf("the route of a server with no endpoint: %d", r.status)
	}
	var doc struct {
		Paths map[string]json.RawMessage `json:"paths"`
	}
	if r := w.do(http.MethodGet, "/v1/openapi.json", "", ""); json.Unmarshal(r.body, &doc) != nil || doc.Paths[mcpPath] != nil {
		t.Errorf("the contract names the route")
	}
}

// A tool call is for one operation: the path is made from the tool's inputs, and a value that equals a literal segment of another
// route (here purge, where a kind goes) would reach that route. The door answers not found, and records the refusal as a denial of the
// caller made through MCP; a request that names the other operation reaches it.
func TestAToolCallIsPinnedToItsOperation(t *testing.T) {
	const purge = "/v1/organizations/acme/agentry/purge"
	w, p := seamWorld(t, func(*api.Inner) []api.InnerRequest {
		return []api.InnerRequest{
			{Tool: "agentry_do", Operation: "agentryDo", Method: http.MethodDelete, Path: purge},
			{Tool: "agentry_purge", Operation: "agentryPurge", Method: http.MethodDelete, Path: purge},
		}
	}, nil)
	if r := w.do(http.MethodPost, mcpPath, "alice", `{}`); r.status != http.StatusOK {
		t.Fatalf("the endpoint: %d %s", r.status, r.body)
	}
	got := <-p.answers
	if len(got) != 2 || got[0].Status != http.StatusNotFound || got[1].Status != http.StatusOK {
		t.Fatalf("the three requests: %+v", got)
	}
	if recorded := w.awaitDenials(1); recorded[api.DenialRecorded] != 1 {
		t.Fatalf("what became of the denial: %v", recorded)
	}
	if rows := w.entriesOfKind(api.KindDenied); len(rows) != 1 || rows[0].Actor.Via != entry.ViaMCP {
		t.Errorf("the denial: %+v", rows)
	}
}

// The refusal of a decision is the door's own, not the wrapper's: with an Authorizer that allows everything, a decision through MCP is
// still refused and the same call over the plain API is not.
func TestTheDoorRefusesADecisionThroughMCPWithNoWrapperBelow(t *testing.T) {
	w, p := seamWorld(t, decisionRequest, func(w *world, cfg *api.Config) { cfg.Authorizer = w.authz })
	if r := w.do(http.MethodPost, mcpPath, "alice", `{}`); r.status != http.StatusOK {
		t.Fatalf("the endpoint: %d %s", r.status, r.body)
	}
	if got := <-p.answers; len(got) != 1 || got[0].Status != http.StatusNotFound {
		t.Fatalf("a decision through MCP: %+v", got)
	}
	if r := w.do(http.MethodDelete, decisionOf, "alice", ""); r.status != http.StatusOK {
		t.Errorf("the same person over the plain API: %d %s", r.status, r.body)
	}
}

// addresses keeps the addresses the limiter was asked about when a credential was looked at.
type addresses struct {
	api.RateLimiter
	mu   sync.Mutex
	seen map[string]int
}

func (a *addresses) Allow(ctx context.Context, key api.RateKey) api.RateDecision {
	if key.Failed && key.Peek {
		a.mu.Lock()
		a.seen[key.Address]++
		a.mu.Unlock()
	}
	return a.RateLimiter.Allow(ctx, key)
}

// The request a tool makes is counted against the address of the call that made it, so the limits of an address (of credentials refused,
// of requests from nobody) see the client and not the process.
func TestTheOuterCallersAddressReachesTheInnerRequestsLimits(t *testing.T) {
	spy := &addresses{seen: map[string]int{}}
	w, p := seamWorld(t, decisionRequest, func(w *world, cfg *api.Config) {
		spy.RateLimiter = api.NewTokenBucket(w.clk, api.DefaultBuckets())
		cfg.Limiter = spy
	})
	if r := w.do(http.MethodPost, mcpPath, "alice", `{}`); r.status != http.StatusOK {
		t.Fatalf("the endpoint: %d %s", r.status, r.body)
	}
	<-p.answers
	spy.mu.Lock()
	defer spy.mu.Unlock()
	if len(spy.seen) != 1 || spy.seen[""] != 0 {
		t.Fatalf("the addresses asked about: %v", spy.seen)
	}
	for _, n := range spy.seen {
		if n != 3 {
			t.Errorf("the address was asked about %d times: the outer call should ask twice and the inner one, whose credential was just accepted, once", n)
		}
	}
}

// A request that names no operation is not made: with no pin, a value that equals a literal segment could reach another route. The
// endpoint's own request refuses it before the door sees it.
func TestAnInnerRequestThatNamesNoOperationIsRefused(t *testing.T) {
	failed := make(chan error, 1)
	w, p := seamWorld(t, func(in *api.Inner) []api.InnerRequest {
		_, err := in.Do(t.Context(), api.InnerRequest{Tool: "list_things", Method: http.MethodGet, Path: "/v1/organizations/acme/things"})
		failed <- err
		return nil
	}, nil)
	if r := w.do(http.MethodPost, mcpPath, "alice", `{}`); r.status != http.StatusOK {
		t.Fatalf("the endpoint: %d %s", r.status, r.body)
	}
	if err := <-failed; !errors.Is(err, api.ErrInner) {
		t.Errorf("a request with no operation: %v", err)
	}
	<-p.answers
}

// A change that was committed before the client went away stays made and recorded, as made through MCP: the disconnect cancels what is
// still running, never what was already done.
func TestAChangeCommittedBeforeTheClientLeavesIsStillRecorded(t *testing.T) {
	committed := make(chan struct{})
	release := make(chan struct{})
	w, _ := seamWorld(t, func(in *api.Inner) []api.InnerRequest {
		a, err := in.Do(t.Context(), api.InnerRequest{Tool: "create_thing", Operation: "createThing", Method: http.MethodPost, Path: "/v1/organizations/acme/things",
			Body: []byte(`{"name":"beforegone"}`), IdempotencyKey: "key-beforegone-1", MaxAnswer: 1 << 20})
		if err != nil || a.Status != http.StatusCreated {
			t.Errorf("the change: %d %v", a.Status, err)
		}
		close(committed)
		<-release
		return nil
	}, nil)
	ctx, cancel := context.WithCancel(t.Context())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.ts.URL+mcpPath, strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer alice")
	gone := make(chan error, 1)
	go func() {
		res, derr := w.ts.Client().Do(req)
		if derr == nil {
			derr = res.Body.Close()
		}
		gone <- derr
	}()
	<-committed
	cancel()
	if err = <-gone; err == nil {
		t.Fatal("the client was not cut off")
	}
	close(release)
	w.ts.Close() // waits for the call that was in progress
	w.expectVia(entry.ViaMCP, "beforegone")
}
