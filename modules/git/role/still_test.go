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
			stop := watchAccess(ctx, cancel, slog.New(slog.DiscardHandler), clk, pacer, accessWatch(), func(context.Context) error {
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

// A judgement that is slow to come ends no push, and one that never comes ends it in words that say so. It is asked for no sooner after a failure.
func TestAPushIsNotEndedByAJudgementThatIsSlow(t *testing.T) {
	if judgeTimeout <= 4*accessTimeout || judgeKept < 2*judgeTimeout {
		t.Errorf("a judgement may take %s, and a push goes on for %s without one", judgeTimeout, judgeKept)
	}
	for name, c := range map[string]struct {
		answer error
		ended  bool
	}{"slow": {nil, false}, "never": {errors.New("the database is away"), true}} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancelCause(t.Context())
			defer cancel(nil)
			asked := make(chan time.Duration, 1)
			pacer, clk := wait.NewFakePacer(), clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
			start := time.Now()
			stop := watchAccess(ctx, cancel, slog.New(slog.DiscardHandler), clk, pacer, rulesWatch(), func(ask context.Context) error {
				until, _ := ask.Deadline()
				asked <- until.Sub(start)
				return c.answer
			})
			defer stop()
			for pacer.Beats() == 0 {
				runtime.Gosched()
			}
			for passed := time.Duration(0); passed <= judgeKept && ctx.Err() == nil; passed += judgeEvery {
				clk.Advance(judgeEvery - accessEvery)
				pacer.Advance(judgeEvery - accessEvery)
				if len(asked) > 0 {
					t.Fatal("it was asked for before its time")
				}
				clk.Advance(accessEvery)
				pacer.Advance(accessEvery)
				select {
				case left := <-asked:
					if left < judgeTimeout {
						t.Fatalf("the judgement had %s", left)
					}
				case <-ctx.Done():
				}
			}
			if c.ended {
				<-ctx.Done()
			}
			var why *Refusal
			if got := errors.As(context.Cause(ctx), &why); got != c.ended || got && why.Message != msgRulesUnread {
				t.Errorf("ended with %v", context.Cause(ctx))
			}
		})
	}
}
