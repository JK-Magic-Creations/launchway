package role

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

func TestTheRateOfOneCallerIsLimitedAndFillsAgainWithTime(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC))
	l := newLimiter(Limits{MaxConcurrent: 1, MaxPerCaller: 1, MaxPending: 1, RatePerCaller: 2, RateBurst: 3}, clk)
	for i := range 3 {
		if _, ok := l.allow("a"); !ok {
			t.Fatalf("request %d of a burst of 3 was refused", i+1)
		}
	}
	retry, ok := l.allow("a")
	if ok || retry <= 0 || retry > time.Second {
		t.Fatalf("a fourth request at once was allowed=%v with a wait of %s, want refused with a wait up to a second", ok, retry)
	}
	if _, ok = l.allow("b"); !ok {
		t.Fatal("another caller was limited by the first")
	}
	clk.Advance(time.Second) // two tokens at two a second
	for i := range 2 {
		if _, ok = l.allow("a"); !ok {
			t.Fatalf("request %d after a second was refused", i+1)
		}
	}
	if _, ok = l.allow("a"); ok {
		t.Fatal("more than the rate was allowed")
	}
	clk.Advance(time.Minute)
	for i := range 2 {
		if _, ok = l.allow("a"); !ok {
			t.Fatalf("request %d after the allowance filled again was refused", i+1)
		}
	}
}

func TestAFullRateTableEvictsItsLeastRecentlyUsedCaller(t *testing.T) {
	clk := clock.NewFake(time.Unix(0, 0))
	l := newLimiter(Limits{MaxConcurrent: 1, MaxPerCaller: 1, MaxPending: 1, RatePerCaller: 1, RateBurst: 1}, clk)
	for i := range bucketsToKeep {
		if _, ok := l.allow("caller-" + itoa(i)); !ok {
			t.Fatalf("caller %d's first request was refused", i)
		}
	}
	clk.Advance(time.Second)
	if _, ok := l.allow("caller-1"); !ok {
		t.Fatal("making an old caller recent refused its request")
	}
	if _, ok := l.allow("new"); !ok {
		t.Fatal("a new caller was refused when the table was full")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_, oldestKept := l.buckets["caller-0"]
	_, recentKept := l.buckets["caller-1"]
	if oldestKept || !recentKept || len(l.buckets) != bucketsToKeep || l.recent.Len() != bucketsToKeep {
		t.Fatalf("after eviction: oldest kept=%v, recent kept=%v, %d buckets and %d LRU entries", oldestKept, recentKept, len(l.buckets), l.recent.Len())
	}
}

func TestThePendingBoundIsHeldAndGivenBack(t *testing.T) {
	l := newLimiter(Limits{MaxConcurrent: 1, MaxPerCaller: 1, MaxPending: 2, RatePerCaller: 1, RateBurst: 1}, clock.NewFake(time.Unix(0, 0)))
	a, err := l.admit()
	if err != nil {
		t.Fatal(err)
	}
	b, err := l.admit()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.admit(); err == nil {
		t.Fatal("a third request was admitted past a bound of two")
	}
	a()
	a() // giving back twice does not give back two
	c, err := l.admit()
	if err != nil {
		t.Fatalf("a place given back was not free: %v", err)
	}
	if _, err = l.admit(); err == nil {
		t.Fatal("giving a place back twice made room for another")
	}
	b()
	c()
}

// countingAuth counts the questions it is asked and holds them until released.
type countingAuth struct {
	asked   atomic.Int64
	entered chan struct{}
	release chan struct{}
	mu      sync.Mutex
	clients []string
}

type queuedAuth struct {
	clock  *clock.Fake
	second Decision
	calls  atomic.Int64
}

func (a *queuedAuth) Authorize(context.Context, Access) (Decision, error) {
	if a.calls.Add(1) == 1 {
		return Decision{Verdict: Allow, StartBy: a.clock.Now().Add(5 * time.Second)}, nil
	}
	return a.second, nil
}

func TestAQueuedRequestStartsOnlyWithFreshAccessForItsCallerSlot(t *testing.T) {
	epoch := time.Unix(1_700_000_000, 0)
	for _, tc := range []struct {
		name  string
		fresh Decision
		runs  int
		code  int
	}{
		{"unchanged", Decision{Verdict: Allow, StartBy: epoch.Add(10 * time.Second)}, 1, http.StatusOK},
		{"expired", Decision{Verdict: Allow, StartBy: epoch.Add(5 * time.Second)}, 0, http.StatusServiceUnavailable},
		{"different caller", Decision{Verdict: Allow, Caller: "alice", StartBy: epoch.Add(10 * time.Second)}, 0, http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auth := &queuedAuth{clock: clock.NewFake(epoch), second: tc.fresh}
			h := newHarness(t, func(c *Config) {
				c.Clock, c.Authorizer = auth.clock, auth
				c.Limits.MaxConcurrent, c.Limits.MaxPerCaller = 1, 1
			})
			org, repo := newID(t), newID(t)
			h.repository(org, repo, "main", policy{public: true})
			release, err := h.srv.slots.acquire(t.Context(), "other", time.Second, nil)
			if err != nil {
				t.Fatal(err)
			}
			before := len(h.runner.processes())
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, h.url(org, repo)+"/info/refs?service=git-upload-pack", nil)
			w := httptest.NewRecorder()
			var wg sync.WaitGroup
			wg.Go(func() { h.srv.ServeHTTP(w, req) })
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			err = h.srv.slots.waitUntilWaiting(ctx, 1)
			auth.clock.Advance(5 * time.Second)
			release()
			wg.Wait()
			if err != nil {
				t.Fatal(err)
			}
			if runs := len(h.runner.processes()) - before; w.Code != tc.code || runs != tc.runs || auth.calls.Load() != 2 {
				t.Fatalf("queued request: status %d, %d Git starts, %d authorization calls", w.Code, runs, auth.calls.Load())
			}
		})
	}
}

