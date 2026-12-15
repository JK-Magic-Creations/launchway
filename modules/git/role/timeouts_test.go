package role

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// observedAfter waits until at least n requests have been observed and returns them.
func (h *harness) observedAfter(t *testing.T, n int, within time.Duration) []Observation {
	t.Helper()
	h.rec.until(t, within, "the end of the request", func(_, seen int) bool { return seen >= n })
	return h.rec.observed()
}

func TestADeadlineIsNeverLaterThanTheEndOfTheTotalTime(t *testing.T) {
	start := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	clk := clock.NewFake(start)
	d := deadlines{clock: clk, idle: 5 * time.Minute, abs: start.Add(time.Minute), touch: func() {}}
	if got := d.next(); !got.Equal(start.Add(time.Minute)) {
		t.Fatalf("with a minute left and five idle minutes allowed the deadline is %s, want the end of the total time", got)
	}
	d.abs = start.Add(time.Hour)
	if got := d.next(); !got.Equal(start.Add(5 * time.Minute)) {
		t.Fatalf("with an hour left the deadline is %s, want the idle time", got)
	}
	d.abs = time.Time{}
	if got := d.next(); !got.Equal(start.Add(5 * time.Minute)) {
		t.Fatalf("with no end the deadline is %s, want the idle time", got)
	}
}

func TestASlowUploadIsEndedByTheIdleTimeAndATrickleByTheTotalTime(t *testing.T) {
	for name, tc := range map[string]struct {
		limits  func(*Limits)
		trickle bool
		bound   time.Duration
	}{
		"nothing moves": {func(l *Limits) { l.IdleTimeout, l.MaxDuration = 300*time.Millisecond, time.Hour }, false, 3 * time.Second},
		// A byte every 40 ms is progress, so the idle time never passes: only the total time can end it.
		"a byte at a time": {func(l *Limits) { l.IdleTimeout, l.MaxDuration = 10*time.Second, 600*time.Millisecond }, true, 4 * time.Second},
	} {
		h := newHarness(t, func(c *Config) { tc.limits(&c.Limits) })
		org, repo := newID(t), newID(t)
		h.repository(org, repo, "main", policy{writers: people("alice")})
		conn := dialRaw(t, h)
		conn.head(t, "POST /"+org.String()+"/"+repo.String()+".git/git-receive-pack HTTP/1.1",
			pushHeader("alice", map[string]string{"Host": "x", "Content-Length": "100000"}))
		conn.write(t, []byte(pkt(strings.Repeat("0", 40)+" "+strings.Repeat("a", 40)+" refs/heads/x\x00report-status\n")))
		started := time.Now()
		if tc.trickle {
			for time.Since(started) < tc.bound && len(h.rec.observed()) == 0 {
				if _, err := conn.c.Write([]byte("0")); err != nil {
					break
				}
				// The pause between bytes is spent listening: the server's answer, or its closing of the connection, ends it early.
				if conn.listen(t, 40*time.Millisecond) {
					break
				}
			}
		}
		seen := h.observedAfter(t, 1, tc.bound)
		if seen[0].Outcome != OutcomeTimeout || time.Since(started) > tc.bound {
			t.Errorf("%s: ended as %s after %s, want a timeout within %s", name, seen[0].Outcome, time.Since(started), tc.bound)
		}
		if status, err := conn.status(t, time.Second); err != nil || status != http.StatusOK {
			t.Errorf("%s: the client was not given the answer: %d %v", name, status, err)
		}
	}
}

// floodRunner writes without end to what it is given, as Git does when it has a great deal to send, until it can write no more.
type floodRunner struct {
	ended chan error
}

func (r floodRunner) Run(ctx context.Context, p Process) error {
	chunk := bytes.Repeat([]byte{'x'}, 256<<10)
	for ctx.Err() == nil {
		if _, err := p.Stdout.Write(chunk); err != nil {
			r.ended <- err
			return err
		}
	}
	r.ended <- ctx.Err()
	return ctx.Err()
}

