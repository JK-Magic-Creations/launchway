package client_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// seen is a request the test server received, with what the verifier needs.
type seen struct {
	method, path, rawQuery, auth, proof, body, idem, start string
}

// fakeServer answers the Station's operations, and records each request it gets.
type fakeServer struct {
	mu       sync.Mutex
	requests []seen
	answer   func(w http.ResponseWriter, r *http.Request)
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.requests = append(f.requests, seen{
		method: r.Method, path: r.URL.EscapedPath(), rawQuery: r.URL.RawQuery, auth: r.Header.Get("Authorization"),
		proof: r.Header.Get("Station-Key-Proof"), body: string(raw), idem: r.Header.Get("Idempotency-Key"),
		start: r.Header.Get(client.StartHeader),
	})
	f.mu.Unlock()
	if f.answer != nil {
		f.answer(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// reply writes the text of an answer; a write that fails fails the test.
func reply(t *testing.T, w http.ResponseWriter, text string) {
	t.Helper()
	if _, err := io.WriteString(w, text); err != nil {
		t.Error(err)
	}
}

func (f *fakeServer) last(t *testing.T) seen {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		t.Fatal("the server got no request")
	}
	return f.requests[len(f.requests)-1]
}

// station is a Station the tests sign for: its key, its identity and a client of the test server.
type station struct {
	key     ed25519.PrivateKey
	org     uuid.UUID
	id      uuid.UUID
	clk     *clock.Fake
	client  *client.Client
	server  *httptest.Server
	handler *fakeServer
}

func newStation(t *testing.T, answer func(w http.ResponseWriter, r *http.Request)) *station {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	h := &fakeServer{answer: answer}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	s := &station{key: key, org: uuid.New(), id: uuid.New(), clk: clk, server: srv, handler: h}
	c, err := client.New(client.Config{
		Server: srv.URL, Organization: "acme", Clock: clk, Key: key, OrganizationID: s.org, Station: s.id, KeyVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	s.client = c
	return s
}

// verify checks a request the server got as the server does: the signature under the Station's key, the audience of the request,
// the body and the key of the request.
func (s *station) verify(t *testing.T, got seen) stationkey.Claims {
	t.Helper()
	token, ok := strings.CutPrefix(got.auth, "Station ")
	if !ok {
		t.Fatalf("the Authorization header is %q, not a Station's", got.auth)
	}
	pub := pubOf(s.key)
	aud, err := stationkey.Audience(got.method, got.path, got.rawQuery)
	if err != nil {
		t.Fatal(err)
	}
	c, err := stationkey.Verify(token, pub, aud, s.clk.Now(), stationkey.Limits{MaxLife: time.Minute, MaxSkew: 2 * time.Minute})
	if err != nil {
		t.Fatalf("the server refuses the signature of %s %s?%s: %v", got.method, got.path, got.rawQuery, err)
	}
	if !c.BindsBody([]byte(got.body)) || !c.BindsKey(got.idem) {
		t.Fatalf("the assertion does not bind the body %q and key %q it was sent with", got.body, got.idem)
	}
	return c
}

// TestTheSignedRequestOfEachOperationIsTheOneTheServerVerifies makes each call and checks the request the server got under the
// verifier of the server.
func TestTheSignedRequestOfEachOperationIsTheOneTheServerVerifies(t *testing.T) {
	item := uuid.New()
	s := newStation(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet:
			reply(t, w, "event: claimed\ndata: {\"items\":[]}\n\n")
		case strings.HasSuffix(r.URL.Path, "/lease"):
			reply(t, w, `{"lease_expires_at":"2026-12-15T09:01:30Z"}`)
		case strings.HasSuffix(r.URL.Path, "/result"):
			reply(t, w, `{"replayed":false}`)
		case strings.HasSuffix(r.URL.Path, "/station-key"):
			reply(t, w, `{"key_version":2}`)
		case strings.HasSuffix(r.URL.Path, "/join"):
			reply(t, w, `{"station":"`+s0().String()+`","organization":"`+s0().String()+`","pool":"`+s0().String()+`","key_version":1,"labels":[]}`)
		}
	})
	ctx := t.Context()
	if _, err := s.client.Claim(ctx, 2, 0); err != nil {
		t.Fatal(err)
	}
	s.verify(t, s.handler.last(t))
	if _, err := s.client.Renew(ctx, item, 3); err != nil {
		t.Fatal(err)
	}
	s.verify(t, s.handler.last(t))
	if _, err := s.client.Finish(ctx, item, 3, "succeeded", "ok"); err != nil {
		t.Fatal(err)
	}
	s.verify(t, s.handler.last(t))
	if err := s.client.Release(ctx, item, 3); err != nil {
		t.Fatal(err)
	}
	s.verify(t, s.handler.last(t))
	next := newKey(t)
	if _, err := s.client.RotateKey(ctx, next); err != nil {
		t.Fatal(err)
	}
	got := s.handler.last(t)
	c := s.verify(t, got)
	if c.NewKey != stationkey.EncodeKey(pubOf(next)) {
		t.Errorf("the rotation's token names %q, not the new key", c.NewKey)
	}
	if !stationkey.VerifyRotateProof(pubOf(next), got.auth[len("Station "):], got.proof) {
		t.Error("the new key's proof does not verify over the token")
	}
	if _, err := s.client.Join(ctx, "lwj_test-only-code", newKey(t)); err != nil {
		t.Fatal(err)
	}
	if join := s.handler.last(t); join.auth != "" {
		t.Errorf("the join is sent with a credential %q; the ceremony takes none", join.auth)
	}
}

// s0 is a fixed id for the answers the tests give.
func s0() uuid.UUID { return uuid.Must(uuid.Parse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a70")) }

// pubOf is the public half of a key the test made.
func pubOf(key ed25519.PrivateKey) ed25519.PublicKey {
	return ed25519.PublicKey(key[ed25519.SeedSize:])
}

func newKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// TestAChangedBodyQueryOrKeyIsRefusedByTheVerifier takes a signed request and changes what it binds: the body, the query and the
// Idempotency-Key. The verifier refuses each.
func TestAChangedBodyQueryOrKeyIsRefusedByTheVerifier(t *testing.T) {
	s := newStation(t, func(w http.ResponseWriter, _ *http.Request) {
		reply(t, w, "event: empty\ndata: {}\n\n")
	})
	if _, err := s.client.Claim(t.Context(), 1, 0); err != nil {
		t.Fatal(err)
	}
	got := s.handler.last(t)
	pub := pubOf(s.key)
	aud, err := stationkey.Audience(got.method, got.path, "limit=9&wait=0")
	if err != nil {
		t.Fatal(err)
	}
	if _, verr := stationkey.Verify(strings.TrimPrefix(got.auth, "Station "), pub, aud, s.clk.Now(), stationkey.Limits{MaxLife: time.Minute, MaxSkew: 2 * time.Minute}); !errors.Is(verr, stationkey.ErrAudience) {
		t.Errorf("a changed query: %v, want the audience refused", verr)
	}
	c, _, _, err := stationkey.Peek(strings.TrimPrefix(got.auth, "Station "))
	if err != nil {
		t.Fatal(err)
	}
	if c.BindsBody([]byte(`{"changed":true}`)) {
		t.Error("the assertion binds a body that was not sent")
	}
	if c.BindsKey("retry-aaaa-0001") {
		t.Error("the assertion binds an Idempotency-Key that was not sent")
	}
}

// TestAClaimReadsItsItemsAndAnEmptyAnswer reads the two events a claim can end with.
func TestAClaimReadsItsItemsAndAnEmptyAnswer(t *testing.T) {
	item := uuid.New()
	s := newStation(t, func(w http.ResponseWriter, _ *http.Request) {
		reply(t, w, "event: claimed\ndata: {\"items\":[{\"item\":\""+item.String()+"\",\"kind\":\"test.step\",\"subject\":\""+s0().String()+"\",\"fence\":4,\"attempt\":1,\"lease_expires_at\":\"2026-12-15T09:01:30Z\"}]}\n\n")
	})
	items, err := s.client.Claim(t.Context(), 1, 0)
	if err != nil || len(items) != 1 || items[0].Item != item || items[0].Fence != 4 {
		t.Fatalf("claimed %v, %v", items, err)
	}
	s = newStation(t, func(w http.ResponseWriter, _ *http.Request) {
		reply(t, w, ": heartbeat\n\nevent: empty\ndata: {}\n\nevent: close\ndata: {\"reason\":\"completed\"}\n\n")
	})
	items, err = s.client.Claim(t.Context(), 1, 0)
	if err != nil || len(items) != 0 {
		t.Fatalf("an empty claim: %v, %v", items, err)
	}
}

// TestAClaimStreamThatEndsWithNoAnswerIsAFailureToReach refuses a stream that closes with no claim and no revocation.
func TestAClaimStreamThatEndsWithNoAnswerIsAFailureToReach(t *testing.T) {
	s := newStation(t, func(w http.ResponseWriter, _ *http.Request) {
		reply(t, w, "event: close\ndata: {\"reason\":\"shutdown\"}\n\n")
	})
	_, err := s.client.Claim(t.Context(), 1, 0)
	if !errors.Is(err, client.ErrStreamEnded) || !client.IsNetwork(err) {
		t.Fatalf("a stream that ended for a shutdown: %v", err)
	}
}

// TestARevokedStreamIsARefusal reads the close that a stream gives when the Station's credential is no longer accepted.
func TestARevokedStreamIsARefusal(t *testing.T) {
	s := newStation(t, func(w http.ResponseWriter, _ *http.Request) {
		reply(t, w, "event: close\ndata: {\"reason\":\"identity_revoked\"}\n\n")
	})
	if _, err := s.client.Claim(t.Context(), 1, 0); !errors.Is(err, client.ErrRefused) || client.IsNetwork(err) {
		t.Fatalf("a revoked stream: %v, want a refusal", err)
	}
}

// TestTheAnswersOfTheServerAreTypedErrors maps each status and code to its sentinel.
func TestTheAnswersOfTheServerAreTypedErrors(t *testing.T) {
	cases := []struct {
		status int
		code   string
		want   error
	}{
		{http.StatusUnauthorized, "unauthenticated", client.ErrRefused},
		{http.StatusUnauthorized, "clock_skew", client.ErrClock},
		{http.StatusConflict, "conflict", client.ErrConflict},
		{http.StatusNotFound, "not_found", client.ErrNotFound},
		{http.StatusTooManyRequests, "rate_limited", client.ErrRateLimited},
		{http.StatusServiceUnavailable, "unavailable", client.ErrUnavailable},
		{http.StatusForbidden, "organization_suspended", client.ErrSuspended},
		{http.StatusUnprocessableEntity, "unprocessable", client.ErrRejected},
	}
	for _, c := range cases {
		s := newStation(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(c.status)
			reply(t, w, problem(c.status, c.code))
		})
		_, err := s.client.Renew(t.Context(), uuid.New(), 1)
		if !errors.Is(err, c.want) || client.IsNetwork(err) {
			t.Errorf("status %d %s: %v, want %v", c.status, c.code, err, c.want)
		}
		var answer *client.Error
		if !errors.As(err, &answer) || answer.Status != c.status || answer.Code != c.code {
			t.Errorf("status %d: the answer is %+v", c.status, answer)
		}
	}
}

// problem is a problem document as the server writes it.
func problem(status int, code string) string {
	return fmt.Sprintf(`{"type":"urn:launchway:problem:%s","title":"t","status":%d,"code":%q}`, code, status, code)
}

// An answer is the server's only when its body is one of the server's problems, under the status it names and, for the statuses that end work,
// with a code that means it. Whatever else answers stands between the two: the server was not reached, and the call can be made again.
func TestAnAnswerThatIsNotTheServersIsOneThatDidNotReachIt(t *testing.T) {
	const page = "<html><body>no server is available to handle this request</body></html>"
	bodies := map[string]func(status int) string{
		"no body":                 func(int) string { return "" },
		"a page":                  func(int) string { return page },
		"another program's":       func(s int) string { return fmt.Sprintf(`{"error":"nope","status":%d}`, s) },
		"a code without a type":   func(s int) string { return fmt.Sprintf(`{"code":"conflict","status":%d}`, s) },
		"a problem of another":    func(s int) string { return fmt.Sprintf(`{"type":"about:blank","status":%d,"code":"conflict"}`, s) },
		"the status of another":   func(int) string { return problem(http.StatusTeapot, "conflict") },
		"a code nothing ends for": func(s int) string { return problem(s, "something_new") },
	}
	for _, status := range []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict} {
		for name, body := range bodies {
			s := newStation(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(status)
				reply(t, w, body(status))
			})
			_, rerr := s.client.Renew(t.Context(), uuid.New(), 1)
			_, ferr := s.client.Finish(t.Context(), uuid.New(), 1, "succeeded", "ok")
			_, merr := s.client.Module(t.Context(), http.MethodPut, "/flight-work/x/step-result", []byte("{}"))
			_, cerr := s.client.Claim(t.Context(), 1, 0)
			for call, err := range map[string]error{"renew": rerr, "finish": ferr, "module": merr, "claim": cerr} {
				if !client.IsNetwork(err) || !client.MayTryAgain(err) || errors.Is(err, client.ErrRefused) || errors.Is(err, client.ErrConflict) || errors.Is(err, client.ErrNotFound) {
					t.Errorf("%s answered %d with %s: %v, want a server that was not reached", call, status, name, err)
				}
			}
		}
	}
}

// What may be tried again is what another try can change.
func TestWhatMayBeTriedAgain(t *testing.T) {
	for err, want := range map[error]bool{
		&client.Error{Status: 503, Code: "unavailable"}:     true,
		&client.Error{Status: 429, Code: "rate_limited"}:    true,
		&client.Error{Status: 401, Code: "clock_skew"}:      true,
		&client.Unreached{Status: 502}:                      true,
		errors.New("reset"):                                 true,
		&client.Error{Status: 401, Code: "unauthenticated"}: false,
		&client.Error{Status: 404, Code: "not_found"}:       false,
		&client.Error{Status: 409, Code: "conflict"}:        false,
		&client.Error{Status: 422, Code: "unprocessable"}:   false,
	} {
		if got := client.MayTryAgain(err); got != want {
			t.Errorf("%v: %v, want %v", err, got, want)
		}
	}
}

// The codes that end work, and the type of a problem, are the server's own.
func TestTheFinalCodesAreInTheCatalogue(t *testing.T) {
	data, err := os.ReadFile("../../kernel/api/core.yaml")
	if err != nil {
		t.Fatal(err)
	}
	statuses := map[string]string{}
	for _, m := range regexp.MustCompile(`(?m)^  ([a-z_]+):\n    status: (\d+)$`).FindAllStringSubmatch(string(data), -1) {
		statuses[m[1]] = m[2]
	}
	for status, codes := range client.FinalCodes() {
		for _, code := range codes {
			if statuses[code] != strconv.Itoa(status) {
				t.Errorf("the server answers %s with %q, want %d", code, statuses[code], status)
			}
		}
	}
}

// A claim names the run of the program, and the word about earlier runs names it too, with whether it is over itself.
func TestTheRunOfTheProgramIsNamed(t *testing.T) {
	s := newStation(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			reply(t, w, "event: empty\ndata: {}\n\n")
			return
		}
		reply(t, w, `{"items":0}`)
	})
	start := uuid.New()
	c, err := client.New(client.Config{Server: s.server.URL, Organization: "acme", Clock: s.clk, Key: s.key, OrganizationID: s.org, Station: s.id, KeyVersion: 1, Start: start})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Claim(t.Context(), 1, 0); err != nil || s.handler.last(t).start != start.String() {
		t.Errorf("the claim names the run %q (%v)", s.handler.last(t).start, err)
	}
	for own, want := range map[bool]string{false: `{"is_start_over":false,"start":"` + start.String() + `"}`, true: `{"is_start_over":true,"start":"` + start.String() + `"}`} {
		if err = c.DropEarlier(t.Context(), own); err != nil || s.handler.last(t).body != want {
			t.Errorf("the word is %s (%v), want %s", s.handler.last(t).body, err, want)
		}
	}
}