func (a *countingAuth) Authorize(ctx context.Context, acc Access) (Decision, error) {
	a.asked.Add(1)
	if a.entered != nil {
		a.entered <- struct{}{}
	}
	a.mu.Lock()
	a.clients = append(a.clients, acc.ClientAddr)
	a.mu.Unlock()
	if a.release != nil {
		select {
		case <-a.release:
		case <-ctx.Done():
			return Decision{}, ctx.Err()
		}
	}
	return Decision{Verdict: Allow, Caller: "alice"}, nil
}

func TestRequestsPastThePendingBoundAreRefusedBeforeTheAuthorizerIsAsked(t *testing.T) {
	auth := &countingAuth{release: make(chan struct{}), entered: make(chan struct{}, 8)}
	h := newHarness(t, func(c *Config) {
		c.Limits.MaxPending, c.Limits.MaxConcurrent, c.Limits.RatePerCaller, c.Limits.RateBurst = 2, 2, 1000, 1000
		c.Authorizer = auth
	})
	org, repo := newID(t), newID(t)
	url := h.url(org, repo) + "/info/refs?service=git-upload-pack"
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.raw(t, "GET", url, nil, nil)
		}()
	}
	for range 2 {
		<-auth.entered
	}
	status, header, body := h.raw(t, "GET", url, nil, nil)
	if status != http.StatusServiceUnavailable || header.Get("Retry-After") == "" || !strings.Contains(body, "already holding 2") {
		t.Fatalf("a request past the bound was answered %d %q", status, body)
	}
	if n := auth.asked.Load(); n != 2 {
		t.Fatalf("the authorizer was asked %d times; the third request must not have cost it a question", n)
	}
	close(auth.release)
	wg.Wait()
	var sawBusy bool
	for _, o := range h.rec.observed() {
		sawBusy = sawBusy || o.Outcome == OutcomeBusy
	}
	if !sawBusy {
		t.Fatal("the refusal was not observed as busy")
	}
}

