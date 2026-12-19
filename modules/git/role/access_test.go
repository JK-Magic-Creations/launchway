package role

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"
)

// answer is what a caller sees of a request: the status, the challenge and the body.
type answer struct {
	status    int
	challenge string
	body      string
}

func (h *harness) answerTo(t *testing.T, user, url string) answer {
	t.Helper()
	header := map[string]string{}
	if user != "" {
		header["Authorization"] = "Basic " + basic(user)
	}
	if _, set := header["X-Forwarded-Proto"]; !set {
		header["X-Forwarded-Proto"] = "https" // a request through the ingress, which ends TLS
	}
	status, h2, body := h.raw(t, "GET", url, header, nil)
	return answer{status, h2.Get("WWW-Authenticate"), body}
}

func basic(user string) string {
	return base64.StdEncoding.EncodeToString([]byte(user + ":" + user))
}

func TestAnAnonymousCallerIsAnsweredAlikeForAPrivateRepositoryAndAMissingOne(t *testing.T) {
	h := newHarness(t, trustLoopback)
	org, private, missing := newID(t), newID(t), newID(t)
	h.repository(org, private, "main", policy{readers: people("bob")})
	for _, service := range []string{"git-upload-pack", "git-receive-pack"} {
		a := h.answerTo(t, "", h.url(org, private)+"/info/refs?service="+service)
		b := h.answerTo(t, "", h.url(org, missing)+"/info/refs?service="+service)
		if a != b {
			t.Fatalf("%s: a private repository is answered %+v and a missing one %+v", service, a, b)
		}
		if a.status != http.StatusUnauthorized || !strings.HasPrefix(a.challenge, "Basic ") {
			t.Fatalf("%s: an anonymous caller was answered %d with challenge %q, want a request to sign in", service, a.status, a.challenge)
		}
	}
	// Nothing in the answer names the repository, its Organization or its state.
	a := h.answerTo(t, "", h.url(org, private)+"/info/refs?service=git-upload-pack")
	for _, leak := range []string{private.String(), org.String(), "private", "missing", "exist"} {
		if strings.Contains(strings.ToLower(a.body), strings.ToLower(leak)) {
			t.Fatalf("the answer %q names %q", a.body, leak)
		}
	}
}

func TestAnAnonymousWriteToAPublicRepositoryIsAskedToSignInLikeAnyOtherRefusal(t *testing.T) {
	h := newHarness(t)
	org, public, missing := newID(t), newID(t), newID(t)
	h.repository(org, public, "main", policy{public: true})
	a := h.answerTo(t, "", h.url(org, public)+"/info/refs?service=git-receive-pack")
	b := h.answerTo(t, "", h.url(org, missing)+"/info/refs?service=git-receive-pack")
	if a != b || a.status != http.StatusUnauthorized {
		t.Fatalf("a push to a public repository is answered %+v and to a missing one %+v", a, b)
	}
	if got := h.answerTo(t, "", h.url(org, public)+"/info/refs?service=git-upload-pack"); got.status != 200 {
		t.Fatalf("an anonymous read of a public repository is answered %d", got.status)
	}
}

func TestASignedInCallerIsAnsweredAlikeForARepositoryTheyMayNotReadAndAMissingOne(t *testing.T) {
	h := newHarness(t)
	org, private, missing := newID(t), newID(t), newID(t)
	h.repository(org, private, "main", policy{readers: people("bob")})
	a := h.answerTo(t, "mallory", h.url(org, private)+"/info/refs?service=git-upload-pack")
	b := h.answerTo(t, "mallory", h.url(org, missing)+"/info/refs?service=git-upload-pack")
	if a != b || a.status != http.StatusNotFound || a.challenge != "" {
		t.Fatalf("a caller with no access is answered %+v for a private repository and %+v for a missing one", a, b)
	}
}

func TestAReaderWhoPushesIsToldTheyMayReadButNotWrite(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice"), readers: people("bob")})
	bob := h.client("bob")
	work := bob.workdir(h.url(org, repo))
	bob.commit(work, "a", "a", "a")
	out, err := bob.run(work, "push", "origin", "main")
	if err == nil || !strings.Contains(out, "403") {
		t.Fatalf("a read-only caller pushed: %v\n%s", err, out)
	}
	if n := len(h.rec.received()); n != 0 {
		t.Fatalf("a refused push was reported %d times", n)
	}
	if refs := h.client("alice").must(t.TempDir(), "ls-remote", h.url(org, repo)); strings.TrimSpace(refs) != "" {
		t.Fatalf("a refused push left refs:\n%s", refs)
	}
	status, _, body := h.raw(t, "GET", h.url(org, repo)+"/info/refs?service=git-receive-pack", map[string]string{"Authorization": "Basic " + basic("bob")}, nil)
	if status != http.StatusForbidden || !strings.Contains(body, "read this repository but not push") {
		t.Fatalf("the answer to a reader who pushes is %d %q, want a 403 that says what they may do", status, body)
	}
}

func TestCloningAMissingRepositoryIsRefusedExactlyAsADeniedOneIs(t *testing.T) {
	h := newHarness(t)
	org, private, missing := newID(t), newID(t), newID(t)
	h.repository(org, private, "main", policy{})
	anon := h.client("")
	a, errA := anon.run(t.TempDir(), "clone", h.url(org, private), "x")
	b, errB := anon.run(t.TempDir(), "clone", h.url(org, missing), "x")
	if errA == nil || errB == nil {
		t.Fatal("an anonymous clone of a private or missing repository succeeded")
	}
	norm := func(s string, id string) string { return strings.ReplaceAll(s, id, "ID") }
	na, nb := norm(strings.ReplaceAll(a, private.String(), "ID"), org.String()), norm(strings.ReplaceAll(b, missing.String(), "ID"), org.String())
	if strings.ReplaceAll(na, h.http.URL, "URL") != strings.ReplaceAll(nb, h.http.URL, "URL") {
		t.Fatalf("what git printed differs:\n%s\n--- and ---\n%s", a, b)
	}
}