// TestARedirectIsNeverFollowed sends the Station to another address on the server's network, and the client refuses to go there.
func TestARedirectIsNeverFollowed(t *testing.T) {
	var hit bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hit = true
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(other.Close)
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirect.Close)
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c, err := client.New(client.Config{Server: redirect.URL, Organization: "acme", Clock: clock.NewFake(time.Now()), Key: key, OrganizationID: uuid.New(), Station: uuid.New(), KeyVersion: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Release(t.Context(), uuid.New(), 1); err == nil {
		t.Fatal("a redirect was followed")
	}
	if hit {
		t.Fatal("the other address got a request")
	}
}

// TestTheServerAddressIsHTTPSOrLoopbackHTTP refuses the other forms of address.
func TestTheServerAddressIsHTTPSOrLoopbackHTTP(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://launchway.example.com":      true,
		"https://launchway.example.com/":     true,
		"http://127.0.0.1:8080":              true,
		"http://localhost:8080":              true,
		"http://[::1]:8080":                  true,
		"http://launchway.example.com":       false,
		"http://10.0.0.5":                    false,
		"ftp://launchway.example.com":        false,
		"https://launchway.example.com/path": false,
		"https://user@launchway.example.com": false,
		"https://":                           false,
		"https://x?query=1":                  false,
	} {
		_, err := client.ValidateServer(raw)
		if (err == nil) != ok {
			t.Errorf("%s: %v, want ok %v", raw, err, ok)
		}
	}
}