func TestACallerPastItsRateIsRefusedWithAHintAndOthersAreNot(t *testing.T) {
	auth := &countingAuth{}
	h := newHarness(t, func(c *Config) {
		c.Limits.RatePerCaller, c.Limits.RateBurst = 1, 2
		c.Authorizer = auth
		c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	})
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true})
	url := h.url(org, repo) + "/info/refs?service=git-upload-pack"
	// Each request is from another client address, through the proxy that is the test's own socket: the address bucket never fills,
	// and the caller the authorizer names is the same one every time.
	var last int
	var retry string
	for i := range 3 {
		status, header, _ := h.raw(t, "GET", url, map[string]string{"X-Forwarded-For": "203.0.113." + itoa(10+i)}, nil)
		last, retry = status, header.Get("Retry-After")
		if i < 2 && status != http.StatusOK {
			t.Fatalf("request %d was answered %d", i+1, status)
		}
	}
	if last != http.StatusTooManyRequests || retry == "" {
		t.Fatalf("the third request of a caller was answered %d (Retry-After %q), want 429 and a hint", last, retry)
	}
	var sawLimited bool
	for _, o := range h.rec.observed() {
		sawLimited = sawLimited || o.Outcome == OutcomeLimited
	}
	if !sawLimited {
		t.Fatal("the refusal was not observed as rate_limited")
	}
}

func TestAnAnonymousCallerIsKeyedOnTheSocketPeerAndAForwardedAddressIsReadOnlyFromATrustedProxy(t *testing.T) {
	for _, trusted := range []bool{false, true} {
		auth := &countingAuth{}
		h := newHarness(t, func(c *Config) {
			c.Limits.RatePerCaller, c.Limits.RateBurst = 1, 2
			c.Authorizer = &anonymous{countingAuth: auth}
			if trusted {
				c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}
			}
		})
		org, repo := newID(t), newID(t)
		h.repository(org, repo, "main", policy{public: true})
		url := h.url(org, repo) + "/info/refs?service=git-upload-pack"
		var statuses []int
		for i := range 4 {
			// A client that makes up a new address in a header for each request.
			status, _, _ := h.raw(t, "GET", url, map[string]string{"X-Forwarded-For": "198.51.100." + itoa(i+1)}, nil)
			statuses = append(statuses, status)
		}
		limited := statuses[len(statuses)-1] == http.StatusTooManyRequests
		if limited == trusted {
			t.Errorf("trusted=%v: the statuses were %v; a header from a peer that is not trusted must not give a client a new identity, and one from a trusted proxy must", trusted, statuses)
		}
		auth.mu.Lock()
		first := auth.clients[0]
		auth.mu.Unlock()
		if want := map[bool]string{false: "127.0.0.1", true: "198.51.100.1"}[trusted]; first != want {
			t.Errorf("trusted=%v: the authorizer was told the client is %q, want %q", trusted, first, want)
		}
	}
}

// anonymous answers every question as an anonymous caller who may read.
type anonymous struct{ *countingAuth }

func (a *anonymous) Authorize(ctx context.Context, acc Access) (Decision, error) {
	_, err := a.countingAuth.Authorize(ctx, acc)
	return Decision{Verdict: Allow}, err
}