// An Authorizer that says the caller is over its own limit is answered 429 with Retry-After (rounded up to a whole second), where one
// that fails is answered 503 without a word of why; neither runs Git.
func TestAnAuthorizerThatSaysTheCallerIsOverItsLimitIsAnswered429WithRetryAfter(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true})
	h.auth.err = fmt.Errorf("the door: %w", RateLimited{RetryAfter: 1500 * time.Millisecond})
	status, header, body := h.raw(t, "GET", h.url(org, repo)+"/info/refs?service=git-upload-pack", nil, nil)
	if status != http.StatusTooManyRequests || header.Get("Retry-After") != "2" || !strings.Contains(body, "Slow down") {
		t.Fatalf("a caller over its limit was answered %d %q %q", status, header.Get("Retry-After"), body)
	}
	for _, p := range h.runner.processes() {
		if len(p.Args) > 0 && strings.Contains(strings.Join(p.Args, " "), "upload-pack") {
			t.Fatal("git was run for a caller over its limit")
		}
	}
}

func TestAnAuthorizerThatFailsOrAnswersNothingRefusesWithoutSayingWhy(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true})
	h.auth.err = errors.New("the control plane is unreachable: secret detail")
	status, _, body := h.raw(t, "GET", h.url(org, repo)+"/info/refs?service=git-upload-pack", nil, nil)
	if status != http.StatusServiceUnavailable || strings.Contains(body, "secret") || strings.Contains(body, "control plane") {
		t.Fatalf("a failed authorizer was answered %d %q", status, body)
	}
	for _, p := range h.runner.processes() {
		if len(p.Args) > 0 && strings.Contains(strings.Join(p.Args, " "), "upload-pack") {
			t.Fatal("git was run for a request that could not be authorized")
		}
	}
	h.auth.err = nil
	h2 := newHarness(t, func(c *Config) { c.Authorizer = verdictOnly(0) })
	status, _, _ = h2.raw(t, "GET", h2.url(org, repo)+"/info/refs?service=git-upload-pack", nil, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("the zero verdict was answered %d, want a refusal like any other", status)
	}
}

type verdictOnly Verdict

func (v verdictOnly) Authorize(context.Context, Access) (Decision, error) {
	return Decision{Verdict: Verdict(v)}, nil
}

func TestTheAuthorizerIsAskedWhatTheRequestDoesAndNotMoreThanOnce(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true, writers: people("alice")})
	h.raw(t, "GET", h.url(org, repo)+"/info/refs?service=git-upload-pack", nil, nil)
	h.raw(t, "GET", h.url(org, repo)+"/info/refs?service=git-receive-pack", map[string]string{"Authorization": "Basic " + basic("alice")}, nil)
	h.auth.mu.Lock()
	defer h.auth.mu.Unlock()
	if len(h.auth.asked) != 2 {
		t.Fatalf("the authorizer was asked %d times for 2 requests", len(h.auth.asked))
	}
	if a := h.auth.asked[0]; a.Operation != Read || a.Organization != org || a.Repository != repo || a.Secure {
		t.Fatalf("the first request was put as %+v", a)
	}
	if a := h.auth.asked[1]; a.Operation != Write {
		t.Fatalf("a push's advertisement was put as %v, want write", a.Operation)
	}
}

// trustLoopback trusts the proxy the test's own connection comes from.
func trustLoopback(c *Config) {
	n, err := forwarded.New([]netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")})
	if err != nil {
		panic(err)
	}
	c.Network = n
}

// Basic is asked for on a secure request and never on a plain one: TLS ended by a trusted proxy counts as secure when the proxy says
// so, a client that writes the header itself does not, and the Authorizer is told which it was.
func TestBasicIsAskedForOnlyOnASecureRequest(t *testing.T) {
	org, repo := newID(t), newID(t)
	for name, tc := range map[string]struct {
		tune   func(*Config)
		proto  string
		secure bool
	}{
		"a trusted proxy that ended TLS":      {trustLoopback, "https", true},
		"a trusted proxy that did not":        {trustLoopback, "http", false},
		"a trusted proxy that said nothing":   {trustLoopback, "-", false},
		"a client that wrote the header":      {func(*Config) {}, "https", false},
		"the nearest proxy says http":         {trustLoopback, "https, http", false},
		"the nearest proxy says https":        {trustLoopback, "http, https", true},
		"the value in other case and spacing": {trustLoopback, " HTTPS ", true},
	} {
		h := newHarness(t, tc.tune)
		h.repository(org, repo, "main", policy{readers: people("bob")})
		header := map[string]string{"X-Forwarded-Proto": tc.proto}
		if tc.proto == "-" {
			delete(header, "X-Forwarded-Proto")
		}
		status, h2, _ := h.raw(t, "GET", h.url(org, repo)+"/info/refs?service=git-upload-pack", header, nil)
		challenge := h2.Get("WWW-Authenticate") != ""
		if status != http.StatusUnauthorized || challenge != tc.secure {
			t.Errorf("%s: %d, challenge %v, want 401 and challenge %v", name, status, challenge, tc.secure)
		}
		h.auth.mu.Lock()
		asked := h.auth.asked
		h.auth.mu.Unlock()
		if len(asked) == 0 || asked[len(asked)-1].Secure != tc.secure {
			t.Errorf("%s: the Authorizer was told %+v, want secure %v", name, asked, tc.secure)
		}
	}
}
