package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// heldDoor is a door whose handler holds every request it is given until the test lets it go.
type heldDoor struct {
	w       *protocolWorld
	door    http.Handler
	entered chan struct{}
	let     chan struct{}
	wg      sync.WaitGroup
}

func newHeldDoor(t *testing.T, limits api.ProtocolLimits, with ...func(*api.ProtocolConfig)) *heldDoor {
	w := newProtocolWorld(t)
	h := &heldDoor{w: w, entered: make(chan struct{}, 256), let: make(chan struct{})}
	tokens := map[string]uuid.UUID{"Bearer one": uuid.New(), "Bearer two": uuid.New(), "Bearer three": uuid.New(), "Bearer four": uuid.New()}
	cfg := w.config()
	cfg.Limiter = nil
	cfg.Limits = limits
	cfg.Authenticator = protocolAuthn(func(_ context.Context, header string) (api.Principal, error) {
		ref, ok := tokens[header]
		if !ok {
			return api.Principal{}, api.ErrUnauthenticated
		}
		return api.Principal{ID: uuid.New(), Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: ref}, nil
	})
	cfg.Handle = func(rw http.ResponseWriter, _ *http.Request, _ *api.ProtocolCall) {
		h.entered <- struct{}{}
		<-h.let
		rw.WriteHeader(http.StatusNoContent)
	}
	for _, f := range with {
		f(&cfg)
	}
	door, err := api.NewProtocol(cfg)
	if err != nil {
		t.Fatal(err)
	}
	h.door = door
	t.Cleanup(func() { h.release(); h.wg.Wait() })
	return h
}

func (h *heldDoor) release() {
	select {
	case <-h.let:
	default:
		close(h.let)
	}
}

// hold sends a request and waits until its handler has it.
func (h *heldDoor) hold(auth, org string) {
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		res := h.w.do(h.door, http.MethodGet, "/v2/"+org+"/app/tags/list", auth, nil)
		if res.Code != http.StatusNoContent {
			h.w.t.Errorf("a held request: %d", res.Code)
		}
	}()
	<-h.entered
}

func (h *heldDoor) busy(auth, org string) bool {
	res := h.w.do(h.door, http.MethodGet, "/v2/"+org+"/app/tags/list", auth, nil)
	return res.Code == http.StatusServiceUnavailable && res.Header().Get("Retry-After") == "1"
}

func TestARequestPastTheSlotsOfItsCredentialItsOrganizationOrTheDoorIsAnsweredBusyAtOnce(t *testing.T) {
	h := newHeldDoor(t, api.ProtocolLimits{MaxInFlight: 5, MaxInFlightPerCredential: 2, MaxInFlightPerOrganization: 3})
	h.hold("Bearer one", "acme")
	h.hold("Bearer one", "acme")
	if !h.busy("Bearer one", "globex") {
		t.Error("a third request of a credential that has two: want busy with Retry-After")
	}
	h.hold("Bearer two", "acme")
	if !h.busy("Bearer three", "acme") {
		t.Error("a fourth request of an Organization that has three: want busy with Retry-After")
	}
	h.hold("Bearer two", "globex")
	h.hold("Bearer three", "globex")
	if !h.busy("Bearer four", "globex") {
		t.Error("a sixth request of a door that has five: want busy with Retry-After")
	}
	h.release()
	h.wg.Wait()
	if res := h.w.do(h.door, http.MethodGet, "/v2/acme/app/tags/list", "Bearer one", nil); res.Code != http.StatusNoContent {
		t.Errorf("a request after the others were served: %d, want the slots given back", res.Code)
	}
}

func TestARequestWithNoCredentialIsCountedUnderItsAddressAndTheSlotsAreGivenBackWhenItEnds(t *testing.T) {
	w := newProtocolWorld(t)
	w.limits = api.ProtocolLimits{MaxInFlightPerCredential: 1}
	entered, let := make(chan struct{}, 4), make(chan struct{})
	w.handle = func(rw http.ResponseWriter, _ *http.Request, _ *api.ProtocolCall) {
		entered <- struct{}{}
		<-let
		rw.WriteHeader(http.StatusNoContent)
	}
	cfg := w.config()
	cfg.Limiter = nil
	door, err := api.NewProtocol(cfg)
	if err != nil {
		t.Fatal(err)
	}
	from := func(addr string) func(*http.Request) { return func(r *http.Request) { r.RemoteAddr = addr } }
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		w.do(door, http.MethodGet, "/v2/", "", nil, from("203.0.113.5:1000"))
	}()
	<-entered
	if res := w.do(door, http.MethodGet, "/v2/", "", nil, from("203.0.113.5:2000")); res.Code != http.StatusServiceUnavailable {
		t.Errorf("a second anonymous request of the same address: %d, want busy", res.Code)
	}
	close(let)
	wg.Wait()
	if res := w.do(door, http.MethodGet, "/v2/", "", nil, from("203.0.113.5:3000")); res.Code != http.StatusNoContent {
		t.Errorf("an anonymous request of the address after the first ended: %d", res.Code)
	}
}

