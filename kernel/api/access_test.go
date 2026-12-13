package api_test

import (
	"context"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// gate is a test identity part over the made-up fragment the lint's tests use: a sign-in step that succeeds for the assertion
// "good" sent with the ceremony cookie "ok" and sets a session cookie, and a dangerous operation that needs a recent passkey.
type gate struct {
	mu     sync.Mutex
	danger int
}

func (*gate) Name() string { return "gate" }

func (*gate) Contract() contract.Fragment {
	data, err := fs.ReadFile(os.DirFS("."), "contract/testdata/access.yaml")
	if err != nil {
		return contract.Fragment{Name: "gate"}
	}
	return contract.Fragment{Name: "gate", Data: data}
}

type assertionIn struct {
	Assertion string `json:"assertion"`
}

func (g *gate) Register(r *api.Registry) error {
	if err := api.Handle(r, "finishTestSignIn", func(_ context.Context, call *api.Call, in assertionIn) (api.None, error) {
		if cookie, ok := call.Cookie("__Host-test-ceremony"); !ok || cookie != "ok" || in.Assertion != "good" {
			return api.None{}, api.ErrUnauthenticated
		}
		if err := call.SetCookie("__Host-test-other", "x", time.Hour); err == nil {
			return api.None{}, api.ErrUnauthenticated
		}
		return api.None{}, call.SetCookie("__Host-test-session", "s3ss10n", time.Hour)
	}); err != nil {
		return err
	}
	return api.Handle(r, "doTestDanger", func(context.Context, *api.Call, api.None) (api.None, error) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.danger++
		return api.None{}, nil
	})
}

func (g *gate) dangers() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.danger
}

// stepped is a test authenticator whose principals carry the time of their last passkey assertion.
type stepped struct{ at *sync.Map }

func (s stepped) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	id, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	at, known := s.at.Load(id)
	when, isTime := at.(time.Time)
	if !ok || !known || !isTime {
		return api.Principal{}, api.ErrUnauthenticated
	}
	return api.Principal{ID: pid(id), Kind: entry.ActorOperator, Via: entry.ViaSession, AuthTime: when}, nil
}

func gateWorld(t *testing.T, limiter func(w *world) api.RateLimiter) (*world, *gate, *sync.Map) {
	t.Helper()
	g := &gate{}
	at := &sync.Map{}
	w := newWorld(t, options{limiterFor: limiter, tweak: func(_ *world, cfg *api.Config) {
		cfg.Identity = g
		cfg.Authenticator = stepped{at: at}
	}})
	return w, g, at
}

// An operation the contract marks with a step-up runs only for a caller whose last passkey assertion is recent enough: one that
// has none, one older than the mark allows, and one from the future are refused with step_up_required, whatever the handler
// would do, and the handler never runs for them.
func TestAStepUpOperationRunsOnlyForARecentPasskey(t *testing.T) {
	w, g, at := gateWorld(t, nil)
	now := w.clk.Now()
	at.Store("never", time.Time{})
	at.Store("stale", now.Add(-301*time.Second))
	at.Store("future", now.Add(time.Minute))
	at.Store("fresh", now.Add(-299*time.Second))
	for _, who := range []string{"never", "stale", "future"} {
		if got := w.do("DELETE", "/v1/test-access/danger", who, ""); got.status != 401 || got.code(t) != "step_up_required" {
			t.Errorf("%s: %d %s", who, got.status, got.body)
		}
	}
	if g.dangers() != 0 {
		t.Fatalf("the handler ran %d times for callers without a recent passkey", g.dangers())
	}
	if got := w.do("DELETE", "/v1/test-access/danger", "fresh", ""); got.status != 204 || g.dangers() != 1 {
		t.Errorf("a recent passkey: %d %s, ran %d", got.status, got.body, g.dangers())
	}
	w.clk.Advance(2 * time.Second)
	if got := w.do("DELETE", "/v1/test-access/danger", "fresh", ""); got.status != 401 || got.code(t) != "step_up_required" {
		t.Errorf("the same passkey once it is too old: %d %s", got.status, got.body)
	}
}

