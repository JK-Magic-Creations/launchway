package role

import (
	"context"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A push Git has acknowledged is told to the Notifier on the audit life, which outlives the server's own: the server stopping while
// the notice is being written does not cancel it.
func TestAnAcknowledgedPushIsStillRecordedWhenTheServerStopsWhileItsNoticeIsWritten(t *testing.T) {
	life, stop := context.WithCancel(t.Context())
	audit, endAudit := context.WithCancel(t.Context())
	defer endAudit()
	entered, release := make(chan struct{}), make(chan struct{})
	var written atomic.Bool
	h := newHarness(t, func(c *Config) {
		c.Context, c.AuditContext = life, audit
		c.Notifier = auditNotifier(func(ctx context.Context, _ PushResult) error {
			close(entered)
			<-release
			written.Store(ctx.Err() == nil)
			return ctx.Err()
		})
	})
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	h.storage.git.runner = auditRunner(func(_ context.Context, p Process) error {
		_, err := io.WriteString(p.Stdout, pkt("unpack ok\n")+pkt("ok refs/heads/main\n")+"0000")
		return err
	})
	body := commandPacket(zeroID, strings.Repeat("a", 40), "refs/heads/main", "report-status") + "0000"
	answer := make(chan error, 1)
	go func() {
		_, _, err := h.try(t, "POST", h.url(org, repo)+"/git-receive-pack", pushHeader("alice", nil), strings.NewReader(body))
		answer <- err
	}()
	<-entered
	stop() // the server's life ends while the record of the acknowledged push is still being written
	close(release)
	if err := <-answer; err != nil {
		t.Logf("the answer to the push was cut: %v", err) // the stop may end the connection; the record is what matters
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := h.srv.Wait(ctx); err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if !written.Load() {
		t.Fatal("the stop of the server canceled the record of a push Git had acknowledged")
	}
	checkNoAudit(t, h.srv)
}

// With no audit life given, the notice keeps the server's own life, as it did before the audit life existed.
func TestWithoutAnAuditLifeTheNoticeEndsWithTheServer(t *testing.T) {
	life, stop := context.WithCancel(t.Context())
	h := newHarness(t, func(c *Config) { c.Context = life })
	if h.srv.auditLife != life {
		t.Fatal("the audit life is not the server's own when none was given")
	}
	stop()
}

// A notifier that never returns, and ignores its context, holds the push handler no longer than the notice's own bound.
func TestANotifierThatNeverReturnsReleasesThePushHandlerAtTheNoticeBound(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	h := newHarness(t, func(c *Config) {
		c.Notifier = auditNotifier(func(context.Context, PushResult) error {
			close(entered)
			<-release // ignores its context
			return nil
		})
	})
	defer close(release)
	h.srv.noticeTimeout = 100 * time.Millisecond
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	h.storage.git.runner = auditRunner(func(_ context.Context, p Process) error {
		_, err := io.WriteString(p.Stdout, pkt("unpack ok\n")+pkt("ok refs/heads/main\n")+"0000")
		return err
	})
	body := commandPacket(zeroID, strings.Repeat("a", 40), "refs/heads/main", "report-status") + "0000"
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		if _, _, err := h.try(t, "POST", h.url(org, repo)+"/git-receive-pack", pushHeader("alice", nil), strings.NewReader(body)); err != nil {
			t.Errorf("the push: %v", err)
		}
	}()
	<-entered
	limit, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	select {
	case <-answered:
	case <-limit.Done():
		t.Fatal("a notifier that never returns held the push handler past the notice's bound")
	}
}
