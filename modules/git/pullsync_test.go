package git_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// cmpBrowser answers only the comparison, which is all a pull request reads of the history when a push moves a branch.
type cmpBrowser struct {
	git.Browser
	got gitview.Compare
	err error
}

func (c *cmpBrowser) Compare(context.Context, gitview.Caller, gitview.CompareQuery) (gitview.Compare, error) {
	return c.got, c.err
}

func hex(c string) string { return strings.Repeat(c, 40) }

func (w *mirrorWorld) pull(t *testing.T, number int32, source, target, state string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		q := gitdb.New(u.Tx())
		if _, err := q.InsertPullRequest(ctx, gitdb.InsertPullRequestParams{
			OrgID: u.Organization(), ID: id, RepositoryID: w.repo.ID, Number: number, Title: "t", BodySealed: crypttest.Envelope(),
			SourceBranch: source, TargetBranch: target, Head: hex("1"), Base: hex("2"), MergeBase: hex("2"), AuthorActorKind: "person", AuthorPrincipal: uuid.New(), Now: u.Now(),
		}); err != nil {
			return err
		}
		if err := q.InsertPullRevision(ctx, gitdb.InsertPullRevisionParams{
			OrgID: u.Organization(), ID: uuid.New(), PullRequestID: id, Seq: 1, Head: hex("1"), Base: hex("2"), ActorKind: "person", Actor: uuid.New(), Now: u.Now(),
		}); err != nil {
			return err
		}
		if state != "open" {
			if _, err := q.SetPullRequestState(ctx, gitdb.SetPullRequestStateParams{OrgID: u.Organization(), ID: id, Version: 1, State: state, Now: u.Now()}); err != nil {
				return err
			}
		}
		return u.Record(ctx, entry.Entry{Kind: git.KindPullOpened, Target: entry.Ref{Kind: git.TargetPull, ID: id}, Facts: map[string]any{
			"number": int64(number), "source_branch": source, "target_branch": target, "head": hex("1"), "base": hex("2"), "draft": false, "by_agent": false,
		}})
	})
	return id
}

func (w *mirrorWorld) moved(t *testing.T, ref, old, now string) {
	t.Helper()
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		return w.h.RecordTransport(ctx, u, w.repo.ID, map[string][2]string{ref: {old, now}})
	})
}

func (w *mirrorWorld) revisions(t *testing.T, id uuid.UUID) []gitdb.GitPullRevision {
	t.Helper()
	var out []gitdb.GitPullRevision
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = gitdb.New(u.Tx()).ListPullRevisions(ctx, gitdb.ListPullRevisionsParams{OrgID: u.Organization(), PullRequestID: id})
		return err
	})
	return out
}

func (w *mirrorWorld) row(t *testing.T, number int32) gitdb.GitPullRequest {
	t.Helper()
	var out gitdb.GitPullRequest
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = gitdb.New(u.Tx()).GetPullRequest(ctx, gitdb.GetPullRequestParams{OrgID: u.Organization(), RepositoryID: w.repo.ID, Number: number})
		return err
	})
	return out
}

// wants checks the head, base, merge base and revision count of the pull request with the number.
func (w *mirrorWorld) wants(t *testing.T, label string, number int32, head, base, mergeBase string, revisions int32) {
	t.Helper()
	got := w.row(t, number)
	if got.Head != head || got.Base != base || got.MergeBase != mergeBase || got.RevisionCount != revisions {
		t.Errorf("%s: %+v", label, got)
	}
}

// wantsRevision checks the revision at the position given: its number, head, and whether it marks a rewrite.
func (w *mirrorWorld) wantsRevision(t *testing.T, label string, pull uuid.UUID, at int, seq int32, head string, forced bool) {
	t.Helper()
	revs := w.revisions(t, pull)
	if len(revs) <= at || revs[at].Seq != seq || revs[at].Head != head || revs[at].IsForced != forced {
		t.Errorf("%s: %+v", label, revs)
	}
}

// A push to the source adds a revision at the new head (a rewrite is marked), a push to the target moves the base, and what the push
// does not touch (another branch, a closed pull request, a branch made or deleted) gains nothing (GIT-28).
func TestAPushGivesTheOpenPullRequestsItTouchesARevision(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}}
	w.h.SetBrowserForTest(fb)
	open := w.pull(t, 1, "topic", "main", "open")
	closed := w.pull(t, 2, "topic", "main", "closed")

	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	w.wants(t, "after a push to the source", 1, hex("3"), hex("2"), hex("9"), 2)
	w.wantsRevision(t, "the revision of a push", open, 1, 2, hex("3"), false)
	w.wants(t, "a closed pull request", 2, hex("1"), hex("2"), hex("2"), 1)
	if len(w.revisions(t, closed)) != 1 {
		t.Error("a closed pull request gained a revision")
	}

	fb.got = gitview.Compare{MergeBase: hex("9"), Behind: 2}
	w.moved(t, "refs/heads/topic", hex("3"), hex("4"))
	w.wantsRevision(t, "a rewrite is marked", open, 2, 3, hex("4"), true)

	w.moved(t, "refs/heads/main", hex("2"), hex("5"))
	w.wants(t, "after a push to the target", 1, hex("4"), hex("5"), hex("9"), 4)
	w.untouched(t, hex("4"))

	fb.err = gitview.ErrNotReady
	w.moved(t, "refs/heads/topic", hex("4"), hex("7"))
	w.wants(t, "with the history unreadable the merge base stays", 1, hex("7"), hex("5"), hex("9"), 5)
	w.wantsRevision(t, "a rewrite is assumed", open, 4, 5, hex("7"), true)
	if n := w.entriesOf(git.KindPullRevised); n != 4 {
		t.Errorf("%d entries of a revision, want 4", n)
	}
}

func (w *mirrorWorld) entriesOf(kind entry.Kind) int {
	n := 0
	for _, k := range w.rec.Entries() {
		if k.Kind == kind {
			n++
		}
	}
	return n
}

// untouched pushes what changes no pull request, and checks none gained a revision.
func (w *mirrorWorld) untouched(t *testing.T, tip string) {
	t.Helper()
	zero := strings.Repeat("0", 40)
	before := w.row(t, 1).RevisionCount
	for _, c := range []struct{ name, ref, old, now string }{
		{"another branch", "refs/heads/other", hex("1"), hex("6")},
		{"a tag", "refs/tags/topic", hex("1"), hex("6")},
		{"a branch made", "refs/heads/topic", zero, hex("6")},
		{"a branch deleted", "refs/heads/topic", tip, zero},
		{"no move", "refs/heads/topic", tip, tip},
	} {
		w.moved(t, c.ref, c.old, c.now)
		if got := w.row(t, 1); got.RevisionCount != before {
			t.Errorf("%s gave a revision: %+v", c.name, got)
		}
	}
}
