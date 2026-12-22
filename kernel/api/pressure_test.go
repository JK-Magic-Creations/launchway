package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// addrLimiter wraps a limiter and records the addresses it was asked about (the requests that spend), so a test can see which
// address the server counted a request against.
type addrLimiter struct {
	api.RateLimiter
	mu   sync.Mutex
	seen []string
}

func (l *addrLimiter) Allow(ctx context.Context, key api.RateKey) api.RateDecision {
	if key.Address != "" && !key.Failed {
		l.mu.Lock()
		l.seen = append(l.seen, key.Address)
		l.mu.Unlock()
	}
	return l.RateLimiter.Allow(ctx, key)
}

func (l *addrLimiter) last() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.seen[len(l.seen)-1]
}

// countingAuthn counts how often credentials were looked at.
type countingAuthn struct {
	api.Authenticator
	calls atomic.Int32
}

func (c *countingAuthn) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	c.calls.Add(1)
	return c.Authenticator.Authenticate(ctx, r)
}

// from serves a request as if it came from a peer, through the handler and no connection, and returns the answer.
func (w *world) from(peer, who string, headers ...string) *httptest.ResponseRecorder {
	w.t.Helper()
	req := httptest.NewRequestWithContext(w.t.Context(), "GET", whoamiPath, nil)
	req.RemoteAddr = peer
	if who != "" {
		req.Header.Set("Authorization", "Bearer "+who)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Add(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	w.srv.ServeHTTP(rec, req)
	return rec
}

func addressWorld(t *testing.T, buckets api.BucketConfig, trusted ...string) (*world, *addrLimiter, *countingAuthn) {
	lim, authn := &addrLimiter{}, &countingAuthn{}
	// Each of trusted is one proxy, its networks separated by commas, the one nearest the server first.
	var proxies [][]netip.Prefix
	for _, p := range trusted {
		proxies = append(proxies, prefixesOf(strings.Split(p, ",")...))
	}
	w := newWorld(t, options{tweak: func(w *world, cfg *api.Config) {
		lim.RateLimiter = api.NewTokenBucket(w.clk, buckets)
		cfg.Limiter = lim
		authn.Authenticator = cfg.Authenticator
		cfg.Authenticator = authn
		cfg.TrustedProxies = proxies
	}})
	return w, lim, authn
}

func generous() api.Bucket { return api.Bucket{PerSecond: 1e6, Burst: 1 << 20} }

func TestRequestsFromOneAddressAreLimitedBeforeAnyoneIsKnown(t *testing.T) {
	w, _, authn := addressWorld(t, api.BucketConfig{Caller: generous(), Organization: generous(), Address: api.Bucket{PerSecond: 1, Burst: 3}, AuthFailure: generous(), AuthFailureAddress: generous(), MaxKeys: 100})
	for i := range 3 {
		if got := w.from("192.0.2.1:5000", "").Code; got != 401 {
			t.Fatalf("request %d: %d", i+1, got)
		}
	}
	got := w.from("192.0.2.1:5001", "")
	if got.Code != 429 || got.Header().Get("Retry-After") == "" {
		t.Errorf("past the burst of the address: %d %v", got.Code, got.Header())
	}
	if n := authn.calls.Load(); n != 3 {
		t.Errorf("credentials were looked at %d times, want 3: a limited address costs no credential check", n)
	}
	if got = w.from("192.0.2.2:5000", ""); got.Code != 401 {
		t.Errorf("another address was refused: %d", got.Code)
	}
}

// Ten bad credentials from one address (a customer's whole office behind one NAT) are ten bad clients, not one: the others
// behind the address are let in, and only the bad client that keeps sending the same credential is told to wait.
func TestAnAddressWhoseCredentialsAreRefusedTooOftenIsNotAskedAgain(t *testing.T) {
	w, _, authn := addressWorld(t, api.BucketConfig{Caller: generous(), Organization: generous(), Address: generous(), AuthFailure: api.Bucket{PerSecond: 1, Burst: 2}, AuthFailureAddress: api.Bucket{PerSecond: 1, Burst: 6}, MaxKeys: 100})
	for i := range 2 {
		if got := w.from("192.0.2.1:1", "mallory").Code; got != 401 {
			t.Fatalf("guess %d: %d", i+1, got)
		}
	}
	before := authn.calls.Load()
	got := w.from("192.0.2.1:2", "mallory")
	if got.Code != 429 || got.Header().Get("Retry-After") == "" {
		t.Errorf("a third guess with the same credential: %d", got.Code)
	}
	if authn.calls.Load() != before {
		t.Error("a credential refused too often was checked again")
	}
	// The NAT case: a good credential from the same address, and other bad ones, are not shut out by mallory.
	if got = w.from("192.0.2.1:3", "alice"); got.Code != 200 {
		t.Errorf("a good credential from the address of a bad client: %d", got.Code)
	}
	if got = w.from("192.0.2.1:4", "other-bad"); got.Code != 401 {
		t.Errorf("another bad client behind the address was answered %d, want 401 (its own count)", got.Code)
	}
	// The backstop: a different credential each time still ends, whatever the credential.
	for i := range 6 {
		w.from("192.0.2.7:1", "guess-"+string(rune('a'+i)))
	}
	before = authn.calls.Load()
	if got = w.from("192.0.2.7:2", "guess-z"); got.Code != 429 {
		t.Errorf("a new guess from an address that had six refused: %d", got.Code)
	}
	if authn.calls.Load() != before {
		t.Error("a guess from a backstopped address was checked")
	}
	if got = w.from("192.0.2.9:1", "alice"); got.Code != 200 {
		t.Errorf("a good credential from another address: %d", got.Code)
	}
	// The wait ends with time, and a good credential is never counted as a failure.
	w.clk.Advance(10 * time.Second)
	if got = w.from("192.0.2.1:5", "mallory"); got.Code != 401 {
		t.Errorf("after the wait the credential is looked at again: %d", got.Code)
	}
}

// The address limit is for requests from nobody. All the Stations of one customer behind one address are limited as callers and
// as the Organization, and share nothing else: a thousand authenticated requests from one address pass an address limit of three.
func TestAuthenticatedRequestsAreNotCountedAgainstTheirAddress(t *testing.T) {
	w, lim, _ := addressWorld(t, api.BucketConfig{Caller: generous(), Organization: generous(), Address: api.Bucket{PerSecond: 1, Burst: 3}, AuthFailure: generous(), AuthFailureAddress: generous(), MaxKeys: 100})
	for i := range 200 {
		who := "alice"
		if i%2 == 1 {
			who = "bob"
		}
		if got := w.from("192.0.2.1:5000", who); got.Code != 200 {
			t.Fatalf("request %d from the shared address: %d", i, got.Code)
		}
	}
	if len(lim.seen) != 0 {
		t.Errorf("%d authenticated requests were counted against the address", len(lim.seen))
	}
}

func TestTheForwardedHeaderIsBelievedOnlyFromATrustedProxyAndReadFromTheRight(t *testing.T) {
	w, lim, _ := addressWorld(t, api.BucketConfig{Caller: generous(), Organization: generous(), Address: generous(), AuthFailure: generous(), MaxKeys: 100}, "10.0.0.0/8", "10.1.0.0/16")
	cases := []struct {
		name, peer string
		headers    []string
		want       string
	}{
		{"no proxy", "198.51.100.7:1", nil, "198.51.100.7"},
		{"a header from a peer that is not trusted is ignored", "198.51.100.7:1", []string{"X-Forwarded-For", "203.0.113.9"}, "198.51.100.7"},
		{"a header from a trusted proxy", "10.0.0.5:1", []string{"X-Forwarded-For", "203.0.113.9"}, "203.0.113.9"},
		{"a client's own claim in front of the proxy's entry is not believed", "10.0.0.5:1", []string{"X-Forwarded-For", "1.1.1.1, 203.0.113.9"}, "203.0.113.9"},
		{"a trusted hop in the chain is skipped", "10.0.0.5:1", []string{"X-Forwarded-For", "203.0.113.9, 10.1.2.3"}, "203.0.113.9"},
		{"two header lines are one chain", "10.0.0.5:1", []string{"X-Forwarded-For", "1.1.1.1", "X-Forwarded-For", "203.0.113.9"}, "203.0.113.9"},
		{"a header that is not an address is ignored", "10.0.0.5:1", []string{"X-Forwarded-For", "not-an-address"}, "10.0.0.5"},
		{"an IPv6 client counts as its /64", "[2001:db8:1:2:aaaa:bbbb:cccc:dddd]:9", nil, "2001:db8:1:2::/64"},
		{"a mapped IPv4 address is an IPv4 address", "[::ffff:192.0.2.4]:9", nil, "192.0.2.4"},
	}
	for _, c := range cases {
		w.from(c.peer, "", c.headers...)
		if got := lim.last(); got != c.want {
			t.Errorf("%s: counted against %q, want %q", c.name, got, c.want)
		}
	}
}

func TestTheServerShedsRequestsPastTheCapsInsteadOfQueueingThem(t *testing.T) {
	w := newWorld(t, options{tweak: func(_ *world, cfg *api.Config) {
		cfg.MaxInFlight, cfg.MaxInFlightPerOrganization = 2, 1
	}})
	answers := make(chan reply, 4)
	post := func(who, org string) {
		answers <- w.do("POST", "/v1/organizations/"+org+"/things", who, `{"name":"hold"}`)
	}
	go post("alice", "acme")
	<-w.things.started
	// The Organization's cap: a second request of acme is shed at once, with a retry hint, not queued.
	shed := w.do("POST", thingsPath, "alice", `{"name":"x"}`)
	if shed.status != 503 || shed.code(t) != "unavailable" || shed.header.Get("Retry-After") == "" {
		t.Fatalf("a request past the cap of its Organization: %d %s", shed.status, shed.body)
	}
	// The cap of the server: another Organization's request takes the second place, and a third is shed.
	go post("bob", "globex")
	<-w.things.started
	if shed = w.do("GET", whoamiPath, "alice", ""); shed.status != 503 || shed.header.Get("Retry-After") == "" {
		t.Fatalf("a request past the cap of the server: %d %s", shed.status, shed.body)
	}
	// The routes that need no credential are not shed, so the server can still be probed.
	if got := w.do("GET", "/v1/health", "", ""); got.status != 200 {
		t.Errorf("the liveness route was shed: %d", got.status)
	}
	close(w.things.release)
	for range 2 {
		if got := <-answers; got.status != 201 {
			t.Errorf("a held request: %d %s", got.status, got.body)
		}
	}
	if got := w.do("GET", whoamiPath, "alice", ""); got.status != 200 {
		t.Errorf("after the held requests ended the places were not free: %d", got.status)
	}
}

func TestReadinessReusesItsAnswerForAShortTimeAndLivenessAsksNothing(t *testing.T) {
	var checks atomic.Int32
	var failing atomic.Bool
	check := api.ReadyCheck{Name: "database", Check: func(context.Context) error {
		checks.Add(1)
		if failing.Load() {
			return errors.New("the database does not answer")
		}
		return nil
	}}
	w := newWorld(t, options{ready: []api.ReadyCheck{check}})
	for range 5 {
		if got := w.do("GET", "/v1/health", "", ""); got.status != 200 {
			t.Fatalf("liveness: %d", got.status)
		}
	}
	if n := checks.Load(); n != 0 {
		t.Fatalf("liveness asked the database %d times", n)
	}
	for range 20 {
		if got := w.do("GET", "/v1/ready", "", ""); got.status != 200 {
			t.Fatalf("readiness: %d", got.status)
		}
	}
	if n := checks.Load(); n != 1 {
		t.Fatalf("20 probes asked the database %d times, want 1", n)
	}
	failing.Store(true)
	if got := w.do("GET", "/v1/ready", "", ""); got.status != 200 {
		t.Errorf("a failure inside the cache time must not show yet: %d", got.status)
	}
	w.clk.Advance(3 * time.Second)
	if got := w.do("GET", "/v1/ready", "", ""); got.status != 503 {
		t.Errorf("after the cache time the failure shows: %d", got.status)
	}
	if n := checks.Load(); n != 2 {
		t.Errorf("checks: %d, want 2", n)
	}
}

// deadlines is a response writer that records the deadlines asked for.
type deadlines struct {
	*httptest.ResponseRecorder
	mu          sync.Mutex
	read, write []time.Time
}

func (d *deadlines) SetReadDeadline(t time.Time) error {
	d.mu.Lock()
	d.read = append(d.read, t)
	d.mu.Unlock()
	return nil
}

func (d *deadlines) SetWriteDeadline(t time.Time) error {
	d.mu.Lock()
	d.write = append(d.write, t)
	d.mu.Unlock()
	return nil
}

func TestEveryRouteHasATimeToReadAndATimeToWrite(t *testing.T) {
	w := newWorld(t, options{})
	lim := w.srv.ConnectionLimits()
	if lim.ReadHeader <= 0 || lim.Read < lim.ReadHeader || lim.Write <= 0 || lim.Idle <= 0 {
		t.Errorf("the limits of the connection: %+v", lim)
	}
	// A time to read is set for a request with a body; net/http is already reading the connection of one without, and it is
	// given none.
	for _, c := range []struct {
		method, path, body string
	}{{"GET", whoamiPath, ""}, {"POST", thingsPath, `{"name":"one"}`}, {"GET", "/v1/health", ""}, {"GET", "/no/such/route", ""}} {
		rec := &deadlines{ResponseRecorder: httptest.NewRecorder()}
		req := httptest.NewRequestWithContext(t.Context(), c.method, c.path, strings.NewReader(c.body))
		req.Header.Set("Authorization", "Bearer alice")
		if c.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		w.srv.ServeHTTP(rec, req)
		if len(rec.write) == 0 || rec.write[0].IsZero() {
			t.Errorf("%s: no time to write was set: %v", c.path, rec.write)
		}
		if set := len(rec.read) != 0 && !rec.read[0].IsZero(); set != (c.body != "") {
			t.Errorf("%s with a body of %d bytes: the times to read set are %v", c.path, len(c.body), rec.read)
		}
	}
}

// The count of refused credentials fails closed: when its tables are full of addresses that still owe time, an address that
// cannot be recorded is answered with the limit error (429, Retry-After), not with a plain refusal that leaves no trace. A good
// credential is never affected.
func TestRefusedCredentialsAreNeverLeftUncountedWhenTheTablesAreFull(t *testing.T) {
	slow := api.Bucket{PerSecond: 0.001, Burst: 5}
	w, _, _ := addressWorld(t, api.BucketConfig{Caller: generous(), Organization: generous(), AuthFailure: slow, AuthFailureAddress: slow, MaxKeys: 64})
	refusedPlain, limited := 0, 0
	for i := range 400 {
		rec := w.from(fmt.Sprintf("198.51.%d.%d:1", i/200, i%200+1), "guess")
		switch rec.Code {
		case 401:
			refusedPlain++
		case 429:
			limited++
			if rec.Header().Get("Retry-After") == "" {
				t.Fatal("the limit error has no Retry-After")
			}
		default:
			t.Fatalf("a refused credential was answered %d", rec.Code)
		}
	}
	// Each of the 64 slots of the backstop table (one key per shard, MaxKeys 64) can hold one address that owes time: no more
	// plain refusals than that were recorded, and every other attempt was turned away as limited.
	if refusedPlain > 64 || limited < 400-64 {
		t.Errorf("%d refusals were answered plainly and %d as limited: refusals that cannot be counted must not pass", refusedPlain, limited)
	}
	if got := w.from("203.0.113.77:1", "alice"); got.Code != 200 {
		t.Errorf("a good credential from an address the table could not hold: %d", got.Code)
	}
}

// forwardedTable is the table of cases kept in testdata/forwarded.json, which the Git transport's tests read too, so that the two
// places that read X-Forwarded-For answer alike.
type forwardedTable struct {
	Trusted [][]string `json:"trusted"`
	Cases   []struct {
		Name      string   `json:"name"`
		Peer      string   `json:"peer"`
		Forwarded []string `json:"forwarded"`
		Want      string   `json:"want"`
		Key       string   `json:"key"`
	} `json:"cases"`
}

func TestTheSharedTableOfForwardedAddressesHolds(t *testing.T) {
	raw, err := os.ReadFile("testdata/forwarded.json")
	if err != nil {
		t.Fatal(err)
	}
	var table forwardedTable
	if err = json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	var proxies []string
	for _, networks := range table.Trusted {
		proxies = append(proxies, strings.Join(networks, ","))
	}
	w, lim, _ := addressWorld(t, api.BucketConfig{Caller: generous(), Organization: generous(), Address: generous(), AuthFailure: generous(), MaxKeys: 100}, proxies...)
	for _, c := range table.Cases {
		var headers []string
		for _, h := range c.Forwarded {
			headers = append(headers, "X-Forwarded-For", h)
		}
		w.from(c.Peer, "", headers...)
		if got := lim.last(); got != c.Key {
			t.Errorf("%s: counted against %q, want %q", c.Name, got, c.Key)
		}
	}
}