// ticking is a body that gives one byte in each read, and spends the time it is given in each.
type ticking struct {
	clk interface{ Advance(time.Duration) }
	per time.Duration
	n   int
}

func (b *ticking) Read(p []byte) (int, error) {
	b.n++
	b.clk.Advance(b.per)
	p[0] = 'x'
	return 1, nil
}

// tickingWriter is a writer whose every write takes the time it is given.
type tickingWriter struct {
	*httptest.ResponseRecorder
	clk interface{ Advance(time.Duration) }
	per time.Duration
}

func (t tickingWriter) Write(p []byte) (int, error) {
	t.clk.Advance(t.per)
	return t.ResponseRecorder.Write(p)
}

func TestABodyThatTrickles29SecondsAByteIsCutAfterTheGraceAndAFastOneIsNot(t *testing.T) {
	w := newProtocolWorld(t)
	w.limits = api.ProtocolLimits{MaxDuration: 24 * time.Hour}
	var err error
	w.handle = func(rw http.ResponseWriter, r *http.Request, _ *api.ProtocolCall) {
		_, err = io.CopyN(io.Discard, r.Body, 1<<10)
		rw.WriteHeader(http.StatusNoContent)
	}
	// Each byte takes 29 s, which is inside the idle time of 30 s every time; only the rate shows it.
	body := &ticking{clk: w.clk, per: 29 * time.Second}
	w.do(w.door(), http.MethodPatch, "/v2/acme/app/blobs/uploads/abc", "Bearer good", body)
	if err == nil || !errors.Is(err, api.ErrProtocolTooSlow) {
		t.Errorf("a body of one byte in 29 s: %v, want ErrProtocolTooSlow", err)
	}
	if body.n > 2 {
		t.Errorf("the trickle was read %d times, want it cut after the first read past the grace", body.n)
	}
	// A fast body of the same size is not cut.
	fast := &ticking{clk: w.clk, per: time.Millisecond}
	if res := w.do(w.door(), http.MethodPatch, "/v2/acme/app/blobs/uploads/abc", "Bearer good", fast); res.Code != http.StatusNoContent || err != nil {
		t.Errorf("a fast body: %d, %v", res.Code, err)
	}
}

func TestAnAnswerThatTrickleIsCutAndARequestThatRunsPastItsRoutesLongestTimeIsCut(t *testing.T) {
	w := newProtocolWorld(t)
	var errs []error
	w.handle = func(rw http.ResponseWriter, _ *http.Request, _ *api.ProtocolCall) {
		for range 50 {
			if _, err := rw.Write([]byte("x")); err != nil {
				errs = append(errs, err)
				return
			}
		}
	}
	rec := tickingWriter{ResponseRecorder: httptest.NewRecorder(), clk: w.clk, per: 29 * time.Second}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://registry.example.com/v2/acme/app/tags/list", nil)
	req.Header.Set("Authorization", "Bearer good")
	w.door().ServeHTTP(rec, req)
	if len(errs) != 1 || !errors.Is(errs[0], api.ErrProtocolTooSlow) || rec.Body.Len() > 2 {
		t.Errorf("an answer of a byte in 29 s: %v after %d bytes, want it cut after the grace", errs, rec.Body.Len())
	}

	// A fast transfer that never ends is cut by the longest time of its route.
	w = newProtocolWorld(t)
	w.limits = api.ProtocolLimits{MaxDuration: time.Minute}
	errs = nil
	w.handle = func(rw http.ResponseWriter, _ *http.Request, _ *api.ProtocolCall) {
		for {
			w.clk.Advance(20 * time.Second)
			if _, err := rw.Write(make([]byte, 1<<20)); err != nil {
				errs = append(errs, err)
				return
			}
		}
	}
	res := w.do(w.door(), http.MethodGet, "/v2/acme/app/tags/list", "Bearer good", nil)
	if len(errs) != 1 || !errors.Is(errs[0], api.ErrProtocolTooSlow) || res.Body.Len() > 4<<20 {
		t.Errorf("a transfer that goes on past a minute: %v after %d bytes, want it cut", errs, res.Body.Len())
	}
}