// TestAJoinSendsItsPublicKeyAndProof checks the join's body: the public key of the key given, and a proof that verifies under it.
func TestAJoinSendsItsPublicKeyAndProof(t *testing.T) {
	s := newStation(t, func(w http.ResponseWriter, _ *http.Request) {
		reply(t, w, `{"station":"`+s0().String()+`","organization":"`+s0().String()+`","pool":"`+s0().String()+`","key_version":1,"labels":["linux"]}`)
	})
	key := newKey(t)
	j, err := s.client.Join(t.Context(), "lwj_test-only-code", key)
	if err != nil || j.Station != s0() || j.KeyVersion != 1 {
		t.Fatalf("join: %+v, %v", j, err)
	}
	var body struct {
		Code      string `json:"code"`
		PublicKey string `json:"public_key"`
		Proof     string `json:"proof"`
	}
	if err := json.Unmarshal([]byte(s.handler.last(t).body), &body); err != nil {
		t.Fatal(err)
	}
	if want := stationkey.EncodeKey(pubOf(key)); body.PublicKey != want {
		t.Errorf("the join sends the key %q", body.PublicKey)
	}
	pub, derr := stationkey.DecodeKey(body.PublicKey)
	if derr != nil || !stationkey.VerifyJoinProof(pub, "lwj_test-only-code", body.Proof) {
		t.Errorf("the join proof does not verify under the key sent: %v", derr)
	}
}

