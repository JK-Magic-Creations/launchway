package role

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

func TestShutdownDuringStagingEndsTheRequestBeforeWaitReturns(t *testing.T) {
	life, stop := context.WithCancel(t.Context())
	h := newHarness(t, func(c *Config) {
		c.Context = life
		c.Limits.IdleTimeout, c.Limits.MaxDuration = time.Hour, time.Hour
	})
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	conn := dialRaw(t, h)
	conn.head(t, "POST /"+org.String()+"/"+repo.String()+".git/git-receive-pack HTTP/1.1",
		pushHeader("alice", map[string]string{"Host": "x", "Content-Length": "100000"}))
	conn.write(t, []byte(pkt(strings.Repeat("0", 40)+" "+strings.Repeat("a", 40)+" refs/heads/main\x00report-status\n")+"0000"))
	// The complete command list has been accepted and the file exists; the rest of its declared body is deliberately withheld.
	waitForStagingFile(t, h)
	stop()
	waitCtx, cancelWait := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancelWait()
	if err := h.srv.Wait(waitCtx); err != nil {
		t.Fatalf("Wait during a staged request: %v", err)
	}
	if status, err := conn.status(t, time.Second); err != nil || status != http.StatusServiceUnavailable {
		t.Fatalf("the staged request after shutdown was answered %d, %v; want 503", status, err)
	}
	if entries, err := os.ReadDir(filepath.Join(h.storage.root, ".staging")); err != nil || len(entries) != 0 {
		t.Fatalf("%d staged files remain after Wait (%v)", len(entries), err)
	}
}

func waitForStagingFile(t *testing.T, h *harness) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	staged := false
	var readErr error
	err := wait.Every(ctx, time.Millisecond, func(context.Context) {
		var entries []os.DirEntry
		entries, readErr = os.ReadDir(filepath.Join(h.storage.root, ".staging"))
		if readErr != nil || len(entries) == 1 {
			staged = readErr == nil
			cancel()
		}
	})
	if !staged {
		t.Fatalf("the request never reached staging: %v (%v)", err, readErr)
	}
}

// ignoringAuth deliberately remains after its context ends, so its actual exit can be counted.
type ignoringAuth struct {
	calls   atomic.Int64
	release chan struct{}
}

func (a *ignoringAuth) Authorize(context.Context, Access) (Decision, error) {
	a.calls.Add(1)
	<-a.release
	return Decision{Verdict: Allow}, nil
}

func TestAnAbandonedCallbackStaysCountedAndBoundedUntilItExits(t *testing.T) {
	life, stop := context.WithCancel(t.Context())
	auth := &ignoringAuth{release: make(chan struct{})}
	h := newHarness(t, func(c *Config) {
		c.Context, c.Authorizer = life, auth
		c.Limits.MaxPending = 1
		c.Limits.AdvertiseTimeout = 100 * time.Millisecond
	})
	org, repo := newID(t), newID(t)
	url := h.url(org, repo) + "/info/refs?service=git-upload-pack"
	if status, _, _ := h.raw(t, "GET", url, nil, nil); status != http.StatusGatewayTimeout {
		t.Fatalf("the first blocked authorizer was answered %d, want 504", status)
	}
	status, _, _ := h.raw(t, "GET", url, nil, nil)
	if status != http.StatusServiceUnavailable || auth.calls.Load() != 1 {
		t.Fatalf("a second callback was admitted while one was abandoned: status %d, calls %d", status, auth.calls.Load())
	}
	stop()
	short, cancelShort := context.WithTimeout(t.Context(), 30*time.Millisecond)
	err := h.srv.Wait(short)
	cancelShort()
	if !errors.Is(err, context.DeadlineExceeded) {
		close(auth.release)
		t.Fatalf("Wait returned %v while the callback was still running, want a bounded wait", err)
	}
	close(auth.release)
	waitCtx, cancelWait := context.WithTimeout(t.Context(), time.Second)
	defer cancelWait()
	if err = h.srv.Wait(waitCtx); err != nil {
		t.Fatalf("Wait after the callback actually returned: %v", err)
	}
}

func TestDeletingARepositoryStopsItsBlockedGate(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	cause := make(chan error, 1)
	h := newHarness(t, func(c *Config) {
		c.Gate = ctxGate(func(ctx context.Context, _ Push) error {
			close(entered)
			select {
			case <-ctx.Done():
				cause <- context.Cause(ctx)
				return ctx.Err()
			case <-release:
				return nil
			}
		})
	})
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	id := alice.commit(work, "a", "a", "one")
	answer := make(chan error, 1)
	go func() {
		_, _, err := h.try(t, "POST", h.url(org, repo)+"/git-receive-pack", pushHeader("alice", nil),
			bytes.NewReader(pushBody(t, alice, work, pushCommand{zeroID, id, "refs/heads/main", "report-status"})))
		answer <- err
	}()
	<-entered
	deleteCtx, cancelDelete := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancelDelete()
	deleted := make(chan error, 1)
	go func() { deleted <- h.storage.Delete(deleteCtx, org, repo) }()
	gateWait, cancelGateWait := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancelGateWait()
	select {
	case err := <-cause:
		if !errors.Is(err, errDeleted) {
			t.Fatalf("the Gate ended with %v, want errDeleted", err)
		}
	case <-gateWait.Done():
		close(release)
		if err := <-answer; err != nil {
			t.Error(err)
		}
		if err := <-deleted; err != nil {
			t.Error(err)
		}
		t.Fatal("deleting the repository did not cancel the Gate's receive-stage context")
	}
	if err := <-deleted; err != nil {
		t.Fatal(err)
	}
	if err := <-answer; err != nil {
		t.Fatal(err)
	}
}
