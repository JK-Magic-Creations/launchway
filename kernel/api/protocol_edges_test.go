package api_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// lockedLog is a log that the door's goroutines write and the test reads.
type lockedLog struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// machineClock is the machine's time, for a door served on a real connection: its deadlines are the connection's.
type machineClock struct{}

func (machineClock) Now() time.Time                  { return time.Now() }
func (machineClock) Since(t time.Time) time.Duration { return time.Since(t) }
func (machineClock) Until(t time.Time) time.Duration { return time.Until(t) }

// served is a door of the world's configuration, as a test changes it, on a real connection.
func (w *protocolWorld) served(wrap func(http.Handler) http.Handler, mutate ...func(*api.ProtocolConfig)) *httptest.Server {
	w.t.Helper()
	cfg := w.config()
	cfg.Clock = machineClock{}
	cfg.Limiter = nil
	for _, m := range mutate {
		m(&cfg)
	}
	door, err := api.NewProtocol(cfg)
	if err != nil {
		w.t.Fatal(err)
	}
	if wrap != nil {
		door = wrap(door)
	}
	srv := httptest.NewServer(door)
	w.t.Cleanup(srv.Close)
	return srv
}

func (w *protocolWorld) send(ctx context.Context, srv *httptest.Server, method, target string, body io.Reader) (int, string) {
	w.t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, srv.URL+target, body)
	if err != nil {
		w.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer good")
	res, err := srv.Client().Do(req)
	if err != nil {
		w.t.Fatalf("%s %s: %v", method, target, err)
	}
	got, err := io.ReadAll(res.Body)
	if err = errors.Join(err, res.Body.Close()); err != nil {
		w.t.Fatal(err)
	}
	return res.StatusCode, string(got)
}

const uploadTarget = "/v2/acme/app/blobs/uploads/abc"

func TestAPanicOfTheHandlerOnARealConnectionIsAnsweredAsAnInternalErrorAndNotAReset(t *testing.T) {
	w := newProtocolWorld(t)
	w.handle = func(_ http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
		if call.Route() == "blob.upload" {
			if _, err := r.Body.Read(make([]byte, 2)); err != nil && !errors.Is(err, io.EOF) {
				t.Error(err)
			}
		}
		panic("a fault of the module")
	}
	srv := w.served(nil)
	for name, try := range map[string]struct {
		method, target string
		body           io.Reader
	}{
		"with no body":           {http.MethodGet, "/v2/acme/app/tags/list", nil},
		"with a body half taken": {http.MethodPatch, uploadTarget, strings.NewReader("0123456789")},
	} {
		if code, body := w.send(t.Context(), srv, try.method, try.target, try.body); code != http.StatusInternalServerError || strings.Contains(body, "fault") {
			t.Errorf("%s: %d %q, want 500 that tells nothing of the fault", name, code, body)
		}
	}
}

func TestAfterARefusedHeaderTheGuardStartsNoAnswerAtAll(t *testing.T) {
	for name, after := range map[string]func(http.ResponseWriter){
		"another status": func(rw http.ResponseWriter) { rw.WriteHeader(http.StatusCreated) },
		"a flush": func(rw http.ResponseWriter) {
			if f, ok := rw.(http.Flusher); ok {
				f.Flush()
			}
		},
	} {
		w := newProtocolWorld(t)
		w.handle = func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
			if err := call.Read(r.Context(), func(context.Context, *work.Unit) error {
				rw.WriteHeader(http.StatusOK)
				return nil
			}); err != nil {
				t.Error(err)
			}
			after(rw)
		}
		res := w.do(w.door(), http.MethodGet, "/v2/acme/app/tags/list", "Bearer good", nil)
		if res.Code != http.StatusInternalServerError || res.Body.Len() == 0 {
			t.Errorf("%s after a status refused in a unit: %d %q, want the internal error and its body", name, res.Code, res.Body.String())
		}
	}
}

