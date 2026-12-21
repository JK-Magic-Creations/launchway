package git_test

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
	// gone is a commit no ref reaches any more: a comparison that starts from it is not found, as a read is of a replaced tip.
	gone string
	// failFrom is a commit a comparison that starts from it cannot read (the storage is busy), whatever else can be read.
	failFrom string
	// goneHead is a commit a comparison that ends at it cannot find: a later push replaced it, and nothing holds it any more.
	goneHead string
	// entered and release hold the first comparison: it says it is reading (closes entered) and waits for the test to close release.
	entered, release chan struct{}
	once             sync.Once
	// slow makes every comparison wait until the time it was given ends, as one of a storage too slow to answer does.
	slow  bool
	calls atomic.Int32
	last  atomic.Pointer[gitview.CompareQuery]
	// bases are the starting points of the comparisons, in order.
	mu    sync.Mutex
	bases []string
}

func (c *cmpBrowser) Compare(ctx context.Context, _ gitview.Caller, q gitview.CompareQuery) (gitview.Compare, error) {
	c.calls.Add(1)
	c.last.Store(&q)
	c.mu.Lock()
	c.bases = append(c.bases, q.Base)
	c.mu.Unlock()
	if c.release != nil {
		c.once.Do(func() { close(c.entered) })
		<-c.release
	}
	if c.slow {
		<-ctx.Done()
		return gitview.Compare{}, ctx.Err()
	}
	if c.goneHead != "" && q.Head == c.goneHead {
		return gitview.Compare{}, gitview.Missing("there is no branch, tag or commit %q", q.Head)
	}
	if c.gone != "" && q.Base == c.gone {
		return gitview.Compare{}, gitview.Missing("there is no branch, tag or commit %q", q.Base)
	}
	if c.failFrom != "" && q.Base == c.failFrom {
		return gitview.Compare{}, gitview.ErrNotReady
	}
	return c.got, c.err
}

func hex(c string) string { return strings.Repeat(c, 40) }

func (w *mirrorWorld) pull(t *testing.T, number int32, source, target, state string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		if err := w.insertPull(ctx, u, id, number, source, target); err != nil {
			return err
		}
		if state != "open" {
			_, err := gitdb.New(u.Tx()).SetPullRequestState(ctx, gitdb.SetPullRequestStateParams{OrgID: u.Organization(), ID: id, Version: 1, State: state, Now: u.Now()})
			return err
		}
		return nil
	})
	return id
}

// insertPull makes an open pull request at the head hex("1") and the base hex("2"), with its first revision and its entry, in the unit.
func (w *mirrorWorld) insertPull(ctx context.Context, u *work.Unit, id uuid.UUID, number int32, source, target string) error {
	q := gitdb.New(u.Tx())
	if _, err := q.InsertPullRequest(ctx, gitdb.InsertPullRequestParams{
		OrgID: u.Organization(), ID: id, RepositoryID: w.repo.ID, Number: number, Title: "t", BodySealed: crypttest.Envelope(),
		SourceBranch: source, TargetBranch: target, Head: hex("1"), Base: hex("2"), MergeBase: hex("2"), AuthorActorKind: "person", AuthorPrincipal: uuid.New(), Now: u.Now(),
	}); err != nil {
		return err
	}
	if err := q.InsertPullRevision(ctx, gitdb.InsertPullRevisionParams{
		OrgID: u.Organization(), ID: uuid.New(), RepositoryID: w.repo.ID, PullRequestID: id, Seq: 1, Head: hex("1"), Base: hex("2"), ActorKind: "person", Actor: uuid.New(), Now: u.Now(),
	}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: git.KindPullOpened, Target: entry.Ref{Kind: git.TargetPull, ID: id}, Facts: map[string]any{
		"number": int64(number), "source_branch": source, "target_branch": target, "head": hex("1"), "base": hex("2"), "draft": false, "by_agent": false,
	}})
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
		out, err = gitdb.New(u.Tx()).ListPullRevisions(ctx, gitdb.ListPullRevisionsParams{OrgID: u.Organization(), PullRequestID: id, PageSize: 1000})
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