func signIn(w *world, cookie, assertion string) reply {
	w.t.Helper()
	headers := []string{}
	if cookie != "" {
		headers = append(headers, "Cookie", cookie)
	}
	return w.do("POST", "/v1/test-access/sign-in", "", `{"assertion":"`+assertion+`"}`, headers...)
}

// A step of a ceremony reads only the cookie it declares, sent once, and sets only the cookie it declares, with the attributes
// the server chooses: secure, out of reach of scripts, same site only, the whole path and no domain.
func TestACeremonyReadsAndSetsOnlyItsDeclaredCookiesWithTheServersAttributes(t *testing.T) {
	w, _, _ := gateWorld(t, nil)
	got := signIn(w, "__Host-test-ceremony=ok", "good")
	if got.status != 204 {
		t.Fatalf("the ceremony: %d %s", got.status, got.body)
	}
	set := got.header.Values("Set-Cookie")
	want := "__Host-test-session=s3ss10n; Path=/; Max-Age=3600; Secure; HttpOnly; SameSite=Strict"
	if len(set) != 1 || set[0] != want {
		t.Errorf("Set-Cookie: %q", set)
	}
	for name, cookie := range map[string]string{
		"no cookie":              "",
		"another cookie":         "__Host-test-other=ok",
		"the cookie sent twice":  "__Host-test-ceremony=ok; __Host-test-ceremony=ok",
		"a cookie of no value":   "__Host-test-ceremony=",
		"a cookie that is wrong": "__Host-test-ceremony=no",
	} {
		if got := signIn(w, cookie, "good"); got.status != 401 || got.code(t) != "unauthenticated" || len(got.header.Values("Set-Cookie")) != 0 {
			t.Errorf("%s: %d %s %q", name, got.status, got.body, got.header.Values("Set-Cookie"))
		}
	}
}

// A step of a ceremony that fails is a credential refused: it is counted against the address, and an address that has had too
// many refused is not served, the good ceremony included, until its limit recovers.
func TestACeremonyThatFailsIsCountedAsARefusedCredential(t *testing.T) {
	w, _, _ := gateWorld(t, func(w *world) api.RateLimiter {
		b := api.DefaultBuckets()
		b.AuthFailureAddress = api.Bucket{PerSecond: 1, Burst: 3}
		return api.NewTokenBucket(w.clk, b)
	})
	for i := range 3 {
		if got := signIn(w, "__Host-test-ceremony=ok", "bad"); got.status != 401 {
			t.Fatalf("failure %d: %d %s", i, got.status, got.body)
		}
	}
	if got := signIn(w, "__Host-test-ceremony=ok", "good"); got.status != 429 || got.code(t) != "rate_limited" {
		t.Errorf("a good ceremony from an address that has had too many refused: %d %s", got.status, got.body)
	}
	w.clk.Advance(2 * time.Second)
	if got := signIn(w, "__Host-test-ceremony=ok", "good"); got.status != 204 {
		t.Errorf("once the limit recovered: %d %s", got.status, got.body)
	}
}

// A server without an identity part does not take its fragment: the ceremony and the cookies are refused at the merge, so no
// module can declare a route that changes something without authentication.
func TestAModuleCannotBringACeremony(t *testing.T) {
	g := &gate{}
	w := newWorld(t, options{})
	cfg := api.Config{Modules: []api.Module{g}, Clock: w.clk, Recorder: w.rec, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), CursorKeys: [][]byte{[]byte(strings.Repeat("k", 32))}, Platform: api.CellPlatform(w.cell)}
	if _, err := api.NewServer(t.Context(), cfg); err == nil {
		t.Fatal("a module's ceremony was served")
	}
	cfg.Modules, cfg.Identity = nil, g
	if _, err := api.NewServer(t.Context(), cfg); err != nil {
		t.Fatalf("the identity part's ceremony was refused: %v", err)
	}
}