func TestAFlushOfAnAnswerNotYetStartedSendsTheHandlersHeader(t *testing.T) {
	w := newProtocolWorld(t)
	w.handle = func(rw http.ResponseWriter, _ *http.Request, _ *api.ProtocolCall) {
		rw.Header().Set("X-Mine", "yes")
		if f, ok := rw.(http.Flusher); ok {
			f.Flush()
		}
	}
	res := w.do(w.door(), http.MethodGet, "/v2/acme/app/tags/list", "Bearer good", nil)
	if res.Code != http.StatusOK || res.Header().Get("X-Mine") != "yes" || !res.Flushed {
		t.Errorf("a flush before any write: %d, header %q, flushed %v", res.Code, res.Header().Get("X-Mine"), res.Flushed)
	}
}

func TestABodyThatStopsArrivingPastTheDoorsDeadlineIsAnswered408AndLoggedAsNoFailure(t *testing.T) {
	for name, answer := range map[string]func(http.ResponseWriter, *http.Request, *api.ProtocolCall, error){
		"a handler that fails with it": func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall, err error) {
			call.Fail(rw, r, err)
		},
		"a handler that answers anyway": func(rw http.ResponseWriter, _ *http.Request, _ *api.ProtocolCall, _ error) {
			rw.WriteHeader(http.StatusNoContent)
		},
		"a handler that says nothing": func(http.ResponseWriter, *http.Request, *api.ProtocolCall, error) {},
	} {
		w := newProtocolWorld(t)
		read := make(chan error, 1)
		w.handle = func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
			_, err := io.ReadAll(r.Body)
			answer(rw, r, call, err)
			read <- err
		}
		logs := &lockedLog{}
		srv := w.served(nil, func(c *api.ProtocolConfig) {
			c.Limits = api.ProtocolLimits{IdleTimeout: 100 * time.Millisecond}
			c.Logger = slog.New(slog.NewJSONHandler(logs, nil))
		})
		conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(conn, "PATCH "+uploadTarget+" HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer good\r\nContent-Length: 10\r\n\r\nab"); err != nil {
			t.Fatal(err)
		}
		res, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		body, err := io.ReadAll(res.Body)
		if err = errors.Join(err, res.Body.Close(), conn.Close()); err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != http.StatusRequestTimeout || !strings.Contains(string(body), "TIMEOUT") {
			t.Errorf("%s: %d %q, want 408 with the too-slow refusal", name, res.StatusCode, body)
		}
		if err = <-read; !errors.Is(err, api.ErrProtocolTooSlow) {
			t.Errorf("%s: the read ended with %v, want ErrProtocolTooSlow", name, err)
		}
		if got := logs.String(); strings.Contains(got, `"level":"ERROR"`) || !strings.Contains(got, "was cut for its time or rate") {
			t.Errorf("%s: the log of a cut transfer: %s", name, got)
		}
	}
}

// keptDeadlines is a connection's writer that keeps the last deadlines set on it, and sets them.
type keptDeadlines struct {
	http.ResponseWriter
	read, write time.Time
}

func (d *keptDeadlines) Unwrap() http.ResponseWriter { return d.ResponseWriter }

func (d *keptDeadlines) SetReadDeadline(at time.Time) error {
	d.read = at
	return http.NewResponseController(d.ResponseWriter).SetReadDeadline(at)
}

func (d *keptDeadlines) SetWriteDeadline(at time.Time) error {
	d.write = at
	return http.NewResponseController(d.ResponseWriter).SetWriteDeadline(at)
}

