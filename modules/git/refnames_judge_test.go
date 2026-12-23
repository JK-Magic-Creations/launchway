package git_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// A person writes any name under refs/ (the server's own is held back before the judge), and what is held of branches is held beside such a name:
// one push is taken or refused whole, the plan of a rule stays, and an archived repository takes no name at all.
func TestTheOtherNamesOfAPushOpenNothing(t *testing.T) {
	w := newJudgeWorld(t)
	w.mayDefault(false, nil)
	w.rule(t, false, git.RefRuleSettings{Pattern: "refs/heads/release", AllowDirect: true, AllowCreate: true})
	person := uuid.New()
	other := []api.RefChange{make1("refs/pull/1/head"), update("refs/changes/01/1/1"), del("refs/custom/x"), make1("refs/custom/trunk")}
	if _, err := w.judge(t, person, other...); err != nil {
		t.Errorf("names that are no branch: %v", err)
	}
	plan, err := w.judge(t, person, append(other, update("refs/heads/release"))...)
	if err != nil || !plan.DenyNonFastForward {
		t.Errorf("beside a branch that is not forced: %+v %v", plan, err)
	}
	for words, c := range map[string]api.RefChange{
		"refs/heads/trunk: it is the default branch": update("refs/heads/trunk"),
		"which is never deleted":                     del("refs/heads/trunk"),
		"refs/trunk: the name stands in the way":     make1("refs/trunk"),
		"refs/heads/release: it may not be deleted":  del("refs/heads/release"),
	} {
		_, err = w.judge(t, person, append(other, c)...)
		if said := refused(t, err); !strings.Contains(said, words) || strings.Contains(said, "refs/pull/1/head") {
			t.Errorf("%s: %s", c.Ref, said)
		}
	}
	archived := true
	w.do(t, person, false, func(ctx context.Context, u *work.Unit) error {
		r, _, ferr := w.h.Find(ctx, u, "shop")
		if ferr == nil {
			_, ferr = w.h.Update(ctx, u, w.repo, r.Version, git.Change{Archived: &archived})
		}
		return ferr
	})
	for _, c := range other {
		_, err = w.judge(t, person, c)
		if said := refused(t, err); !strings.Contains(said, "archived") {
			t.Errorf("%s of an archived repository: %s", c.Ref, said)
		}
	}
}
