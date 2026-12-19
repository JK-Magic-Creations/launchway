package role

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type auditRunner func(context.Context, Process) error

func (r auditRunner) Run(ctx context.Context, p Process) error { return r(ctx, p) }

type auditNotifier func(context.Context, PushResult) error

func (n auditNotifier) PushReceived(ctx context.Context, p PushResult) error { return n(ctx, p) }

func checkNoAudit(t *testing.T, s *Server) {
	t.Helper()
	s.audits.mu.Lock()
	defer s.audits.mu.Unlock()
	if s.audits.n != 0 {
		t.Fatalf("after completion, %d audit reservations remain", s.audits.n)
	}
}

// auditModeNotifier is the notifier of one mode of the capacity test: it reports every notice and fails or panics as the mode says.
func auditModeNotifier(mode string, called chan<- PushResult) Notifier {
	return auditNotifier(func(_ context.Context, p PushResult) error {
		called <- p
		switch mode {
		case "callback error":
			return errors.New(mode)
		case "callback panic":
			panic(mode)
		}
		return nil
	})
}

// auditModeRunner is Git's side of one mode: with the push past authorization and the final decision check, it occupies the last
// generic callback slot until the push finishes, then reports an acknowledgment or a refusal.
func auditModeRunner(h *harness, mode string) auditRunner {
	return func(_ context.Context, p Process) error {
		if !h.srv.callbacks.begin(h.srv.stopped, 1) {
			return errors.New("could not fill generic callback capacity")
		}
		line := "ok refs/heads/main\n"
		if mode == "refused" {
			line = "ng refs/heads/main refused\n"
		}
		_, err := io.WriteString(p.Stdout, pkt("unpack ok\n")+pkt(line)+"0000")
		return err
	}
}

// checkAuditMode checks the notices a mode must have produced: none for a refusal or without a notifier, one acknowledged one
// otherwise, and the failure of a failing callback in the log.
func checkAuditMode(t *testing.T, mode string, called <-chan PushResult, logs string) {
	t.Helper()
	switch {
	case mode == "refused" || mode == "no notifier":
		if len(called) != 0 {
			t.Fatal("unexpected callback")
		}
	case len(called) != 1 || (<-called).State != PushDone:
		t.Fatal("missing, repeated or incorrect audit despite reservation")
	}
	if strings.HasPrefix(mode, "callback ") && !strings.Contains(logs, mode) {
		t.Fatalf("missing callback failure in log: %s", logs)
	}
}

func TestAuditAfterAdmissionDoesNotNeedGenericCallbackCapacity(t *testing.T) {
	for _, mode := range []string{"ack", "refused", "no notifier", "callback error", "callback panic"} {
		t.Run(mode, func(t *testing.T) {
			called := make(chan PushResult, 2)
			var logs strings.Builder
			h := newHarness(t, func(c *Config) {
				c.Limits.MaxConcurrent, c.Limits.MaxPending = 1, 1
				c.Logger = slog.New(slog.NewTextHandler(&logs, nil))
				c.Notifier = auditModeNotifier(mode, called)
				if mode == "no notifier" {
					c.Notifier = nil
				}
			})
			org, repo := newID(t), newID(t)
			h.repository(org, repo, "main", policy{writers: people("alice")})
			h.storage.git.runner = auditModeRunner(h, mode)
			body := commandPacket(zeroID, strings.Repeat("a", 40), "refs/heads/main", "report-status") + "0000"
			status, _, answer := h.raw(t, "POST", h.url(org, repo)+"/git-receive-pack", pushHeader("alice", nil), []byte(body))
			if status != http.StatusOK || !strings.Contains(answer, "unpack ok") {
				t.Fatalf("runner did not report: %d %q", status, answer)
			}
			h.srv.callbacks.done()
			checkAuditMode(t, mode, called, logs.String())
			checkNoAudit(t, h.srv)
		})
	}
}

// busyRefusal holds a push whose audit life ends while its notice is outstanding, and checks that a second push is refused before Git
// with the protocol's own busy answer and leaves nothing staged. It returns the job, to be released by the caller.
func busyRefusal(t *testing.T, h *harness, j *pushJob, entered <-chan struct{}, endAudit context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("the notifier did not start")
	}
	endAudit()
	select {
	case <-j.done:
	case <-ctx.Done():
		t.Fatal("the job did not finish its bounded wait")
	}
	before := len(h.runner.processes())
	body := commandPacket(zeroID, strings.Repeat("a", 40), "refs/heads/main", "report-status side-band-64k") + "0000"
	status, head, answer := h.raw(t, "POST", h.url(j.c.req.org, j.c.req.repo)+"/git-receive-pack", pushHeader("alice", nil), []byte(body))
	if status != http.StatusOK || head.Get("Retry-After") == "" || !strings.Contains(answer, "\x03") || !strings.Contains(answer, "Try again") {
		t.Fatalf("missing protocol-aware busy refusal: %d %v %q", status, head, answer)
	}
	if len(h.runner.processes()) != before {
		t.Fatal("busy push reached the runner")
	}
	if entries, err := os.ReadDir(filepath.Join(h.storage.root, ".staging")); err != nil || len(entries) != 0 {
		t.Fatalf("busy refusal left staged files: %v (%v)", entries, err)
	}
}

func TestOutstandingAuditRefusesHeldPushBeforeGitAndIsDrainedByWait(t *testing.T) {
	life, stop := context.WithCancel(t.Context())
	defer stop()
	audit, endAudit := context.WithCancel(t.Context())
	defer endAudit()
	h := newHarness(t, func(c *Config) {
		c.Context, c.AuditContext, c.Notifier = life, audit, nil
		c.Limits.MaxConcurrent = 1
	})
	j := heldTestJob(t, h)
	h.runner.inner = auditRunner(func(context.Context, Process) error { return nil })
	release := make(chan struct{})
	defer close(release)
	entered := make(chan struct{})
	j.c.notify = auditNotifier(func(context.Context, PushResult) error {
		close(entered)
		<-release
		return nil
	})
	// End the audit life while the notice is outstanding, without changing the real timeout or stopping admission.
	ctx, cancelWait := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancelWait()
	go h.srv.runJob(t.Context(), j)
	busyRefusal(t, h, j, entered, endAudit)
	stop()
	for _, w := range h.srv.workers {
		if err := w.Wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.srv.requests.wait(ctx); err != nil {
		t.Fatal(err)
	}
	short, cancelShort := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancelShort()
	if err := h.srv.Wait(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Wait with only the outstanding notifier returned %v", err)
	}
	release <- struct{}{}
	if err := h.srv.Wait(ctx); err != nil {
		t.Fatalf("Wait after notifier returned: %v", err)
	}
	checkNoAudit(t, h.srv)
}

func TestExpiredHeldPushReleasesUnusedAuditReservation(t *testing.T) {
	h := newHarness(t)
	w := &respWriter{ResponseWriter: httptest.NewRecorder()}
	j := &pushJob{w: w, done: make(chan struct{}), c: &call{req: request{service: receivePack}, rc: http.NewResponseController(w)}, audit: &h.srv.audits}
	if !j.audit.begin(h.srv.stopped, 1) {
		t.Fatal("could not reserve an audit")
	}
	h.srv.runJob(t.Context(), j)
	if j.c.outcome != OutcomeTimeout || len(h.rec.received()) != 0 {
		t.Fatalf("expired job outcome %s, notices %v", j.c.outcome, h.rec.received())
	}
	checkNoAudit(t, h.srv)
}