func TestARequestThatEndsLeavesNoDeadlineForTheNextOfTheSameConnection(t *testing.T) {
	w := newProtocolWorld(t)
	w.handle = func(rw http.ResponseWriter, r *http.Request, _ *api.ProtocolCall) {
		if r.Header.Get("X-Leave") == "" {
			if _, err := io.ReadAll(r.Body); err != nil {
				t.Error(err)
			}
		}
		w.say(rw, "ok")
	}
	left := make(chan keptDeadlines, 4)
	srv := w.served(func(door http.Handler) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			d := &keptDeadlines{ResponseWriter: rw}
			door.ServeHTTP(d, r)
			left <- *d
		})
	})
	var reused []bool
	ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) { reused = append(reused, i.Reused) }})
	for range 2 {
		began := time.Now()
		if code, body := w.send(ctx, srv, http.MethodPatch, uploadTarget, strings.NewReader("0123456789")); code != http.StatusOK || body != "ok" {
			t.Fatalf("a request: %d %q", code, body)
		}
		got := <-left
		if !got.read.IsZero() {
			t.Errorf("a request whose body was read left a read deadline %v", got.read)
		}
		if !got.write.After(began.Add(10 * time.Second)) {
			t.Errorf("the answer was left %v to be sent in, want an idle time from the end", got.write)
		}
	}
	if len(reused) != 2 || !reused[1] {
		t.Errorf("the connections used: %v, want the second request on the first's", reused)
	}
}

// refusals is what each refusal's request carried of a credential.
type refusals struct {
	mu   sync.Mutex
	seen []string
}

func (f *refusals) refuse(rw http.ResponseWriter, r *http.Request, ref api.ProtocolRefusal) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, r.Header.Get("Authorization")+r.Header.Get("Cookie"))
	rw.WriteHeader(ref.Status)
}

func TestTheModulesRefusalIsNeverGivenTheCredential(t *testing.T) {
	w := newProtocolWorld(t)
	w.handle = func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
		r.Header.Set("Authorization", "Bearer good") // what a handler hands on is stripped again
		if call.Param("id") == "fail" {
			call.Fail(rw, r, api.ErrDenied)
			return
		}
		call.Refuse(rw, r, api.RefusedNotFound)
	}
	seen := &refusals{}
	cfg := w.config()
	cfg.Refuse = seen.refuse
	door, err := api.NewProtocol(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w.do(door, http.MethodPatch, "/v2/acme/app/blobs/uploads/refuse", "Bearer good", nil)
	w.do(door, http.MethodPatch, "/v2/acme/app/blobs/uploads/fail", "Bearer good", nil)
	w.do(door, http.MethodPatch, uploadTarget, "Bearer wrong", nil)
	w.do(door, http.MethodDelete, uploadTarget, "Bearer good", nil)
	w.do(door, http.MethodPatch, uploadTarget, "Bearer good", nil, func(r *http.Request) { r.Header.Set("Cookie", "session=1") })
	if len(seen.seen) != 5 || slices.ContainsFunc(seen.seen, func(s string) bool { return s != "" }) {
		t.Errorf("what the refusals were given of a credential: %q, want five with none", seen.seen)
	}
}

func TestAnonymousRequestsFromManyAddressesNeverHoldTheSlotsOfCallersWhoAuthenticated(t *testing.T) {
	h := newHeldDoor(t, api.ProtocolLimits{MaxInFlight: 8, MaxInFlightPerCredential: 8})
	anonymous := func(address string) int {
		return h.w.do(h.door, http.MethodGet, "/v2/", "", nil, func(r *http.Request) { r.RemoteAddr = address }).Code
	}
	for _, address := range []string{"203.0.113.1:1", "203.0.113.2:1"} {
		h.wg.Add(1)
		go func() {
			defer h.wg.Done()
			if code := anonymous(address); code != http.StatusNoContent {
				t.Errorf("a held anonymous request: %d", code)
			}
		}()
		<-h.entered
	}
	if code := anonymous("203.0.113.3:1"); code != http.StatusServiceUnavailable {
		t.Errorf("a third anonymous request of a door of eight: %d, want busy past the quarter", code)
	}
	h.hold("Bearer one", "acme")
	h.hold("Bearer two", "acme")
	h.release()
	h.wg.Wait()
	if code := anonymous("203.0.113.3:1"); code != http.StatusNoContent {
		t.Errorf("an anonymous request once the others ended: %d", code)
	}
}

// steady is a body that gives as much as is asked, up to per, in each read, and spends a second in each.
type steady struct {
	clk *clock.Fake
	per int
}

func (s steady) Read(p []byte) (int, error) {
	s.clk.Advance(time.Second)
	return min(len(p), s.per), nil
}

