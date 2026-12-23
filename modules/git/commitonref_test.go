package git_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// A commit is on a ref when the ref holds it now: it is the commit the two have in common. A ref that was moved away from it, or that is gone,
// does not hold it. A storage that does not answer, or that does not have the repository yet, is an error and never a no.
func TestTheLookupOfACommitOnARefSaysWhetherTheRefHoldsItNow(t *testing.T) {
	w := newJudgeWorld(t)
	commit, other := strings.Repeat("a", 40), strings.Repeat("b", 40)
	key := w.repo.String() + " " + commit + " refs/heads/trunk"
	down := errors.New("the storage does not answer")
	for name, c := range map[string]struct {
		key    string
		fb     *fakeBrowser
		ok     bool
		failed bool
	}{
		"the tip or an older commit": {key: key, fb: &fakeBrowser{compare: gitview.Compare{Base: other, Head: commit, MergeBase: commit}}, ok: true},
		"a commit taken off the ref": {key: key, fb: &fakeBrowser{compare: gitview.Compare{Base: other, Head: commit, MergeBase: other, Ahead: 1}}},
		"nothing in common":          {key: key, fb: &fakeBrowser{compare: gitview.Compare{Base: other, Head: commit}}},
		"a ref that is gone":         {key: key, fb: &fakeBrowser{err: gitview.Missing("no ref")}},
		"another repository":         {key: uuid.NewString() + " " + commit + " refs/heads/trunk", fb: &fakeBrowser{compare: gitview.Compare{Head: commit, MergeBase: commit}}},
		"a storage that is down":     {key: key, fb: &fakeBrowser{err: down}, failed: true},
		"a storage that lags":        {key: key, fb: &fakeBrowser{err: gitview.NoRepository()}, failed: true},
		"a short ref name":           {key: w.repo.String() + " " + commit + " trunk", fb: &fakeBrowser{}, failed: true},
		"a key of two parts":         {key: w.repo.String() + " " + commit, fb: &fakeBrowser{}, failed: true},
	} {
		w.h.SetBrowserForTest(c.fb)
		w.do(t, uuid.New(), true, func(ctx context.Context, u *work.Unit) error {
			ok, err := w.h.LookupCommit(ctx, u, c.key)
			if ok != c.ok || (err != nil) != c.failed {
				t.Errorf("%s: %v, %v", name, ok, err)
			}
			if asked := c.fb.lastCmp; c.ok && (asked.Base != "refs/heads/trunk" || asked.Head != commit) {
				t.Errorf("%s: the storage was asked %+v", name, asked)
			}
			return nil
		})
	}
}

// A tag is asked for the object it points at first, and then for the commit it ends at. The one that does not answer is an error, and never a no:
// what was not told may be that the tag never moved.
func TestATagThatCannotBeReadIsAnErrorAndNotANo(t *testing.T) {
	w := newJudgeWorld(t)
	id, other := strings.Repeat("a", 40), strings.Repeat("b", 40)
	down := errors.New("the storage does not answer")
	for name, c := range map[string]struct {
		fb         *fakeBrowser
		ok, failed bool
	}{
		"it points at the object":   {fb: &fakeBrowser{err: down, fakeWriter: fakeWriter{holdsIt: true}}, ok: true},
		"it ends at the commit":     {fb: &fakeBrowser{commits: gitview.CommitPage{Tip: id}}, ok: true},
		"it is elsewhere":           {fb: &fakeBrowser{commits: gitview.CommitPage{Tip: other}}},
		"it is gone":                {fb: &fakeBrowser{err: gitview.Missing("no tag")}},
		"what it points at is lost": {fb: &fakeBrowser{commits: gitview.CommitPage{Tip: id}, fakeWriter: fakeWriter{holdsErr: down}}, failed: true},
		"where it ends is lost":     {fb: &fakeBrowser{err: down}, failed: true},
		"the storage lags":          {fb: &fakeBrowser{fakeWriter: fakeWriter{holdsErr: gitview.NoRepository()}}, failed: true},
	} {
		w.h.SetBrowserForTest(c.fb)
		w.do(t, uuid.New(), true, func(ctx context.Context, u *work.Unit) error {
			if ok, err := w.h.LookupCommit(ctx, u, w.repo.String()+" "+id+" refs/tags/v1"); ok != c.ok || (err != nil) != c.failed {
				t.Errorf("%s: %v, %v", name, ok, err)
			}
			return nil
		})
	}
}