func TestAResponseThatCannotBeWrittenIsEndedByTheIdleTimeAndByTheTotalTimeWhicheverComesFirst(t *testing.T) {
	for name, limits := range map[string]func(*Limits){
		"by idleness":   func(l *Limits) { l.IdleTimeout, l.AdvertiseTimeout = 300*time.Millisecond, time.Hour },
		"by total time": func(l *Limits) { l.IdleTimeout, l.AdvertiseTimeout = time.Hour, 500*time.Millisecond },
	} {
		h := newHarness(t, func(c *Config) { limits(&c.Limits) })
		org, repo := newID(t), newID(t)
		h.repository(org, repo, "main", policy{public: true})
		ended := make(chan error, 1)
		h.storage.git.runner = floodRunner{ended: ended}
		conn := dialRaw(t, h)
		conn.head(t, "GET /"+org.String()+"/"+repo.String()+".git/info/refs?service=git-upload-pack HTTP/1.1", map[string]string{"Host": "x"})
		// The client never reads: the socket's buffers fill and the server's write blocks.
		started := time.Now()
		hold, stopHold := context.WithTimeout(t.Context(), 8*time.Second)
		select {
		case err := <-ended:
			if time.Since(started) > 5*time.Second {
				t.Errorf("%s: the process was ended after %s (%v)", name, time.Since(started), err)
			}
		case <-hold.Done():
			t.Fatalf("%s: a response nobody reads held Git for 8 seconds", name)
		}
		stopHold()
		seen := h.observedAfter(t, 1, 3*time.Second)
		if seen[0].Outcome != OutcomeTimeout && seen[0].Outcome != OutcomeError {
			t.Errorf("%s: observed as %s", name, seen[0].Outcome)
		}
	}
}

func TestAGateThatBlocksIsEndedByTheRequestsTimeWhetherOrNotItHeedsItsContext(t *testing.T) {
	for name, gate := range map[string]func(release chan struct{}, sawEnd *atomic.Bool) ctxGate{
		"a gate that heeds its context": func(_ chan struct{}, sawEnd *atomic.Bool) ctxGate {
			return func(ctx context.Context, _ Push) error {
				<-ctx.Done()
				sawEnd.Store(true)
				return ctx.Err()
			}
		},
		"a gate that does not": func(release chan struct{}, _ *atomic.Bool) ctxGate {
			return func(context.Context, Push) error {
				<-release
				return nil
			}
		},
	} {
		release := make(chan struct{})
		var sawEnd atomic.Bool
		h := newHarness(t, func(c *Config) {
			c.Limits.MaxDuration = 400 * time.Millisecond
			c.Gate = gate(release, &sawEnd)
		})
		org, repo := newID(t), newID(t)
		h.repository(org, repo, "main", policy{writers: people("alice")})
		alice := h.client("alice")
		work := alice.workdir(h.url(org, repo))
		id := alice.commit(work, "a", "a", "one")
		started := time.Now()
		status, body, err := h.try(t, "POST", h.url(org, repo)+"/git-receive-pack", pushHeader("alice", nil),
			bytes.NewReader(pushBody(t, alice, work, pushCommand{zeroID, id, "refs/heads/main", "report-status"})))
		if err != nil || status != http.StatusOK || !strings.Contains(body, "took longer") || time.Since(started) > 4*time.Second {
			t.Errorf("%s: answered %d %q (%v) after %s, want a timeout in words within seconds", name, status, body, err, time.Since(started))
		}
		if seen := h.observedAfter(t, 1, time.Second); seen[0].Outcome != OutcomeTimeout {
			t.Errorf("%s: observed as %s", name, seen[0].Outcome)
		}
		if name == "a gate that heeds its context" && !sawEnd.Load() {
			t.Errorf("%s: the gate was not told its time was over", name)
		}
		if refs := h.refsOf(t, org, repo); refs != "" {
			t.Errorf("%s: a push the gate never answered moved refs:\n%s", name, refs)
		}
		close(release)
	}
}

// slowAuth is an Authorizer that does not answer.
type slowAuth struct {
	heed    bool
	release chan struct{}
}

func (a slowAuth) Authorize(ctx context.Context, _ Access) (Decision, error) {
	if a.heed {
		<-ctx.Done()
		return Decision{}, ctx.Err()
	}
	<-a.release
	return Decision{Verdict: Allow}, nil
}

func TestAnAuthorizerThatBlocksCannotHoldARequestPastItsTime(t *testing.T) {
	for _, heed := range []bool{true, false} {
		release := make(chan struct{})
		h := newHarness(t, func(c *Config) {
			c.Limits.AdvertiseTimeout = 300 * time.Millisecond
			c.Authorizer = slowAuth{heed: heed, release: release}
		})
		org, repo := newID(t), newID(t)
		started := time.Now()
		status, _, body := h.raw(t, "GET", h.url(org, repo)+"/info/refs?service=git-upload-pack", nil, nil)
		if status != http.StatusGatewayTimeout || !strings.Contains(body, "took longer") || time.Since(started) > 3*time.Second {
			t.Errorf("heed=%v: answered %d %q after %s", heed, status, body, time.Since(started))
		}
		if seen := h.observedAfter(t, 1, time.Second); seen[0].Outcome != OutcomeTimeout {
			t.Errorf("heed=%v: observed as %s", heed, seen[0].Outcome)
		}
		close(release)
	}
}