// settle runs the two jobs that read the facts of the revisions pushes recorded: the one that takes a page of them, and the one that reads
// them (with no unit open) and writes what it found in the short unit it returns.
func (w *mirrorWorld) settle(t *testing.T) {
	t.Helper()
	if err := w.trySettle(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// trySettle is settle for a caller that is not the test's own goroutine.
func (w *mirrorWorld) trySettle(ctx context.Context) error {
	before := len(w.jobs.rawPayloads(git.KindPullRead))
	if err := w.tryIn(ctx, func(ctx context.Context, u *work.Unit) error {
		return w.h.SettlePulls(ctx, u, []byte(`{"repository":"`+w.repo.ID.String()+`"}`))
	}); err != nil {
		return err
	}
	for _, raw := range w.jobs.rawPayloads(git.KindPullRead)[before:] {
		write, err := w.h.ReadPulls(ctx, w.scope.Organization().ID(), raw)
		if err != nil {
			return err
		}
		if err = w.tryIn(ctx, write); err != nil {
			return err
		}
	}
	return nil
}

// pending lists which revisions of a pull request still wait for their facts.
func (w *mirrorWorld) pending(t *testing.T, id uuid.UUID) []int32 {
	t.Helper()
	var out []int32
	for _, r := range w.revisions(t, id) {
		if r.IsPending {
			out = append(out, r.Seq)
		}
	}
	return out
}

// A push to the source adds a revision at the new head and a push to the target moves the base, in the push's own unit and with no read of
// the repository; the job that follows reads whether the push rewrote history and the merge base. What the push does not touch (another
// branch, a closed pull request, a branch made or deleted) gains nothing (GIT-28).
func TestAPushGivesTheOpenPullRequestsItTouchesARevision(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}}
	w.h.SetBrowserForTest(fb)
	closed := w.pull(t, 2, "topic", "main", "closed")
	open := w.pull(t, 1, "topic", "main", "open")

	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	if fb.calls.Load() != 0 {
		t.Fatalf("a push read the repository %d times inside its unit", fb.calls.Load())
	}
	w.wants(t, "after a push to the source, before the job", 1, hex("3"), hex("2"), hex("2"), 2)
	if got := w.pending(t, open); len(got) != 1 || got[0] != 2 {
		t.Fatalf("pending revisions after a push: %v", got)
	}
	w.settle(t)
	w.wants(t, "after the job", 1, hex("3"), hex("2"), hex("9"), 2)
	w.wantsRevision(t, "the revision of a push", open, 1, 2, hex("3"), false)
	if len(w.pending(t, open)) != 0 {
		t.Error("the revision is still pending after the job")
	}
	w.wants(t, "a closed pull request", 2, hex("1"), hex("2"), hex("2"), 1)
	if len(w.revisions(t, closed)) != 1 {
		t.Error("a closed pull request gained a revision")
	}

	fb.got = gitview.Compare{MergeBase: hex("9"), Behind: 2}
	w.moved(t, "refs/heads/topic", hex("3"), hex("4"))
	w.settle(t)
	w.wantsRevision(t, "a rewrite is marked", open, 2, 3, hex("4"), true)

	w.moved(t, "refs/heads/main", hex("2"), hex("5"))
	w.settle(t)
	w.wants(t, "after a push to the target", 1, hex("4"), hex("5"), hex("9"), 4)
	w.wantsRevision(t, "a push to the target is no rewrite", open, 3, 4, hex("4"), false)
	w.untouched(t, hex("4"))
	if n := w.entriesOf(git.KindPullRevised); n != 3 {
		t.Errorf("%d entries of a settled revision, want 3", n)
	}
	if n := w.entriesOf(git.KindPullsMoved); n != 3 {
		t.Errorf("%d entries of a push that moved pull requests, want 3", n)
	}
}

// When the history cannot be read the revision stays pending and is tried again: nothing is guessed, a push is never marked as a rewrite for
// want of an answer, and a job is queued to try again. A tip that no ref reaches any more was replaced, which is a rewrite.
func TestAPushWhoseHistoryCannotBeReadIsNeverMarkedAsRewritten(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}, err: gitview.ErrNotReady}
	w.h.SetBrowserForTest(fb)
	open := w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	w.settle(t)
	w.settle(t)
	if got := w.pending(t, open); len(got) != 1 {
		t.Fatalf("pending after a read that failed: %v", got)
	}
	if revs := w.revisions(t, open); revs[1].IsForced || revs[1].SettleAttempts != 2 {
		t.Errorf("a revision whose history could not be read: %+v", revs[1])
	}
	w.wants(t, "the merge base is not guessed", 1, hex("3"), hex("2"), hex("2"), 2)
	if n := countKind(w.jobs.kinds(), git.KindPullSettle); n < 3 {
		t.Errorf("%d settle jobs were queued, want the push's and a retry for each failure", n)
	}

	// Only the read that says whether the push rewrote history fails: the revision is still not settled, and still not marked.
	fb.err, fb.failFrom = nil, hex("1")
	w.settle(t)
	if got := w.pending(t, open); len(got) != 1 || w.revisions(t, open)[1].IsForced {
		t.Fatalf("a revision whose rewrite could not be read: pending %v", got)
	}
	fb.failFrom = ""
	w.settle(t)
	if len(w.pending(t, open)) != 0 {
		t.Error("the revision is still pending after the history could be read")
	}
	w.wants(t, "after the history could be read", 1, hex("3"), hex("2"), hex("9"), 2)

	fb.gone = hex("3")
	w.moved(t, "refs/heads/topic", hex("3"), hex("4"))
	w.settle(t)
	w.wantsRevision(t, "a tip no ref reaches was replaced", open, 2, 3, hex("4"), true)
}

// A push to a branch that many pull requests name moves them all with a few statements and no read of the repository, and queues one job.
func TestAPushToABranchOfManyPullRequestsDoesBoundedWork(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}}
	w.h.SetBrowserForTest(fb)
	const many = 300
	for i := range many {
		w.pull(t, int32(i+1), "topic"+strconv.Itoa(i), "main", "open")
	}
	before := len(w.jobs.kinds())
	w.moved(t, "refs/heads/main", hex("2"), hex("5"))
	if fb.calls.Load() != 0 {
		t.Errorf("a push read the repository %d times inside its unit", fb.calls.Load())
	}
	if n := countKind(w.jobs.kinds()[before:], git.KindPullSettle); n != 1 {
		t.Errorf("%d settle jobs queued for a push to a branch of %d pull requests, want 1", n, many)
	}
	if n := w.entriesOf(git.KindPullsMoved); n != 1 {
		t.Errorf("%d entries for the push, want 1", n)
	}
	if got := w.row(t, many); got.Base != hex("5") || got.RevisionCount != 2 {
		t.Errorf("the last pull request: %+v", got)
	}
	// The job works through them a page at a time and queues itself while any is left.
	w.settle(t)
	if fb.calls.Load() == 0 || fb.calls.Load() > 20 {
		t.Errorf("one run of the job made %d reads, want at most one page of them", fb.calls.Load())
	}
	if n := countKind(w.jobs.kinds()[before:], git.KindPullSettle); n != 2 {
		t.Errorf("%d settle jobs after one page, want the next page queued", n)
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
