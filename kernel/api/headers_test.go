package api_test

import (
	"strconv"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// fixedHeaders is what the contract promises on every answer; a test that reads it from the document would pass if the core
// declared nothing.
var fixedHeaders = map[string]string{
	"X-Content-Type-Options":    "nosniff",
	"Cache-Control":             "no-store",
	"X-Frame-Options":           "DENY",
	"Content-Security-Policy":   "default-src 'none'; frame-ancestors 'none'",
	"Referrer-Policy":           "no-referrer",
	"Strict-Transport-Security": "max-age=31536000; includeSubDomains",
}

func TestTheCoreDeclaresTheFixedHeadersOfEveryAnswer(t *testing.T) {
	doc, err := contract.Parse(api.CoreContract().Data)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, h := range doc.ResponseHeaders() {
		got[h.Name] = h.Value
	}
	for name, want := range fixedHeaders {
		if got[name] != want {
			t.Errorf("the core declares %s as %q, want %q", name, got[name], want)
		}
	}
	if len(got) != len(fixedHeaders) {
		t.Errorf("the core declares %d headers, this test knows %d: %v", len(got), len(fixedHeaders), got)
	}
}

func TestEveryAnswerCarriesTheFixedHeaders(t *testing.T) {
	w := newWorld(t, options{})
	cases := []struct {
		name, method, path, who, body string
		status                        int
	}{
		{"an answer", "GET", whoamiPath, "alice", "", 200},
		{"a creation", "POST", thingsPath, "alice", `{"name":"x"}`, 201},
		{"no credential", "GET", whoamiPath, "", "", 401},
		{"no such route", "GET", "/v1/nothing", "alice", "", 404},
		{"a refused body", "POST", thingsPath, "alice", `{"nope":1}`, 400},
		{"the health of the server", "GET", "/v1/health", "", "", 200},
	}
	for _, c := range cases {
		got := w.do(c.method, c.path, c.who, c.body)
		if got.status != c.status {
			t.Errorf("%s: status %d, want %d", c.name, got.status, c.status)
		}
		for name, want := range fixedHeaders {
			if name == "Cache-Control" && got.header.Get("ETag") != "" {
				want = versionedCacheControl
			}
			if v := got.header.Get(name); v != want {
				t.Errorf("%s: %s is %q, want %q", c.name, name, v, want)
			}
		}
	}
}

// versionedCacheControl is the Cache-Control of an answer that names a version: a proxy that transformed it would weaken
// the tag.
const versionedCacheControl = "no-store, no-transform"

func TestAnAnswerWithAnETagAsksNotToBeTransformed(t *testing.T) {
	w := newWorld(t, options{})
	read := w.do("GET", whoamiPath, "alice", "")
	tag := read.header.Get("ETag")
	if v := read.header.Get("Cache-Control"); tag == "" || v != versionedCacheControl {
		t.Errorf("a read: ETag %q, Cache-Control %q", tag, v)
	}
	if v := w.do("GET", whoamiPath, "alice", "", "If-None-Match", tag).header.Get("Cache-Control"); v != versionedCacheControl {
		t.Errorf("not modified: Cache-Control %q", v)
	}
}

func TestAStreamCarriesTheFixedHeaders(t *testing.T) {
	w := newWorld(t, options{})
	st, refused := w.openStream(watchPath, "alice")
	if refused != nil {
		t.Fatalf("the stream was refused: %d", refused.status)
	}
	for name, want := range fixedHeaders {
		if v := st.res.Header.Get(name); v != want {
			t.Errorf("the stream: %s is %q, want %q", name, v, want)
		}
	}
}

func TestALimitedRouteTellsTheCallerWhereItStandsAndARefusalSaysWhenToReturn(t *testing.T) {
	w := newWorld(t, options{limiterFor: func(w *world) api.RateLimiter {
		return api.NewTokenBucket(w.clk, api.BucketConfig{Caller: api.Bucket{PerSecond: 1, Burst: 3}, MaxKeys: 100})
	}})
	var remaining []string
	for range 3 {
		got := w.do("GET", whoamiPath, "alice", "")
		if got.status != 200 || got.header.Get("RateLimit-Limit") != "3" {
			t.Fatalf("status %d, RateLimit-Limit %q", got.status, got.header.Get("RateLimit-Limit"))
		}
		remaining = append(remaining, got.header.Get("RateLimit-Remaining"))
		if _, err := strconv.Atoi(got.header.Get("RateLimit-Reset")); err != nil {
			t.Errorf("RateLimit-Reset %q is not a whole number of seconds", got.header.Get("RateLimit-Reset"))
		}
	}
	if remaining[0] != "2" || remaining[1] != "1" || remaining[2] != "0" {
		t.Errorf("RateLimit-Remaining went %v, want 2, 1, 0", remaining)
	}
	checkRefusal(t, w)
}

func checkRefusal(t *testing.T, w *world) {
	t.Helper()
	refused := w.do("GET", whoamiPath, "alice", "")
	if refused.status != 429 || refused.header.Get("RateLimit-Remaining") != "0" || refused.header.Get("RateLimit-Limit") != "3" {
		t.Errorf("a refusal: %d remaining %q limit %q", refused.status, refused.header.Get("RateLimit-Remaining"), refused.header.Get("RateLimit-Limit"))
	}
	if after, err := strconv.Atoi(refused.header.Get("Retry-After")); err != nil || after < 1 {
		t.Errorf("a refusal must say when to return: Retry-After %q", refused.header.Get("Retry-After"))
	}
	if refused.header.Get("RateLimit-Reset") == "" {
		t.Error("a refusal carries no RateLimit-Reset")
	}
	// A second of the clock earns one request back, and the answer says so.
	w.clk.Advance(time.Second)
	again := w.do("GET", whoamiPath, "alice", "")
	if again.status != 200 || again.header.Get("RateLimit-Remaining") != "0" {
		t.Errorf("after a second: %d remaining %q", again.status, again.header.Get("RateLimit-Remaining"))
	}
}

func TestARouteBehindNoLimitSendsNoRateHeaders(t *testing.T) {
	w := newWorld(t, options{limiterFor: func(w *world) api.RateLimiter { return api.NewTokenBucket(w.clk, api.BucketConfig{}) }})
	got := w.do("GET", whoamiPath, "alice", "")
	for _, name := range []string{"RateLimit-Limit", "RateLimit-Remaining", "RateLimit-Reset"} {
		if v := got.header.Get(name); v != "" {
			t.Errorf("%s is %q on a route with no limit", name, v)
		}
	}
}

func TestTheContractDeclaresTheRateLimitHeadersOfARefusal(t *testing.T) {
	var doc struct {
		Components struct {
			Responses map[string]struct {
				Headers map[string]any `yaml:"headers"`
			} `yaml:"responses"`
			Headers map[string]any `yaml:"headers"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(api.CoreContract().Data, &doc); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Retry-After", "RateLimit-Limit", "RateLimit-Remaining", "RateLimit-Reset"} {
		if _, ok := doc.Components.Responses["RateLimited"].Headers[name]; !ok {
			t.Errorf("the RateLimited response does not declare %s", name)
		}
		if _, ok := doc.Components.Headers[name]; !ok {
			t.Errorf("components.headers does not define %s", name)
		}
	}
}
