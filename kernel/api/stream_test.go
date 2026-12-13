package api_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

const watchPath = "/v1/organizations/acme/thing-events"

// sse is an open stream, read by the test.
type sse struct {
	t      *testing.T
	res    *http.Response
	rd     *bufio.Reader
	cancel context.CancelFunc
}

// frame is one thing the server wrote: an event, or a comment (event is "#").
type frame struct{ event, data string }

// openStream opens the stream as who and returns it, or the reply when the server refused (a non-200 status).
func (w *world) openStream(path, who string) (*sse, *reply) {
	w.t.Helper()
	ctx, cancel := context.WithCancel(w.t.Context())
	req, err := http.NewRequestWithContext(ctx, "GET", w.ts.URL+path, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	if who != "" {
		req.Header.Set("Authorization", "Bearer "+who)
	}
	res, err := w.ts.Client().Do(req)
	if err != nil {
		cancel()
		w.t.Fatal(err)
	}
	if res.StatusCode != 200 {
		defer cancel()
		defer func() {
			if cerr := res.Body.Close(); cerr != nil {
				w.t.Error(cerr)
			}
		}()
		var sb strings.Builder
		if _, err = bufio.NewReader(res.Body).WriteTo(&sb); err != nil {
			w.t.Fatal(err)
		}
		return nil, &reply{status: res.StatusCode, header: res.Header, body: []byte(sb.String())}
	}
	s := &sse{t: w.t, res: res, rd: bufio.NewReader(res.Body), cancel: cancel}
	w.t.Cleanup(s.leave)
	return s, nil
}

// leave closes the client's side of the stream: to the server, the client has gone.
func (s *sse) leave() {
	s.cancel()
	if err := s.res.Body.Close(); err != nil {
		s.t.Log(err)
	}
}

// next reads the next frame the server wrote.
func (s *sse) next() frame {
	s.t.Helper()
	var f frame
	for {
		line, err := s.rd.ReadString('\n')
		if err != nil {
			s.t.Fatalf("the stream ended while a frame was awaited: %v (so far %+v)", err, f)
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case line == "" && (f.event != "" || f.data != ""):
			return f
		case strings.HasPrefix(line, ": "):
			return frame{event: "#", data: strings.TrimPrefix(line, ": ")}
		case strings.HasPrefix(line, "event: "):
			f.event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			f.data = strings.TrimPrefix(line, "data: ")
		}
	}
}

// nextEvent is next, skipping the comments.
func (s *sse) nextEvent() frame {
	s.t.Helper()
	for {
		if f := s.next(); f.event != "#" {
			return f
		}
	}
}

func (w *world) watch(who string) *sse {
	w.t.Helper()
	s, refused := w.openStream(watchPath, who)
	if refused != nil {
		w.t.Fatalf("the stream was refused: %d %s", refused.status, refused.body)
	}
	<-w.things.watching
	if f := s.nextEvent(); f.event != "hello" || !strings.Contains(f.data, who) {
		w.t.Fatalf("the first event: %+v", f)
	}
	return s
}

func closedWith(t *testing.T, s *sse, reason string) {
	t.Helper()
	if f := s.nextEvent(); f.event != "close" || !strings.Contains(f.data, `"`+reason+`"`) {
		t.Fatalf("want close %s, got %+v", reason, f)
	}
}

func TestAStreamSendsWhatTheHandlerSendsAndClosesWhenItReturns(t *testing.T) {
	w := newWorld(t, options{})
	s := w.watch("alice")
	if open := w.audit.phase(); open.Phase != "open" || open.OperationID != "watchThings" || open.Principal != pid("alice").String() || open.Organization == "" {
		t.Errorf("the audit record of the open: %+v", open)
	}
	w.things.feed <- feedItem{Event: "thing", Data: map[string]string{"name": "alpha"}}
	if f := s.nextEvent(); f.event != "thing" || f.data != `{"name":"alpha"}` {
		t.Errorf("an event: %+v", f)
	}
	w.clk.Advance(3 * time.Second)
	w.things.feed <- feedItem{End: true}
	closedWith(t, s, "completed")
	closing := w.audit.phase()
	if closing.Phase != "close" || closing.Reason != "completed" || closing.Duration != 3*time.Second || closing.Outcome != "closed" {
		t.Errorf("the audit record of the close: %+v", closing)
	}
	for _, rec := range w.audit.all() {
		if strings.Contains(rec.Principal+rec.Reason+rec.Organization, "alpha") {
			t.Error("an audit record holds event data")
		}
	}
}

func TestAQuietStreamGetsHeartbeatsAndAnIdleOneEnds(t *testing.T) {
	w := newWorld(t, options{})
	s := w.watch("alice")
	w.tick(1500 * time.Millisecond)
	if f := s.next(); f.event != "#" || f.data != "heartbeat" {
		t.Errorf("a quiet stream got %+v", f)
	}
	w.tick(5 * time.Second)
	closedWith(t, s, "idle")
	if got := w.audit.phase(); got.Phase != "open" {
		t.Errorf("first record: %+v", got)
	}
	if got := w.audit.phase(); got.Reason != "idle" {
		t.Errorf("the close record: %+v", got)
	}
}

func TestATouchKeepsAStreamFromBeingIdle(t *testing.T) {
	w := newWorld(t, options{})
	s := w.watch("alice")
	w.things.feed <- feedItem{Event: "thing", Data: map[string]string{"name": "x"}}
	s.nextEvent()
	w.tick(4 * time.Second)
	if f := s.next(); f.event != "#" {
		t.Errorf("a stream that sent something 4 seconds ago was %+v", f)
	}
}

func TestAnEventTheContractDoesNotDeclareOrOfTheWrongSizeIsRefusedAndTheStreamGoesOn(t *testing.T) {
	w := newWorld(t, options{})
	s := w.watch("alice")
	w.things.feed <- feedItem{Event: "surprise", Data: 1}
	if err := <-w.things.sendErr; !errors.Is(err, api.ErrUndeclaredEvent) {
		t.Errorf("an undeclared event: %v", err)
	}
	w.things.feed <- feedItem{Event: "thing", Data: strings.Repeat("x", 2000)}
	if err := <-w.things.sendErr; !errors.Is(err, api.ErrEventTooLarge) {
		t.Errorf("an event that is too large: %v", err)
	}
	w.things.feed <- feedItem{Event: "thing", Data: "ok"}
	if err := <-w.things.sendErr; err != nil {
		t.Errorf("an event that is fine: %v", err)
	}
	if f := s.nextEvent(); f.event != "thing" || f.data != `"ok"` {
		t.Errorf("after the refused ones: %+v", f)
	}
}

func TestAnIdentityRevokedMidStreamEndsTheStream(t *testing.T) {
	w := newWorld(t, options{})
	s := w.watch("alice")
	w.creds.Delete("alice")
	w.tick(1 * time.Second)
	if f := s.next(); f.event != "#" {
		t.Fatalf("before the recheck interval nothing is asked again, got %+v", f)
	}
	w.tick(1500 * time.Millisecond)
	closedWith(t, s, "identity_revoked")
}

func TestAnAuthorizationRevokedMidStreamEndsTheStream(t *testing.T) {
	w := newWorld(t, options{})
	s := w.watch("alice")
	w.authz.revoke("alice")
	w.tick(2500 * time.Millisecond)
	closedWith(t, s, "access_revoked")
}

func TestASuspendedOrganizationEndsItsStreams(t *testing.T) {
	w := newWorld(t, options{})
	s := w.watch("alice")
	org, err := w.orgs.Organization(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.cell.Suspend(t.Context(), org.ID()); err != nil {
		t.Fatal(err)
	}
	w.tick(2500 * time.Millisecond)
	closedWith(t, s, "organization_unavailable")
	if org, err = w.orgs.Organization(t.Context(), "acme"); err != nil || org.State() != tenancy.Suspended {
		t.Errorf("the Organization: %v %v", org.State(), err)
	}
}

func TestAClientThatLeavesEndsTheStreamAndItsHandler(t *testing.T) {
	w := newWorld(t, options{})
	s := w.watch("alice")
	w.audit.phase()
	s.leave()
	if got := w.audit.phase(); got.Phase != "close" || got.Reason != "client_gone" {
		t.Errorf("the close record: %+v", got)
	}
	<-w.things.ended
}

func TestShutdownTellsEveryStreamToReconnectAndRefusesNewOnes(t *testing.T) {
	w := newWorld(t, options{})
	s1, s2 := w.watch("alice"), w.watch("bob")
	if err := w.srv.Shutdown(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, s := range []*sse{s1, s2} {
		if f := s.nextEvent(); f.event != "reconnect" || !strings.Contains(f.data, `"retry_ms":500`) {
			t.Errorf("a stream at the shutdown: %+v", f)
		}
	}
	refused := w.do("GET", watchPath, "alice", "")
	if refused.status != 503 || refused.header.Get("Retry-After") == "" || refused.code(t) != "unavailable" {
		t.Errorf("a stream opened during the shutdown: %d %s", refused.status, refused.body)
	}
}

func TestACapOnStreamsRefusesTheOneOverIt(t *testing.T) {
	limiter := func(w *world) api.RateLimiter {
		return api.NewTokenBucket(w.clk, api.BucketConfig{StreamsPerCaller: 1, StreamsPerOrganization: 2, MaxKeys: 10})
	}
	w := newWorld(t, options{limiterFor: limiter})
	first := w.watch("alice")
	_, refused := w.openStream(watchPath, "alice")
	if refused == nil || refused.status != 429 || refused.code(t) != "rate_limited" || refused.header.Get("Retry-After") == "" {
		t.Fatalf("a second stream of one caller: %+v", refused)
	}
	w.watch("bob")
	if _, refused = w.openStream(watchPath, "bob"); refused == nil || refused.status != 429 {
		t.Errorf("a stream over the cap of the Organization: %+v", refused)
	}
	w.audit.phase()
	w.audit.phase()
	first.leave()
	if got := w.audit.phase(); got.Phase != "close" {
		t.Fatalf("the close: %+v", got)
	}
	again, refused := w.openStream(watchPath, "alice")
	if refused != nil {
		t.Fatalf("after the first closed, a new stream was refused: %d", refused.status)
	}
	<-w.things.watching
	again.leave()
}

func TestAStreamRouteTakesNoBodyAndTheUsualGatesStillHold(t *testing.T) {
	w := newWorld(t, options{})
	if got := w.do("POST", watchPath, "alice", `{}`); got.status != 405 {
		t.Errorf("a POST to a stream: %d", got.status)
	}
	if got := w.do("GET", watchPath, "alice", `{"x":1}`); got.status != 413 {
		t.Errorf("a stream with a body: %d", got.status)
	}
	if got := w.do("GET", watchPath, "", ""); got.status != 401 {
		t.Errorf("a stream with no credential: %d", got.status)
	}
	unknown, other := w.do("GET", "/v1/organizations/nonesuch/thing-events", "alice", ""), w.do("GET", "/v1/organizations/globex/thing-events", "alice", "")
	if unknown.status != 404 || other.status != 404 || string(unknown.body) != string(other.body) && unknown.code(t) != other.code(t) {
		t.Errorf("an Organization that is missing and one the caller may not use: %d %d", unknown.status, other.status)
	}
	if got := w.do("GET", watchPath+"?x=1", "alice", ""); got.status != 400 {
		t.Errorf("an undeclared query parameter on a stream: %d", got.status)
	}
}

func TestAHandlerThatPanicsClosesItsStreamAndNothingElse(t *testing.T) {
	w := newWorld(t, options{})
	s := w.watch("alice")
	w.things.feed <- feedItem{Panic: true}
	closedWith(t, s, "handler_failed")
	if got := w.do("GET", whoamiPath, "alice", ""); got.status != 200 {
		t.Errorf("after the panic: %d", got.status)
	}
}

// blocked is a ResponseWriter whose client does not read: after it has taken its allowance of writes, a write waits for release.
type blocked struct {
	mu      sync.Mutex
	h       http.Header
	allow   int
	written int
	release chan struct{}
	body    strings.Builder
}

func (b *blocked) Header() http.Header { return b.h }
func (*blocked) WriteHeader(int)       {}
func (*blocked) Flush()                {}
func (b *blocked) Write(p []byte) (int, error) {
	b.mu.Lock()
	b.written++
	wait := b.written > b.allow
	b.mu.Unlock()
	if wait {
		<-b.release
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.body.Write(p)
}

func (b *blocked) text() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.body.String()
}

func TestAReaderThatDoesNotReadIsDisconnectedAndMemoryStaysBounded(t *testing.T) {
	w := newWorld(t, options{})
	bw := &blocked{h: http.Header{}, allow: 1, release: make(chan struct{})}
	req := httptest.NewRequestWithContext(t.Context(), "GET", watchPath, nil)
	req.Header.Set("Authorization", "Bearer alice")
	served := make(chan struct{})
	go func() {
		defer close(served)
		w.srv.ServeHTTP(bw, req)
	}()
	<-w.things.watching
	sent := 0
	for {
		select {
		case w.things.feed <- feedItem{Event: "thing", Data: sent}:
			sent++
			if err := <-w.things.sendErr; err != nil {
				if !errors.Is(err, api.ErrSlowReader) {
					t.Fatalf("send %d: %v", sent, err)
				}
				goto disconnected
			}
		case <-served:
			t.Fatal("the stream ended before the buffer was full")
		}
	}
disconnected:
	if sent > 8 {
		t.Errorf("%d events were accepted for a reader that read none: the buffer is not bounded by the contract's 4", sent)
	}
	close(bw.release)
	<-served
	var closing api.AuditRecord
	for closing.Phase != "close" {
		closing = w.audit.phase()
	}
	if closing.Reason != "slow_reader" {
		t.Errorf("the close record: %+v", closing)
	}
	if !strings.Contains(bw.text(), `"slow_reader"`) {
		t.Errorf("the client was not told why it was disconnected: %q", bw.text())
	}
}

func TestAStreamRequestWithAChunkedBodyIsRefused(t *testing.T) {
	w := newWorld(t, options{})
	req, err := http.NewRequestWithContext(t.Context(), "GET", w.ts.URL+watchPath, io.NopCloser(strings.NewReader("x")))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer alice")
	res, err := w.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if cerr := res.Body.Close(); cerr != nil {
		t.Error(cerr)
	}
	if res.StatusCode != 400 {
		t.Errorf("a stream with a chunked body: %d", res.StatusCode)
	}
}