func TestAModuleRouteIsSignedLikeAnyOtherAndStaysUnderTheOrganization(t *testing.T) {
	s := newStation(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, `{"replayed":false}`) })
	body := []byte(`{"fence":3}`)
	out, err := s.client.Module(t.Context(), http.MethodPut, "/flight-work/0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a80/step", body)
	if err != nil || string(out) != `{"replayed":false}` {
		t.Fatalf("%q, %v", out, err)
	}
	got := s.handler.last(t)
	if got.method != http.MethodPut || got.path != "/v1/organizations/acme/flight-work/0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a80/step" || got.body != string(body) {
		t.Fatalf("the request was %+v", got)
	}
	s.verify(t, got)
	s.handler.mu.Lock()
	before := len(s.handler.requests)
	s.handler.mu.Unlock()
	for _, tail := range []string{"", "x", "/a/../b", "/a//b", "/a/./b", "/a?x=1", "/a#f", "/a%2fb", "/a\\b", "/../v1/other", "/" + strings.Repeat("a", 600)} {
		if _, err = s.client.Module(t.Context(), http.MethodPut, tail, body); !errors.Is(err, client.ErrModulePath) {
			t.Errorf("%q: %v", tail, err)
		}
	}
	if _, err = s.client.Module(t.Context(), http.MethodDelete, "/a", nil); !errors.Is(err, client.ErrModulePath) {
		t.Errorf("a method that is not GET, PUT or POST: %v", err)
	}
	s.handler.mu.Lock()
	defer s.handler.mu.Unlock()
	if len(s.handler.requests) != before {
		t.Fatalf("a refused path reached the server")
	}
}

func TestAModuleAnswerOfALargeDefinitionIsRead(t *testing.T) {
	big := strings.Repeat("x", 300<<10)
	s := newStation(t, func(w http.ResponseWriter, _ *http.Request) { reply(t, w, big) })
	out, err := s.client.Module(t.Context(), http.MethodPut, "/flight-work/x/step", []byte(`{}`))
	if err != nil || len(out) != len(big) {
		t.Fatalf("%d bytes, %v", len(out), err)
	}
}