func TestTheClientAddressIsReadOnlyThroughTrustedProxiesFromTheRightHand(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fd00::/8")}
	for name, tc := range map[string]struct {
		peer, forwarded string
		want            string
	}{
		"no proxy":                     {"192.0.2.9:1234", "", "192.0.2.9"},
		"a header from a stranger":     {"192.0.2.9:1234", "203.0.113.5", "192.0.2.9"},
		"one proxy":                    {"10.1.1.1:80", "203.0.113.5", "203.0.113.5"},
		"a chain through two proxies":  {"10.1.1.1:80", "203.0.113.5, 10.2.2.2", "203.0.113.5"},
		"a client that claims another": {"10.1.1.1:80", "198.51.100.1, 203.0.113.5", "203.0.113.5"},
		"a hop that is not an address": {"10.1.1.1:80", "203.0.113.5, nonsense", "10.1.1.1"},
		"only proxies":                 {"10.1.1.1:80", "10.3.3.3", "10.1.1.1"},
		"an IPv4 address in IPv6 form": {"[::ffff:192.0.2.9]:80", "", "192.0.2.9"},
		"an IPv6 proxy":                {"[fd00::1]:80", "2001:db8::7", "2001:db8::7"},
		"no port":                      {"192.0.2.9", "", "192.0.2.9"},
	} {
		r := httptest.NewRequestWithContext(t.Context(), "GET", "/", nil)
		r.RemoteAddr = tc.peer
		if tc.forwarded != "" {
			r.Header.Set("X-Forwarded-For", tc.forwarded)
		}
		if got := clientAddress(r, trusted).String(); got != tc.want {
			t.Errorf("%s: the client is %s, want %s", name, got, tc.want)
		}
	}
	if got := addressKey(netip.MustParseAddr("2001:db8:1:2:3:4:5:6")); got != "2001:db8:1:2::/64" {
		t.Errorf("an IPv6 client is keyed by %s, want its /64", got)
	}
	if got := addressKey(netip.MustParseAddr("192.0.2.9")); got != "192.0.2.9" {
		t.Errorf("an IPv4 client is keyed by %s", got)
	}
}

func TestTrustedProxiesAreCopiedAndValidatedWhenTheServerIsMade(t *testing.T) {
	proxies := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	h := newHarness(t, func(c *Config) { c.TrustedProxies = proxies })
	proxies[0] = netip.MustParsePrefix("10.0.0.0/8")
	if got := h.srv.trusted[0]; got != netip.MustParsePrefix("127.0.0.0/8") {
		t.Fatalf("the caller changed the server's proxies to %s after construction", got)
	}
	for _, p := range []netip.Prefix{{}, netip.MustParsePrefix("127.0.0.1/8")} {
		_, err := NewServer(Config{Storage: h.storage, Authorizer: h.auth, Clock: machineClock{}, Context: t.Context(), TrustedProxies: []netip.Prefix{p}})
		if err == nil {
			t.Errorf("trusted proxy %q was accepted; want an invalid or unmasked network refused", p)
		}
	}
}

func TestTheHTTPServerIsGivenHeaderLimitsAndNoWholeRequestTimeouts(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Limits.HeaderTimeout = 300 * time.Millisecond })
	srv := &http.Server{Handler: h.srv, ReadTimeout: time.Minute, WriteTimeout: time.Minute, ReadHeaderTimeout: time.Hour}
	h.srv.ConfigureHTTP(srv)
	if srv.ReadHeaderTimeout != 300*time.Millisecond || srv.MaxHeaderBytes != maxHeaderBytes || srv.ReadTimeout != 0 || srv.WriteTimeout != 0 || srv.IdleTimeout == 0 {
		t.Fatalf("the server was set up as %+v", srv)
	}
	ts := httptest.NewUnstartedServer(srv.Handler)
	ts.Config = srv
	ts.Start()
	t.Cleanup(ts.Close)
	hh := &harness{http: ts}
	// A client that sends part of its headers and then stops is cut off, and one that sends headers that are too large is refused.
	conn := dialRaw(t, hh)
	conn.write(t, []byte("GET / HTTP/1.1\r\nHost: x\r\nX-Slow: "))
	started := time.Now()
	if status, err := conn.status(t, 5*time.Second); err == nil && status == http.StatusOK {
		t.Fatal("a request whose headers never finished was answered")
	}
	if took := time.Since(started); took > 3*time.Second {
		t.Fatalf("a client that never finished its headers held a connection for %s", took)
	}
	big := dialRaw(t, hh)
	big.head(t, "GET / HTTP/1.1", map[string]string{"Host": "x", "X-Big": strings.Repeat("a", 2*maxHeaderBytes)})
	if status, err := big.status(t, 5*time.Second); err != nil || status != http.StatusRequestHeaderFieldsTooLarge {
		t.Fatalf("headers over the limit were answered %d %v, want 431", status, err)
	}
}