type observations struct {
	mu  sync.Mutex
	got []api.RequestObservation
}

func (o *observations) ObserveRequest(obs api.RequestObservation) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.got = append(o.got, obs)
}

func TestEveryRequestOfTheDoorIsLoggedAndCountedWithItsRouteStatusBytesAndTimeAndNothingOfItsCredentialOrQuery(t *testing.T) {
	w := newProtocolWorld(t)
	w.handle = func(rw http.ResponseWriter, _ *http.Request, _ *api.ProtocolCall) {
		w.clk.Advance(3 * time.Second)
		rw.WriteHeader(http.StatusOK)
		w.say(rw, "hello")
	}
	var logs strings.Builder
	metrics := &observations{}
	cfg := w.config()
	cfg.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	cfg.Metrics = metrics
	door, err := api.NewProtocol(cfg)
	if err != nil {
		t.Fatal(err)
	}
	served := w.do(door, http.MethodGet, "/v2/acme/app/tags/list?mount=sekrit-query", "Bearer good", nil)
	refused := w.do(door, http.MethodGet, "/v2/acme/app/tags/list", "Bearer wrong-secret", nil)
	missing := w.do(door, http.MethodGet, "/v2/nothing/here", "", nil)
	if served.Code != http.StatusOK || refused.Code != http.StatusUnauthorized || missing.Code != http.StatusUnauthorized {
		t.Fatalf("the statuses: %d %d %d", served.Code, refused.Code, missing.Code)
	}
	metrics.mu.Lock()
	defer metrics.mu.Unlock()
	checkObservations(t, metrics.got)
	checkLogLine(t, logs.String(), served.Header().Get("X-Request-Id"))
}

func checkObservations(t *testing.T, got []api.RequestObservation) {
	t.Helper()
	if len(got) != 3 {
		t.Fatalf("observations: %+v, want one for each request", got)
	}
	first := got[0]
	if first.OperationID != "protocol.example.tags" || first.Method != http.MethodGet || first.Status != http.StatusOK || first.ResponseBytes != 5 || first.Duration != 3*time.Second {
		t.Errorf("the observation of the served request: %+v", first)
	}
	if got[1].Status != http.StatusUnauthorized || got[2].Status != http.StatusUnauthorized || got[2].OperationID != "protocol.example." {
		t.Errorf("the observations of the others: %+v", got[1:])
	}
}

// checkLogLine holds the log of the three requests to what a line says and to what it must never say.
func checkLogLine(t *testing.T, logs, requestID string) {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(logs), "\n")
	var line map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-3]), &line); err != nil {
		t.Fatalf("the log line of the served request: %v in %q", err, lines)
	}
	for key, want := range map[string]any{"msg": "protocol request", "route": "tags", "method": "GET", "status": float64(200), "bytes": float64(5), "request_id": requestID} {
		if line[key] != want {
			t.Errorf("the log line says %s = %v, want %v (%v)", key, line[key], want, line)
		}
	}
	if line["duration"] == nil {
		t.Errorf("the log line has no duration: %v", line)
	}
	for _, secret := range []string{"good", "wrong-secret", "sekrit-query", "mount", "Bearer", "acme"} {
		if strings.Contains(logs, secret) {
			t.Errorf("the log holds %q: %s", secret, logs)
		}
	}
}

// A door that moves content lets one credential have most of its Organization's share, and tells one past it to come again.
func TestACredentialOfADoorThatMovesContentHasMostOfItsOrganizationsShare(t *testing.T) {
	h := newHeldDoor(t, api.ProtocolLimits{MaxInFlightPerOrganization: 64}, func(c *api.ProtocolConfig) { c.Transfers = true })
	for range 56 {
		h.hold("Bearer one", "acme")
	}
	res := h.w.do(h.door, http.MethodGet, "/v2/acme/app/tags/list", "Bearer one", nil)
	if res.Code != http.StatusTooManyRequests || res.Header().Get("Retry-After") != "1" {
		t.Errorf("past the credential's share: %d, Retry-After %q, want 429 and 1", res.Code, res.Header().Get("Retry-After"))
	}
	h.hold("Bearer two", "acme")
	h.release()
	h.wg.Wait()
}
