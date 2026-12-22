package git_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// mayDefault answers who holds the right to push to the default branch, and keeps what was asked.
func (w *judgeWorld) mayDefault(holds bool, err error) *[]string {
	asked := &[]string{}
	w.h.SetHoldsForTest(func(_ context.Context, _ entry.Actor, _, permission string) (bool, error) {
		*asked = append(*asked, permission)
		return holds, err
	})
	return asked
}

func (w *judgeWorld) openDefault(t *testing.T, p git.DefaultPush) {
	t.Helper()
	w.do(t, uuid.New(), false, func(ctx context.Context, u *work.Unit) error {
		r, _, err := w.h.Find(ctx, u, "shop")
		if err != nil {
			return err
		}
		r, err = w.h.SetDefaultPush(ctx, u, w.repo, r.Version, p)
		if err == nil && r.DefaultPush != p {
			t.Errorf("the default branch is %q, want %q", r.DefaultPush, p)
		}
		return err
	})
}

// The default branch asks for a right of its own, for a move, for the making of it and for its deletion, and the refusal says what to do
// instead. Every other ref, one with a name that only looks like it included, does not ask. One push that names it is refused whole.
func TestTheDefaultBranchAsksForARightOfItsOwn(t *testing.T) {
	w := newJudgeWorld(t)
	asked := w.mayDefault(false, nil)
	person := uuid.New()
	for what, changes := range map[string][]api.RefChange{
		"a move": {update("refs/heads/trunk")}, "the making": {make1("refs/heads/trunk")}, "the deletion": {del("refs/heads/trunk")},
		"a move beside another branch": {update("refs/heads/topic"), update("refs/heads/trunk")},
	} {
		_, err := w.judge(t, person, changes...)
		said := refused(t, err)
		for _, words := range []string{"refs/heads/trunk: it is the default branch", "Push another branch", "open a pull request", "nothing was changed"} {
			if !strings.Contains(said, words) {
				t.Errorf("%s: the refusal does not say %q:\n%s", what, words, said)
			}
		}
		if strings.Contains(said, "refs/heads/topic:") {
			t.Errorf("%s: the refusal names a branch that is free:\n%s", what, said)
		}
	}
	if len(*asked) != 4 || slices.ContainsFunc(*asked, func(p string) bool { return p != "git.push_default" }) {
		t.Errorf("asked %v", *asked)
	}
	*asked = nil
	if _, err := w.judge(t, person, update("refs/heads/topic"), make1("refs/heads/trunk/a"), make1("refs/heads/Trunk"), make1("refs/tags/trunk")); err != nil {
		t.Errorf("refs that are not the default branch: %v", err)
	}
	if len(*asked) != 0 {
		t.Errorf("a push that leaves the default branch alone asked %v", *asked)
	}
}

// Who holds the right pushes, and is held to the rules of the refs all the same. One a rule lets bypass it holds no more of the default
// branch for that.
func TestTheRightToTheDefaultBranchAndTheRulesHoldEachOnItsOwn(t *testing.T) {
	w := newJudgeWorld(t)
	person := uuid.New()
	w.rule(t, false, git.RefRuleSettings{Pattern: "refs/heads/tr*", AllowDelete: true, AllowForce: true, AllowCreate: true, Bypass: []uuid.UUID{person}, BypassReason: "the release manager"})
	w.mayDefault(true, nil)
	if _, err := w.judge(t, person, update("refs/heads/trunk")); err != nil {
		t.Errorf("one who holds the right and bypasses the rule: %v", err)
	}
	_, err := w.judge(t, uuid.New(), update("refs/heads/trunk"))
	if said := refused(t, err); !strings.Contains(said, "pushed to directly") || strings.Contains(said, "it is the default branch") {
		t.Errorf("one who holds the right and breaks the rule: %s", said)
	}
	w.mayDefault(false, nil)
	_, err = w.judge(t, person, update("refs/heads/trunk"))
	if said := refused(t, err); !strings.Contains(said, "it is the default branch") {
		t.Errorf("one who bypasses the rule without the right: %s", said)
	}
}

// When nobody can say who may push there, the push is refused with no words of the rules: it is never allowed.
func TestARightToTheDefaultBranchThatCannotBeReadRefusesThePush(t *testing.T) {
	w := newJudgeWorld(t)
	w.mayDefault(true, errors.New("no answer"))
	_, err := w.judge(t, uuid.New(), update("refs/heads/trunk"))
	var r *api.RefusedPush
	if err == nil || errors.As(err, &r) {
		t.Errorf("answered %v", err)
	}
	w.h.SetHoldsForTest(nil)
	if _, err = w.judge(t, uuid.New(), update("refs/heads/trunk")); err == nil {
		t.Error("a module with no way to ask let the push through")
	}
}

// An Owner opens the default branch to everyone who may push and restricts it again: each change is on the trail once, and the next push is
// judged by it.
func TestAnOpenDefaultBranchTakesThePushOfEveryoneWhoMayPush(t *testing.T) {
	w := newJudgeWorld(t)
	w.mayDefault(false, nil)
	person := uuid.New()
	w.openDefault(t, git.DefaultPushOpen)
	w.openDefault(t, git.DefaultPushOpen)
	if _, err := w.judge(t, person, update("refs/heads/trunk")); err != nil {
		t.Errorf("a push to an open default branch: %v", err)
	}
	if _, err := w.judge(t, person, del("refs/heads/trunk")); err == nil {
		t.Error("an open default branch may be deleted, though its rule forbids it")
	}
	w.openDefault(t, git.DefaultPushRestricted)
	if _, err := w.judge(t, person, update("refs/heads/trunk")); err == nil {
		t.Error("a push was taken after the default branch was restricted again")
	}
	n := 0
	for _, e := range w.rec.Entries() {
		if e.Kind == git.KindDefaultPushChanged {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d changes on the trail, want 2", n)
	}
}
