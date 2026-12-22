package role

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// A transfer that never ends by itself is ended once its caller's access has: over HTTPS and over SSH, a clone and a push alike.
func TestATransferIsEndedWhenItsCallersAccessEnds(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{readers: people("alice", ""), writers: people("alice", "")})
	h.auth.still = func(context.Context) error { return ErrAccessEnded }
	h.storage.git.runner = hangRunner{}
	status, _, body := h.raw(t, "GET", h.url(org, repo)+"/info/refs?service=git-upload-pack", map[string]string{"Authorization": "Basic " + basic("alice")}, nil)
	if status != http.StatusForbidden || !strings.Contains(body, msgAccessEnded) {
		t.Errorf("over HTTPS: %d %q", status, body)
	}
	for _, service := range []string{"git-upload-pack", "git-receive-pack"} {
		if code, _, said := h.sshRun(service, org, repo, "", nil); code != 1 || !strings.Contains(said, msgAccessEnded) {
			t.Errorf("%s over SSH: %d %q", service, code, said)
		}
	}
	for _, o := range h.rec.observed() {
		if o.Outcome != OutcomeDenied {
			t.Errorf("a transfer was observed as %q", o.Outcome)
		}
	}
}

func TestTheAccessWatchForgivesAnAnswerThatDoesNotComeForAWhileOnly(t *testing.T) {
	unread := errors.New("the database is away")
	soon := int((accessKept - accessSpread) / accessEvery) // questions before the first transfer may be ended
	for name, c := range map[string]struct {
		answers func(ask int) error
		beats   int
		ended   bool
	}{
		"access goes on":                     {func(int) error { return nil }, 30, false},
		"no answer for a while":              {func(ask int) error { return map[bool]error{true: nil, false: unread}[ask%soon == 0] }, 5 * soon, false},
		"no answer for too long":             {func(int) error { return unread }, int(accessKept / accessEvery), true},
		"access ends after it could be read": {func(ask int) error { return map[bool]error{true: ErrAccessEnded}[ask == 3] }, 3, true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			asks := 0
			asked := make(chan struct{})
			pacer, clk := wait.NewFakePacer(), clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
			stop := watchAccess(ctx, cancel, slog.New(slog.DiscardHandler), clk, pacer, func(context.Context) error {
				asks++
				defer func() {
					select {
					case asked <- struct{}{}:
					case <-ctx.Done():
					}
				}()
				return c.answers(asks)
			})
			for pacer.Beats() == 0 {
				runtime.Gosched()
			}
			for beat := 1; beat <= c.beats; beat++ {
				if ctx.Err() != nil {
					if !c.ended || c.beats > soon && beat <= soon {
						t.Fatalf("the transfer was ended before answer %d", beat)
					}
					break
				}
				clk.Advance(accessEvery)
				pacer.Advance(accessEvery)
				select {
				case <-asked:
				case <-ctx.Done():
				}
			}
			if c.ended {
				<-ctx.Done()
			}
			stop()
			if got := errors.Is(context.Cause(ctx), ErrAccessEnded); got != c.ended {
				t.Errorf("ended: %v, want %v", got, c.ended)
			}
		})
	}
}
