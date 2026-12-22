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

// The default branch asks for a right of its own, for a move and for the making of it, and the refusal says what to do
// instead. Every other ref, one with a name that only looks like it included, does not ask. One push that names it is refused whole.
func TestTheDefaultBranchAsksForARightOfItsOwn(t *testing.T) {
	w := newJudgeWorld(t)
	asked := w.mayDefault(false, nil)
	person := uuid.New()
	for what, changes := range map[string][]api.RefChange{
		"a move": {update("refs/heads/trunk")}, "the making": {make1("refs/heads/trunk")},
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
	if len(*asked) != 3 || slices.ContainsFunc(*asked, func(p string) bool { return p != "git.push_default" }) {
		t.Errorf("asked %v", *asked)
	}
	*asked = nil
	if _, err := w.judge(t, person, update("refs/heads/topic"), make1("refs/heads/trunks"), make1("refs/heads/Trunk"), make1("refs/tags/trunk-1"), make1("refs/heads/a/trunk")); err != nil {
		t.Errorf("refs that are not the default branch: %v", err)
	}
	if len(*asked) != 0 {
		t.Errorf("a push that leaves the default branch alone asked %v", *asked)
	}
}

// Nobody deletes the default branch by a push, one who holds the right to it and bypasses every rule included. The words say what to do first.
func TestNobodyDeletesTheDefaultBranch(t *testing.T) {
	w := newJudgeWorld(t)
	person := uuid.New()
	w.rule(t, false, git.RefRuleSettings{Pattern: "refs/heads/tr*", AllowDelete: true, AllowForce: true, AllowCreate: true, Bypass: []uuid.UUID{person}, BypassReason: "the release manager"})
	w.mayDefault(true, nil)
	w.openDefault(t, git.DefaultPushOpen)
	_, err := w.judge(t, person, del("refs/heads/trunk"))
	if said := refused(t, err); !strings.Contains(said, "which is never deleted") || !strings.Contains(said, "Name another branch as the default one first") {
		t.Errorf("the refusal: %s", said)
	}
	if _, err = w.judge(t, person, del("refs/heads/topic")); err != nil {
		t.Errorf("the deletion of another branch: %v", err)
	}
}

// A name that would stand in the place of the default branch, or be taken for it, is made by one who may move the default branch: a branch
// below its name, a tag and a ref of its name. Anyone who may push takes one away.
func TestANameBesideTheDefaultBranchAsksForItsRight(t *testing.T) {
	w := newJudgeWorld(t)
	for _, ref := range []string{"refs/heads/trunk/a", "refs/tags/trunk"} {
		w.mayDefault(false, nil)
		_, err := w.judge(t, uuid.New(), make1(ref))
		if said := refused(t, err); !strings.Contains(said, ref+": the name stands in the way of the default branch") {
			t.Errorf("%s: %s", ref, said)
		}
		w.mayDefault(true, nil)
		if _, err = w.judge(t, uuid.New(), make1(ref)); err != nil {
			t.Errorf("%s, by one who holds the right: %v", ref, err)
		}
	}
	w.mayDefault(false, nil)
	if _, err := w.judge(t, uuid.New(), del("refs/heads/trunk/a")); err != nil {
		t.Errorf("the deletion of a branch in the way: %v", err)
	}
}

// An opened default branch was opened for the branch it was: when another one becomes the default branch it is restricted again, and both are
// on the trail. A change that names no other branch leaves it open.
func TestAnotherDefaultBranchIsRestrictedAgain(t *testing.T) {
	w := newJudgeWorld(t)
	w.mayDefault(false, nil)
	w.openDefault(t, git.DefaultPushOpen)
	change := func(c git.Change) (r git.Repository) {
		w.do(t, uuid.New(), false, func(ctx context.Context, u *work.Unit) (err error) {
			if r, _, err = w.h.Find(ctx, u, "shop"); err == nil {
				r, err = w.h.Update(ctx, u, w.repo, r.Version, c)
			}
			return err
		})
		return r
	}
	archived, live := true, false
	change(git.Change{Archived: &archived})
	if r := change(git.Change{Archived: &live}); r.DefaultPush != git.DefaultPushOpen {
		t.Errorf("a change of another setting left the default branch %q", r.DefaultPush)
	}
	topic := "topic"
	if r := change(git.Change{DefaultBranch: &topic}); r.DefaultPush != git.DefaultPushRestricted || r.DefaultBranch != topic {
		t.Errorf("the default branch %q is %q", r.DefaultBranch, r.DefaultPush)
	}
	if _, err := w.judge(t, uuid.New(), update("refs/heads/topic")); err == nil {
		t.Error("a push was taken to the new default branch")
	}
	var kinds []entry.Kind
	for _, e := range w.rec.Entries() {
		kinds = append(kinds, e.Kind)
	}
	if n := len(kinds); n < 2 || kinds[n-2] != git.KindDefaultBranchChanged || kinds[n-1] != git.KindDefaultPushChanged {
		t.Errorf("the trail: %v", kinds)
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