func TestATransferAt50KiBASecondOnARouteWithALongTimeOfItsOwnIsNotCutAtTheDefaultTime(t *testing.T) {
	const per, seconds = 50 << 10, 900 // past the default of ten minutes
	for name, try := range map[string]struct {
		longest time.Duration
		cut     bool
	}{"a route of two hours": {2 * time.Hour, false}, "a route of the default": {0, true}} {
		w := newProtocolWorld(t)
		var took int
		var failed error
		w.handle = func(rw http.ResponseWriter, r *http.Request, _ *api.ProtocolCall) {
			buf := make([]byte, per)
			for took = 0; took < seconds && failed == nil; took++ {
				_, failed = io.ReadFull(r.Body, buf)
			}
			rw.WriteHeader(http.StatusNoContent)
		}
		cfg := w.config()
		cfg.Routes = []api.ProtocolRoute{{Name: "blob.upload", Pattern: "{org}/blobs", Methods: []string{http.MethodPatch}, MaxBody: 1 << 30, MaxDuration: try.longest, Permission: "example.push"}}
		door, err := api.NewProtocol(cfg)
		if err != nil {
			t.Fatal(err)
		}
		w.do(door, http.MethodPatch, "/v2/acme/blobs", "Bearer good", steady{clk: w.clk, per: per})
		if cut := errors.Is(failed, api.ErrProtocolTooSlow); cut != try.cut || (!try.cut && took != seconds) {
			t.Errorf("%s: %v after %d seconds, want cut %v", name, failed, took, try.cut)
		}
	}
}

func TestAGETOrAHEADChangesNothingUnlessItsRouteSaysItDoesAndTheAuthorizerIsToldWhatAMethodDoes(t *testing.T) {
	w := newProtocolWorld(t)
	var asked []string
	w.authz = func(req api.AuthzRequest) error {
		asked = append(asked, req.Method+" "+req.Safety)
		return nil
	}
	var wrote error
	w.handle = func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
		wrote = call.Write(r.Context(), "example.push", func(context.Context, *work.Unit) error { return nil })
		rw.WriteHeader(http.StatusNoContent)
	}
	cfg := w.config()
	cfg.Routes = []api.ProtocolRoute{
		{Name: "thing", Pattern: "{org}/thing", Methods: []string{http.MethodGet, http.MethodHead, http.MethodPatch, http.MethodDelete}, Permission: "example.push"},
		{Name: "counted", Pattern: "{org}/counted", Methods: []string{http.MethodGet}, Permission: "example.push", ChangesData: true},
	}
	door, err := api.NewProtocol(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, try := range []struct {
		method, target, safety string
		refused                bool
	}{
		{http.MethodGet, "/v2/acme/thing", contract.SafetyRead, true},
		{http.MethodHead, "/v2/acme/thing", contract.SafetyRead, true},
		{http.MethodPatch, "/v2/acme/thing", contract.SafetyChange, false},
		{http.MethodDelete, "/v2/acme/thing", contract.SafetyDestructive, false},
		{http.MethodGet, "/v2/acme/counted", contract.SafetyChange, false},
	} {
		asked, wrote = nil, nil
		w.do(door, try.method, try.target, "Bearer good", nil)
		if errors.Is(wrote, api.ErrProtocolReadOnly) != try.refused || (!try.refused && wrote != nil) {
			t.Errorf("a write unit for %s %s: %v", try.method, try.target, wrote)
		}
		if len(asked) != 1 || asked[0] != try.method+" "+try.safety {
			t.Errorf("the Authorizer was asked %v for %s %s, want the safety %s once", asked, try.method, try.target, try.safety)
		}
	}
	cfg.Routes = []api.ProtocolRoute{{Name: "public", Pattern: "", Methods: []string{http.MethodGet}, Anonymous: true, ChangesData: true}}
	if _, err = api.NewProtocol(cfg); !errors.Is(err, api.ErrProtocolRoute) {
		t.Errorf("a route public to read that says it changes data: %v, want ErrProtocolRoute", err)
	}
}