func TestADeleteEndsARequestThatIsRunningGitOnTheRepository(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{public: true})
	started := make(chan struct{}, 1)
	h.storage.git.runner = notifyingHang{started: started}
	done := make(chan int, 1)
	go func() {
		status, _, _ := h.raw(t, "GET", h.url(org, repo)+"/info/refs?service=git-upload-pack", nil, nil)
		done <- status
	}()
	<-started
	begun := time.Now()
	if err := h.storage.Delete(t.Context(), org, repo); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(begun); took > 5*time.Second {
		t.Fatalf("Delete took %s: it waited for a request that had hours left", took)
	}
	if status := <-done; status != http.StatusNotFound {
		t.Fatalf("the request whose repository was deleted was answered %d, want 404", status)
	}
	if seen := h.observedAfter(t, 1, time.Second); seen[0].Outcome != OutcomeNotFound {
		t.Fatalf("observed as %s", seen[0].Outcome)
	}
}

type notifyingHang struct{ started chan struct{} }

func (r notifyingHang) Run(ctx context.Context, _ Process) error {
	r.started <- struct{}{}
	<-ctx.Done()
	return context.Cause(ctx)
}

func TestARefusedHTTP1RequestDoesNotWaitForItsUnsentBody(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	conn := dialRaw(t, h)
	conn.head(t, "POST /"+org.String()+"/"+repo.String()+".git/git-receive-pack HTTP/1.1", map[string]string{
		"Host": "x", "Content-Type": "application/x-git-receive-pack-request", "Content-Length": "100000",
	})
	// The request is refused without an authorizer allowing it, and none of its declared body ever arrives.
	if err := conn.c.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(conn.r, &http.Request{Method: http.MethodPost})
	if err != nil {
		t.Fatalf("the refusal waited for the body that was withheld: %v", err)
	}
	_, readErr := io.Copy(io.Discard, res.Body)
	closeErr := res.Body.Close()
	if err = errors.Join(readErr, closeErr); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusUnauthorized || !res.Close {
		t.Fatalf("answered %d with Close=%v, want 401 and the connection closed", res.StatusCode, res.Close)
	}
	var one [1]byte
	if n, err := conn.c.Read(one[:]); n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("after the refusal, read (%d, %v), want EOF so net/http did not remain in its final body drain", n, err)
	}
}

func TestACutShortAnswerIsAnErrorToAClientOverHTTP1AndHTTP2Alike(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		h := newHarness(t, func(c *Config) { c.Limits.MaxFetchBytes = 4 << 10 })
		org, repo := newID(t), newID(t)
		h.repository(org, repo, "main", policy{public: true, writers: people("alice")})
		alice := h.client("alice")
		work := alice.workdir(h.url(org, repo))
		alice.commit(work, "a", "a", "one")
		alice.must(work, "push", "--quiet", "origin", "main")

		srv := httptest.NewUnstartedServer(h.srv)
		srv.EnableHTTP2 = h2
		if h2 {
			srv.StartTLS()
		} else {
			srv.Start()
		}
		t.Cleanup(srv.Close)
		client := srv.Client()
		request := pkt("command=ls-refs\n") + pkt("object-format=sha1\n") + "0001" + pkt("ref-prefix refs/\n") + "0000"
		body := io.MultiReader(strings.NewReader(request), bytes.NewReader(bytes.Repeat([]byte{'x'}, 8<<10)))
		req, err := http.NewRequestWithContext(t.Context(), "POST", srv.URL+"/"+org.String()+"/"+repo.String()+".git/git-upload-pack", body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-git-upload-pack-request")
		req.Header.Set("Git-Protocol", "version=2")
		res, err := client.Do(req)
		if err == nil {
			if h2 && res.ProtoMajor != 2 {
				t.Fatalf("the test was meant to speak HTTP/2 and spoke %s", res.Proto)
			}
			_, err = io.ReadAll(res.Body)
			err = errors.Join(err, res.Body.Close())
		}
		if err == nil {
			t.Errorf("http2=%v: an answer to a request that was not valid to its end looked complete to the client", h2)
		}
		seen := h.observedAfter(t, 1, 2*time.Second)
		if last := seen[len(seen)-1]; last.Outcome != OutcomeTooLarge {
			t.Errorf("http2=%v: observed as %s", h2, last.Outcome)
		}
	}
}
