package role

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// judging puts the judge to every push the harness's authorizer allows.
func (h *harness) judging(j Judge) {
	h.auth.mu.Lock()
	defer h.auth.mu.Unlock()
	h.auth.judge = j
}

// A judge that refuses a push refuses it whole, before Git runs, in the words the judge gave, and nothing moves.
func TestAPushTheJudgeRefusesMovesNothingAndTheWordsAreShown(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "README", "one\n", "first")
	alice.must(work, "push", "--quiet", "origin", "main")
	h.judging(func(_ context.Context, p Push) (Plan, error) {
		for _, u := range p.Updates {
			if u.Ref == "refs/heads/side" {
				return Plan{}, &Refusal{Message: "the rule of side forbids this push"}
			}
		}
		return Plan{}, nil
	})
	out, err := alice.run(work, "push", "origin", "main:side")
	if err == nil || !strings.Contains(out, "the rule of side forbids this push") {
		t.Fatalf("the push was not refused in the judge's words: %v\n%s", err, out)
	}
	if seen := lastObservation(t, h); seen.Outcome != OutcomeRefused {
		t.Fatalf("the refusal was observed as %+v", seen)
	}
	if refs := alice.must(work, "ls-remote", "origin", "refs/heads/side"); refs != "" {
		t.Fatalf("the refused push moved a ref: %s", refs)
	}
	alice.must(work, "push", "--quiet", "origin", "main:other")
}

// A judge that cannot judge refuses the push without saying why: the push is never allowed because the rules could not be read.
func TestAPushIsRefusedWhenTheJudgeCannotJudge(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "README", "one\n", "first")
	h.judging(func(context.Context, Push) (Plan, error) { return Plan{}, errors.New("the rules are unreadable") })
	out, err := alice.run(work, "push", "origin", "main")
	if err == nil || strings.Contains(out, "unreadable") {
		t.Fatalf("the push was not refused without the reason: %v\n%s", err, out)
	}
	if seen := lastObservation(t, h); seen.Outcome != OutcomeError || seen.Status != http.StatusServiceUnavailable {
		t.Fatalf("the failure to judge was observed as %+v", seen)
	}
	if refs := alice.must(work, "ls-remote", "origin", "refs/heads/main"); refs != "" {
		t.Fatalf("a push moved a ref although the rules could not be read: %s", refs)
	}
}

// A plan that denies non-fast-forward updates makes Git refuse a forced update of any ref of the push, inside its receive; without the plan
// the same forced update of the same ref is taken.
func TestAPlanThatDeniesNonFastForwardRefusesAForcedUpdateInsideGit(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	first := alice.commit(work, "README", "one\n", "first")
	alice.must(work, "push", "--quiet", "origin", "main", "main:side")
	alice.must(work, "commit", "--amend", "--quiet", "-m", "rewritten")
	rewritten := strings.TrimSpace(alice.must(work, "rev-parse", "HEAD"))

	h.judging(func(context.Context, Push) (Plan, error) { return Plan{DenyNonFastForward: true}, nil })
	if _, err := alice.run(work, "push", "--quiet", "--force", "origin", "HEAD:refs/heads/side"); err == nil {
		t.Fatal("a forced update was taken although the plan denied it")
	}
	if refs := alice.must(work, "ls-remote", "origin", "refs/heads/side"); !strings.HasPrefix(refs, first) {
		t.Fatalf("side moved: %s", refs)
	}
	h.judging(func(context.Context, Push) (Plan, error) { return Plan{}, nil })
	alice.must(work, "push", "--quiet", "--force", "origin", "HEAD:refs/heads/side")
	if refs := alice.must(work, "ls-remote", "origin", "refs/heads/side"); !strings.HasPrefix(refs, rewritten) {
		t.Fatalf("side did not take the forced update: %s", refs)
	}
}
