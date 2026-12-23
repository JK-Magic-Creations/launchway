package git_test

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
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
	// targets are the commits of the target, hex("2") when none are named: with these a head has got.MergeBase in common. With any other, which is
	// a head from before, it has that very commit, unless got.Behind says that it lacks some of it.
	targets []string
	last    atomic.Pointer[gitview.CompareQuery]
	// bases are the starting points of the comparisons, in order.
	mu    sync.Mutex
	bases []string
	// tip is where every branch is, for a read of it, and tipErr what such a read answers when it is set.
	tip    string
	tipErr error
	// tipTime is the time the last read of a branch was given.
	tipTime time.Duration
}

func (c *cmpBrowser) Commits(ctx context.Context, _ gitview.Caller, _ gitview.CommitQuery) (gitview.CommitPage, error) {
	if until, ok := ctx.Deadline(); ok {
		c.tipTime = time.Until(until)
	}
	return gitview.CommitPage{Tip: c.tip}, c.tipErr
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
	out := c.got
	out.Base, out.Head = q.Base, q.Head
	targets := c.targets
	if targets == nil {
		targets = []string{hex("2")}
	}
	if out.Behind == 0 && !slices.Contains(targets, q.Base) {
		out.MergeBase = q.Base
	}
	return out, c.err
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

// moved records a push that moved a ref and runs what follows it: the pull requests follow the push in the job that subscribes to its signal.
func (w *mirrorWorld) moved(t *testing.T, ref, old, now string) {
	t.Helper()
	w.recorded(t, map[string][2]string{ref: {old, now}})
	w.follow(t)
}

// recorded records a push of several refs, and delivers nothing.
func (w *mirrorWorld) recorded(t *testing.T, refs map[string][2]string) {
	t.Helper()
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		return w.h.RecordTransport(ctx, u, w.repo.ID, refs)
	})
}

// follow delivers the signals the pushes sent since the last delivery, in the order they were sent.
func (w *mirrorWorld) follow(t *testing.T) {
	t.Helper()
	follow(t, w.h, func(fn func(ctx context.Context, u *work.Unit) error) error { return w.tryIn(t.Context(), fn) }, w.events.take())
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

// settleLater is settle after the wait a read that was put off has, which is never more than a few minutes.
func (w *mirrorWorld) settleLater(t *testing.T) {
	t.Helper()
	w.clk.Advance(10 * time.Minute)
	w.settle(t)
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
	fb := &cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}, targets: []string{hex("2"), hex("5")}}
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
	// The three pushes that moved the pull request, and the three that only moved its number of the push (the branch made, deleted, and left at its tip).
	if n := w.entriesOf(git.KindPullsMoved); n != 6 {
		t.Errorf("%d entries of a push that was followed by pull requests, want 6", n)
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
	w.settleLater(t)
	if got := w.pending(t, open); len(got) != 1 {
		t.Fatalf("pending after a read that failed: %v", got)
	}
	if revs := w.revisions(t, open); revs[1].IsForced || revs[1].SettleAttempts != 0 || revs[1].SettleDeferrals != 2 {
		t.Errorf("a revision whose history could not be read for a cause that is not its own costs no attempt and is put off: %+v", revs[1])
	}
	w.wants(t, "the merge base is not guessed", 1, hex("3"), hex("2"), hex("2"), 2)
	if n := countKind(w.jobs.kinds(), git.KindPullSettle); n < 3 {
		t.Errorf("%d settle jobs were queued, want the push's and a retry for each failure", n)
	}

	// Only the read that says whether the push rewrote history fails: the revision is still not settled, and still not marked.
	fb.err, fb.failFrom = nil, hex("1")
	w.settleLater(t)
	if got := w.pending(t, open); len(got) != 1 || w.revisions(t, open)[1].IsForced {
		t.Fatalf("a revision whose rewrite could not be read: pending %v", got)
	}
	fb.failFrom = ""
	w.settleLater(t)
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
	if n := countKind(w.jobs.kinds()[before:], git.KindPullSettle); n < 2 {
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

// claimReads runs the first of the two jobs, which takes the pending revisions of the repository to read, and answers how many read jobs it queued.
func (w *mirrorWorld) claimReads(t *testing.T) int {
	t.Helper()
	before := countKind(w.jobs.kinds(), git.KindPullRead)
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		return w.h.SettlePulls(ctx, u, []byte(`{"repository":"`+w.repo.ID.String()+`"}`))
	})
	return countKind(w.jobs.kinds(), git.KindPullRead) - before
}

// reopened gives the pull request with the number the revision a reopening gives it when its branches moved while it was closed.
func (w *mirrorWorld) reopened(t *testing.T, number int32, head, base string) {
	t.Helper()
	row := w.row(t, number)
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		if _, err := w.h.ReviseOnReopen(ctx, u, row, head, base, 0); err != nil {
			return err
		}
		return u.Record(ctx, entry.Entry{Kind: git.KindPullReopened, Target: entry.Ref{Kind: git.TargetPull, ID: row.ID}, Facts: map[string]any{"number": int64(number)}})
	})
}

// A revision is compared with the head of the revision before it, which is what the pull request was at, and not with the commit a branch
// was at before the push: a branch deleted and made again, or one moved while the pull request was closed, is not at the commit the pull
// request holds, and a comparison with it would call an ordinary push a rewrite or fail to find it.
func TestARevisionIsComparedWithTheHeadOfTheRevisionBeforeIt(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{got: gitview.Compare{MergeBase: hex("9"), Behind: 3}, targets: []string{hex("2"), hex("8")}}
	w.h.SetBrowserForTest(fb)
	id := w.pull(t, 1, "topic", "main", "open")
	// The branch was deleted and made again at another commit while the pull request was closed: reopening records the move.
	w.reopened(t, 1, hex("5"), hex("2"))
	w.wants(t, "after the reopening", 1, hex("5"), hex("2"), hex("2"), 2)
	w.settle(t)
	w.wantsRevision(t, "a head that does not contain the head before it", id, 1, 2, hex("5"), true)
	if got := fb.bases; !slices.Contains(got, hex("1")) {
		t.Errorf("the revision was not compared with the head of the revision before it: %v", got)
	}
	// A push to the branch from a commit the pull request never held is compared with the head of the revision before it as well.
	fb.got = gitview.Compare{MergeBase: hex("9")}
	fb.mu.Lock()
	fb.bases = nil
	fb.mu.Unlock()
	w.moved(t, "refs/heads/topic", hex("7"), hex("6"))
	w.settle(t)
	w.wantsRevision(t, "a head that contains the head before it", id, 2, 3, hex("6"), false)
	if got := fb.bases; !slices.Contains(got, hex("5")) || slices.Contains(got, hex("7")) {
		t.Errorf("the bases of the comparisons: %v, want the head of the revision before (5) and not where the push says the branch was (7)", got)
	}
	// A reopening that only found the target moved is no rewrite whatever the history says.
	fb.got = gitview.Compare{MergeBase: hex("9"), Behind: 4}
	w.reopened(t, 1, hex("6"), hex("8"))
	w.settle(t)
	w.wantsRevision(t, "a move of the target", id, 3, 4, hex("6"), false)
	w.wants(t, "the pull request after the reopening", 1, hex("6"), hex("8"), hex("9"), 4)
}

// A revision whose commits are no longer in the repository (a later push replaced them before the job ran) cannot be read: it is left
// settled and unknown, never marked as a rewrite for want of an answer, and the merge base stays what it was.
func TestARevisionWhoseCommitsWereReplacedIsUnknownAndNeverForced(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}, goneHead: hex("3")}
	w.h.SetBrowserForTest(fb)
	id := w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	w.settle(t)
	revs := w.revisions(t, id)
	if len(revs) != 2 || revs[1].IsPending || revs[1].IsForced || !revs[1].IsUnknown {
		t.Fatalf("a revision whose head is gone: %+v", revs)
	}
	w.wants(t, "the merge base is not read from nothing", 1, hex("3"), hex("2"), hex("2"), 2)
	var facts string
	for _, e := range w.rec.Entries() {
		if e.Kind == git.KindPullRevised {
			facts = string(e.Facts)
		}
	}
	if !strings.Contains(facts, `"unknown":true`) || !strings.Contains(facts, `"forced":false`) {
		t.Errorf("the entry of the revision: %s", facts)
	}
}

// The jobs that read the history are handed what they need and refuse what is not: a payload that is not one, and a repository that is
// not named.
func TestTheSettleJobsRefuseAPayloadThatIsNotTheirs(t *testing.T) {
	w := newMirrorWorld(t)
	for _, raw := range []string{`not json`, `{"repository":"x"}`, `{}`} {
		if err := w.try(t, func(ctx context.Context, u *work.Unit) error { return w.h.SettlePulls(ctx, u, []byte(raw)) }); err == nil {
			t.Errorf("the settle job took %q", raw)
		}
		if _, err := w.h.ReadPulls(t.Context(), w.scope.Organization().ID(), []byte(raw)); err == nil {
			t.Errorf("the read job took %q", raw)
		}
	}
	// A read that names a revision with no id of a pull request writes nothing and says so when its unit runs.
	write, err := w.h.ReadPulls(t.Context(), w.scope.Organization().ID(), []byte(`{"repository":"`+w.repo.ID.String()+`","revisions":[{"id":"x","pull_request":"y"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err = w.try(t, write); err == nil {
		t.Error("a revision with no id was written")
	}
}

// A server with no Git to read cannot settle a revision: it stays pending, no attempt is charged (the lack of Git is not the revision's),
// the job is queued again for after a wait, and the revision is not taken before that wait is over; nothing is guessed.
func TestWithNoGitToReadARevisionStaysPendingAtNoCostAndWaits(t *testing.T) {
	w := newMirrorWorld(t)
	id := w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	queued := countKind(w.jobs.kinds(), git.KindPullSettle)
	w.settle(t)
	revs := w.revisions(t, id)
	if !revs[1].IsPending || revs[1].IsForced || revs[1].IsUnknown || revs[1].IsUnread || revs[1].SettleAttempts != 0 || revs[1].SettleDeferrals != 1 || revs[1].SettleRetryAt == nil {
		t.Errorf("a revision that could not be read: %+v", revs[1])
	}
	if got := countKind(w.jobs.kinds(), git.KindPullSettle); got <= queued {
		t.Errorf("%d settle jobs queued after the failure, want the next run queued", got-queued)
	}
	if w.entriesOf(git.KindPullUnread) != 0 || w.entriesOf(git.KindPullTaken) != 1 || w.entriesOf(git.KindPullLeft) != 1 {
		t.Errorf("entries: %d unread, %d taken, %d left", w.entriesOf(git.KindPullUnread), w.entriesOf(git.KindPullTaken), w.entriesOf(git.KindPullLeft))
	}
	if got := w.claimReads(t); got != 0 {
		t.Errorf("a revision that was put off was taken before its wait was over: %d reads", got)
	}
}

// Each cause that is not the revision's own is refunded and retried, whatever its number of times: the role not ready, busy, a transport error
// and a read cut off by the time of the whole run never reach any cap, and the wait before the next try grows to a few minutes and stays there.
func TestACauseThatIsNotTheRevisionsOwnNeverCostsAnAttemptAndTheWaitGrowsToACap(t *testing.T) {
	for name, failure := range map[string]error{
		"the role is not ready": gitview.ErrNotReady, "the role is busy": gitview.ErrBusy, "the transport fails": errors.New("connection reset"),
	} {
		t.Run(name, func(t *testing.T) {
			w := newMirrorWorld(t)
			w.h.SetBrowserForTest(&cmpBrowser{err: failure})
			id := w.pull(t, 1, "topic", "main", "open")
			w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
			var waits []time.Duration
			for range 14 {
				w.settleLater(t)
				rev := w.revisions(t, id)[1]
				waits = append(waits, rev.SettleRetryAt.Sub(w.clk.Now()))
				if !rev.IsPending || rev.IsUnread || rev.SettleAttempts != 0 {
					t.Fatalf("after %d tries: %+v", len(waits), rev)
				}
			}
			if !jittered(waits[0], 30*time.Second) || !jittered(waits[1], time.Minute) || !jittered(waits[len(waits)-1], 5*time.Minute) {
				t.Errorf("the waits: %v, want them to double from 30 seconds to 5 minutes and stay there", waits)
			}
		})
	}
}

// killedGit is a Git of which the system kills each process of the commands named, as one that is short of memory does.
type killedGit struct {
	gitProcess
	command atomic.Pointer[string]
}

func (k *killedGit) Run(ctx context.Context, p role.Process) error {
	if name := k.command.Load(); name == nil || !slices.Contains(p.Args, *name) {
		return k.gitProcess.Run(ctx, p)
	}
	// It waits for a line that never comes, so it is killed before it ends by itself.
	cmd := exec.CommandContext(ctx, "/bin/true")
	cmd.Path, cmd.Args, cmd.Env, cmd.Dir = p.Path, []string{p.Path, "hash-object", "--stdin"}, append([]string{}, p.Env...), p.Dir
	if _, err := cmd.StdinPipe(); err != nil { // Wait closes it
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := cmd.Process.Kill(); err != nil {
		return err
	}
	return cmd.Wait()
}

// A Git that is killed says nothing of the revision, whichever command of the read it was: however often it happens the revision keeps all its
// attempts, and it is settled with the facts once Git answers.
func TestAGitThatIsKilledCostsNoAttemptAndTheRevisionIsSettledWhenGitAnswers(t *testing.T) {
	for _, command := range []string{"rev-parse", "for-each-ref", "merge-base", "log", "diff-tree"} {
		t.Run(command, func(t *testing.T) {
			w, runner := newMirrorWorld(t), &killedGit{}
			srv, r := realGit(t, w.scope.Organization().ID(), w.repo.ID, runner)
			w.h.SetBrowserForTest(srv)
			trunk := r.commit(t, "trunk")
			before := r.commit(t, "before", trunk)
			after := r.commit(t, "after", before)
			r.run(t, "update-ref", "refs/heads/main", trunk)
			r.run(t, "update-ref", "refs/heads/topic", after)
			id := w.pull(t, 1, "topic", "main", "open")
			w.moved(t, "refs/heads/main", hex("2"), trunk)
			w.moved(t, "refs/heads/topic", hex("1"), before)
			w.moved(t, "refs/heads/topic", before, after)
			runner.command.Store(&command)
			for try := range 14 {
				w.settleLater(t)
				if rev := w.revisions(t, id)[3]; !rev.IsPending || rev.IsUnread || rev.SettleAttempts != 0 {
					t.Fatalf("after %d reads that were killed: %+v", try+1, rev)
				}
			}
			runner.command.Store(nil)
			w.settleLater(t)
			if rev := w.revisions(t, id)[3]; rev.IsPending || rev.IsUnread || rev.IsUnknown || rev.IsForced || rev.SettleAttempts != 0 || rev.Head != after {
				t.Errorf("once Git answers: %+v", rev)
			}
			if got := w.row(t, 1).MergeBase; got != trunk {
				t.Errorf("the merge base is %q, want %s", got, trunk)
			}
		})
	}
}

// Whether a push rewrote history is read from the commit the two heads have in common. How many commits they are apart is counted for the pages, to
// a bound: a count that was not made says nothing of the push, and does not make a rewrite an ordinary push.
func TestAPushIsMarkedAsARewriteAlsoWhenTheCommitsCannotBeCounted(t *testing.T) {
	w, runner := newMirrorWorld(t), &killedGit{}
	srv, r := realGit(t, w.scope.Organization().ID(), w.repo.ID, runner)
	w.h.SetBrowserForTest(srv)
	trunk := r.commit(t, "trunk")
	before := r.commit(t, "before", trunk)
	after := r.commit(t, "after", before)
	over := r.commit(t, "instead", trunk)
	r.run(t, "update-ref", "refs/heads/main", trunk)
	r.run(t, "update-ref", "refs/heads/topic", over)
	r.run(t, "update-ref", "refs/heads/kept", after) // the head before is still there to compare with
	id := w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/main", hex("2"), trunk)
	w.moved(t, "refs/heads/topic", hex("1"), before)
	w.moved(t, "refs/heads/topic", before, after)
	w.moved(t, "refs/heads/topic", after, over)
	command := "rev-list"
	runner.command.Store(&command)
	w.settle(t)
	if left := w.pending(t, id); len(left) != 0 {
		t.Fatalf("the revisions %v are not read", left)
	}
	w.wantsRevision(t, "a push that adds a commit", id, 3, 4, after, false)
	w.wantsRevision(t, "a push over it", id, 4, 5, over, true)
}

// One run spends at most its time on Git, however many revisions it took: the one it was reading when the time was over and the ones it did
// not reach cost no attempt (a Compare cut off by the time of the run says nothing of the revision), and are read by the next run at once.
func TestARunThatRunsOutOfTimeLeavesTheRestPendingAndChargesNoAttempt(t *testing.T) {
	w := newMirrorWorldWith(t, git.Config{PullSettleBudget: time.Millisecond, PullReadLimit: time.Microsecond})
	fb := &cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}, slow: true}
	w.h.SetBrowserForTest(fb)
	first := w.pull(t, 1, "topic", "main", "open")
	second := w.pull(t, 2, "topic", "other", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	w.settle(t)
	for _, id := range []uuid.UUID{first, second} {
		revs := w.revisions(t, id)
		// The one that was cut off waits a few seconds (it was given back, not asked for again at once).
		if !revs[1].IsPending || revs[1].SettleAttempts != 0 || revs[1].SettleDeferrals != 0 || revs[1].SettleClaimedAt != nil ||
			(revs[1].SettleRetryAt != nil && revs[1].SettleRetryAt.Sub(w.clk.Now()) > 5*time.Second) {
			t.Errorf("a revision that was not read: %+v", revs[1])
		}
	}
	if w.entriesOf(git.KindPullUnread) != 0 || w.entriesOf(git.KindPullLeft) != 1 {
		t.Errorf("entries: %d unread, %d left", w.entriesOf(git.KindPullUnread), w.entriesOf(git.KindPullLeft))
	}
	if fb.calls.Load() != 1 {
		t.Errorf("%d reads, want the one that used the time", fb.calls.Load())
	}
	w.clk.Advance(5 * time.Second)
	if got := w.claimReads(t); got != 1 {
		t.Errorf("the revisions given back were not taken after their short wait: %d reads", got)
	}
}

// readUntilGivenUp settles a revision whose reads are too large eight times, checks each costs an attempt, and that the eighth gives it up, with
// an entry for each and no read job taken for it afterwards.
func (w *mirrorWorld) readUntilGivenUp(t *testing.T, id uuid.UUID) {
	w.readUntilGivenUpFor(t, id, "too_large")
}

// readUntilGivenUpFor is readUntilGivenUp for reads that fail for the reason given. After each failure the revision waits before it is taken again:
// between half and all of five seconds, then of twice as long each time, and
// never more than five minutes.
func (w *mirrorWorld) readUntilGivenUpFor(t *testing.T, id uuid.UUID, reason string) {
	t.Helper()
	for i := range 8 {
		w.settle(t)
		if got := w.revisions(t, id)[1].SettleAttempts; got != int32(i+1) {
			t.Fatalf("after %d reads that failed (%s): %d attempts", i+1, reason, got)
		}
		// The wait is spread over the upper half of the doubled one, so nothing takes it before half and it is due at the whole.
		wait := min(5*time.Second<<i, 5*time.Minute)
		w.clk.Advance(wait/2 - time.Millisecond)
		if got := w.claimReads(t); got != 0 {
			t.Fatalf("after %d reads that failed (%s) the revision was taken again before half its wait of %s was over", i+1, reason, wait)
		}
		w.clk.Advance(wait/2 + time.Millisecond)
	}
	rev := w.revisions(t, id)[1]
	if rev.IsPending || !rev.IsUnread || rev.UnreadReason != reason || rev.IsForced || rev.IsUnknown {
		t.Fatalf("after eight reads that failed (%s): %+v", reason, rev)
	}
	if got := w.claimReads(t); got != 0 {
		t.Errorf("a revision that was given up on was taken again: %d read jobs", got)
	}
	if w.entriesOf(git.KindPullUnread) != 8 || !strings.Contains(lastFacts(w, git.KindPullUnread), `"given_up":true`) {
		t.Errorf("%d entries of a read that failed, the last: %s", w.entriesOf(git.KindPullUnread), lastFacts(w, git.KindPullUnread))
	}
}

// A revision whose own read is too large, or longer than a read may take, is charged an attempt each time, and at the cap it is given up on:
// it is no longer pending, says unread and why, is not taken again, and a reopening or the next push to the pull request gives it a fresh
// attempt.
func TestARevisionWhoseOwnReadIsTooLargeIsGivenUpOnAtTheCapAndTriedAgainByAPush(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{err: gitview.ErrTooLarge}
	w.h.SetBrowserForTest(fb)
	id := w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	w.readUntilGivenUp(t, id)
	// The next push to the pull request gives the revision a fresh attempt.
	fb.err = nil
	fb.got = gitview.Compare{MergeBase: hex("9")}
	w.moved(t, "refs/heads/topic", hex("3"), hex("4"))
	if rev := w.revisions(t, id)[1]; !rev.IsPending || rev.IsUnread || rev.SettleAttempts != 0 || rev.UnreadReason != "" {
		t.Fatalf("after a push: %+v", rev)
	}
	w.settle(t)
	if len(w.pending(t, id)) != 0 {
		t.Errorf("the revisions were not read after the push: %v", w.pending(t, id))
	}
	w.wants(t, "after the push", 1, hex("4"), hex("2"), hex("9"), 3)
}

// A reopening gives a fresh attempt to a revision that was given up on, even when the branches did not move.
func TestAReopeningTriesAgainTheRevisionsThatWereGivenUpOn(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{err: gitview.ErrTooLarge}
	w.h.SetBrowserForTest(fb)
	id := w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	for range 8 {
		w.settleLater(t)
	}
	if rev := w.revisions(t, id)[1]; !rev.IsUnread {
		t.Fatalf("the revision was not given up on: %+v", rev)
	}
	fb.err = nil
	before := countKind(w.jobs.kinds(), git.KindPullSettle)
	w.reopened(t, 1, hex("3"), hex("2"))
	if rev := w.revisions(t, id)[1]; !rev.IsPending || rev.IsUnread {
		t.Errorf("after the reopening: %+v", rev)
	}
	if countKind(w.jobs.kinds(), git.KindPullSettle) <= before {
		t.Error("the reopening queued no run to read the revision again")
	}
}

// lastFacts are the facts of the last entry of a kind.
func lastFacts(w *mirrorWorld, kind entry.Kind) string {
	var out string
	for _, e := range w.rec.Entries() {
		if e.Kind == kind {
			out = string(e.Facts)
		}
	}
	return out
}

// A revision a job took is left alone by the others while the job may still be reading it, and is taken again once the lease is over: a job
// that was lost (it never wrote) costs no attempt.
func TestARevisionThatWasTakenIsNotTakenAgainBeforeTheLeaseIsOver(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}})
	id := w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	if got := w.claimReads(t); got != 1 {
		t.Fatalf("the first job queued %d reads", got)
	}
	settleJobs := countKind(w.jobs.kinds(), git.KindPullSettle)
	if got := w.claimReads(t); got != 0 {
		t.Errorf("a revision that was being read was taken again: %d reads", got)
	}
	if got := countKind(w.jobs.kinds(), git.KindPullSettle); got != settleJobs+1 {
		t.Errorf("the job did not look again later: %d settle jobs, had %d", got, settleJobs)
	}
	w.clk.Advance(10 * time.Minute)
	if got := w.claimReads(t); got != 1 {
		t.Errorf("a revision whose lease was over was not taken: %d reads", got)
	}
	if revs := w.revisions(t, id); revs[1].SettleAttempts != 0 || !revs[1].IsPending {
		t.Errorf("after a read that was lost, which is not the revision's own cause: %+v", revs[1])
	}
}

// Two runs that read the same revision write it once: the second finds it settled and writes nothing of it.
func TestARevisionTwoRunsReadIsSettledOnce(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}})
	id := w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	w.claimReads(t)
	raw := w.jobs.payloads(t, git.KindPullRead)[0]
	for range 2 {
		write, err := w.h.ReadPulls(t.Context(), w.scope.Organization().ID(), raw)
		if err != nil {
			t.Fatal(err)
		}
		w.do(t, write)
	}
	if w.entriesOf(git.KindPullRevised) != 1 || len(w.pending(t, id)) != 0 {
		t.Errorf("%d entries of a settled revision, pending %v", w.entriesOf(git.KindPullRevised), w.pending(t, id))
	}
}

// Purging a repository erases its pull requests and their revisions a batch at a time, each batch in a unit of its own: the purge takes the
// repository out of the trash at once (so it cannot be restored half erased), a job erases one batch after another and queues the next, and the
// repository goes with the last, with how many pull requests went with it. Another repository keeps its own.
func TestPurgingARepositoryErasesItsPullRequestsABatchAtATimeInSeveralUnits(t *testing.T) {
	w := newMirrorWorldWith(t, git.Config{EraseBatch: 3})
	other := w.mustRepo(t, "ledger")
	const many = 7
	for i := range many {
		w.pull(t, int32(i+1), "topic"+strconv.Itoa(i), "main", "open")
		w.moved(t, "refs/heads/topic"+strconv.Itoa(i), hex("1"), hex("3"))
	}
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		if err := seedPull(ctx, gitdb.New(u.Tx()), u.Organization(), other.ID, "other"); err != nil {
			return err
		}
		return u.Record(ctx, entry.Entry{Kind: git.KindPullOpened, Target: entry.Ref{Kind: git.TargetPull, ID: uuid.New()}, Facts: map[string]any{
			"number": int64(1), "source_branch": "topic", "target_branch": "main", "head": sha, "base": sha, "draft": false, "by_agent": false,
		}})
	})
	trashed, steps := w.purgeInSteps(t)
	if steps < 4 {
		t.Errorf("the purge took %d units, want more than two batches across units", steps)
	}
	var facts string
	for _, e := range w.rec.Entries() {
		if e.Kind == git.KindPurged {
			facts = string(e.Facts)
		}
	}
	if !strings.Contains(facts, `"pulls":7`) || w.entriesOf(git.KindPurging) != steps-1 {
		t.Errorf("the entry of the purge: %s, %d of its steps", facts, w.entriesOf(git.KindPurging))
	}
	left, kept := w.pullsOf(t, trashed.ID, many), w.pullsOf(t, other.ID, 1)
	if left != 0 || kept != 1 {
		t.Errorf("%d pull requests of the purged repository are left, %d of the other's kept", left, kept)
	}
	if err := w.try(t, func(ctx context.Context, u *work.Unit) error {
		return w.h.PurgeStep(ctx, u, w.jobs.rawPayloads(git.KindRepositoryPurge)[0])
	}); err != nil {
		t.Errorf("a step of a purge that is over: %v", err)
	}
}

// purgeInSteps trashes the repository of the world and purges it, then runs the steps of the purge one unit after another until the repository
// is gone. It answers the repository as it was trashed and how many units the purge took, checking on the way that the first unit did not finish
// it and that a repository being purged cannot be restored.
func (w *mirrorWorld) purgeInSteps(t *testing.T) (git.Repository, int) {
	t.Helper()
	trashed := w.repo
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		trashed, err = w.h.Trash(ctx, u, trashed.ID, trashed.Version)
		return err
	})
	var done bool
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		done, err = w.h.Purge(ctx, u, trashed.ID, trashed.Version, trashed.Name)
		return err
	})
	if done {
		t.Fatal("a purge of fourteen rows in batches of three was done in its first unit")
	}
	if err := w.try(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.Restore(ctx, u, trashed.ID, trashed.Version+1, "")
		return err
	}); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("a restore of a repository that is being purged: %v", err)
	}
	steps := 1
	for !done {
		raws := w.jobs.payloads(t, git.KindRepositoryPurge)
		if len(raws) != steps {
			t.Fatalf("%d purge steps queued after %d units, want one more each", len(raws), steps)
		}
		w.do(t, func(ctx context.Context, u *work.Unit) error {
			if err := w.h.PurgeStep(ctx, u, raws[len(raws)-1]); err != nil {
				return err
			}
			done = countKind(w.jobs.kinds(), git.KindRepositoryPurge) == steps
			return nil
		})
		steps++
	}
	return trashed, steps
}

// pullsOf counts the pull requests numbered 1 to n a repository still has.
func (w *mirrorWorld) pullsOf(t *testing.T, repo uuid.UUID, n int32) int {
	t.Helper()
	found := 0
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		for number := int32(1); number <= n; number++ {
			if _, err := gitdb.New(u.Tx()).GetPullRequest(ctx, gitdb.GetPullRequestParams{OrgID: u.Organization(), RepositoryID: repo, Number: number}); err == nil {
				found++
			}
		}
		return nil
	})
	return found
}

// A repository that is not on the server (it is being purged, or the storage lags the records) says nothing of the commits of a revision: it
// is not unknown, it stays pending, costs no attempt and is put off; only a commit that is missing makes a revision unknown.
func TestAMissingRepositoryLeavesTheRevisionPendingAndAMissingCommitMakesItUnknown(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}, err: gitview.NoRepository()}
	w.h.SetBrowserForTest(fb)
	id := w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	w.settle(t)
	rev := w.revisions(t, id)[1]
	if !rev.IsPending || rev.IsUnknown || rev.IsForced || rev.SettleAttempts != 0 || rev.SettleDeferrals != 1 {
		t.Errorf("a revision whose repository is missing: %+v", rev)
	}
	fb.err = gitview.Missing("there is no branch, tag or commit %q", hex("3"))
	w.settleLater(t)
	if rev = w.revisions(t, id)[1]; rev.IsPending || !rev.IsUnknown {
		t.Errorf("a revision whose commit is missing: %+v", rev)
	}
}

// The merge base is part of what a pull request shows, so the version (and with it the ETag) changes when a job writes a merge base that
// differs from the one held, and does not when it is the same.
func TestTheVersionOfAPullRequestMovesWhenItsMergeBaseChanges(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}}
	w.h.SetBrowserForTest(fb)
	w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	before := w.row(t, 1).Version
	w.settle(t)
	after := w.row(t, 1)
	if after.MergeBase != hex("9") || after.Version != before+1 {
		t.Fatalf("after the merge base changed: version %d (was %d), merge base %s", after.Version, before, after.MergeBase)
	}
	w.moved(t, "refs/heads/topic", hex("3"), hex("4"))
	moved := w.row(t, 1).Version
	w.settle(t)
	if got := w.row(t, 1).Version; got != moved {
		t.Errorf("a merge base that did not change moved the version: %d, was %d", got, moved)
	}
}

// A read job that was lost for good (it never writes) does not strand its revisions: the run that took them queued another run for after the
// lease, which takes them again, and they are settled.
func TestARevisionWhoseReadJobWasLostIsTakenAgainAfterTheLeaseAndSettled(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}})
	id := w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	before := countKind(w.jobs.kinds(), git.KindPullSettle)
	if got := w.claimReads(t); got != 1 {
		t.Fatalf("the first run queued %d reads", got)
	}
	// The read job it queued is lost: nothing runs it. The run itself queued the next one for after the lease.
	if got := countKind(w.jobs.kinds(), git.KindPullSettle); got != before+1 {
		t.Fatalf("the run that took the revision queued %d runs for later, want 1", got-before)
	}
	if got := w.claimReads(t); got != 0 {
		t.Errorf("the revision was taken again before the lease was over: %d reads", got)
	}
	w.clk.Advance(10 * time.Minute)
	w.settle(t)
	if len(w.pending(t, id)) != 0 {
		t.Errorf("the revision was not settled after its job was lost: pending %v", w.pending(t, id))
	}
	w.wants(t, "after the lost job", 1, hex("3"), hex("2"), hex("9"), 2)
}

// A read job that was thought lost but is only slow writes after another run took its revisions: it releases and settles nothing, since the
// revisions are claimed by the other run, which does the work.
func TestAReadJobThatLostItsClaimReleasesAndSettlesNothing(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{err: gitview.ErrBusy}
	w.h.SetBrowserForTest(fb)
	id := w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	w.claimReads(t)
	slow := w.jobs.payloads(t, git.KindPullRead)[0]
	w.clk.Advance(10 * time.Minute)
	w.claimReads(t)
	second := w.jobs.payloads(t, git.KindPullRead)[1]
	claimed := w.revisions(t, id)[1].SettleClaimedAt
	if claimed == nil {
		t.Fatal("the second run did not take the revision")
	}
	// The slow job ends, its read put off by a busy role: it must not free the revision the second run holds.
	write, err := w.h.ReadPulls(t.Context(), w.scope.Organization().ID(), slow)
	if err != nil {
		t.Fatal(err)
	}
	w.do(t, write)
	if rev := w.revisions(t, id)[1]; rev.SettleClaimedAt == nil || !rev.SettleClaimedAt.Equal(*claimed) || rev.SettleDeferrals != 0 || rev.SettleRetryAt != nil {
		t.Errorf("the revision the second run holds was touched by the job that lost it: %+v", rev)
	}
	// Nor does it settle it, when its read worked.
	fb.err, fb.got = nil, gitview.Compare{MergeBase: hex("9")}
	write, err = w.h.ReadPulls(t.Context(), w.scope.Organization().ID(), slow)
	if err != nil {
		t.Fatal(err)
	}
	w.do(t, write)
	if len(w.pending(t, id)) != 1 || w.entriesOf(git.KindPullRevised) != 0 {
		t.Errorf("a job that lost its claim settled the revision: pending %v, %d settled", w.pending(t, id), w.entriesOf(git.KindPullRevised))
	}
	write, err = w.h.ReadPulls(t.Context(), w.scope.Organization().ID(), second)
	if err != nil {
		t.Fatal(err)
	}
	w.do(t, write)
	if len(w.pending(t, id)) != 0 || w.entriesOf(git.KindPullRevised) != 1 {
		t.Errorf("the job that holds the claim did not settle it: pending %v, %d settled", w.pending(t, id), w.entriesOf(git.KindPullRevised))
	}
}

// A read job that ran out of its time after another run took its revisions gives back nothing of them: the claim is the other run's.
func TestAReadJobThatRanOutOfTimeAfterLosingItsClaimFreesNothingTheOtherRunHolds(t *testing.T) {
	w := newMirrorWorldWith(t, git.Config{PullSettleBudget: time.Millisecond, PullReadLimit: time.Microsecond})
	w.h.SetBrowserForTest(&cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}, slow: true})
	id := w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	w.claimReads(t)
	slow := w.jobs.payloads(t, git.KindPullRead)[0]
	w.clk.Advance(10 * time.Minute)
	w.claimReads(t)
	claimed := w.revisions(t, id)[1].SettleClaimedAt
	if claimed == nil {
		t.Fatal("the second run did not take the revision")
	}
	write, err := w.h.ReadPulls(t.Context(), w.scope.Organization().ID(), slow)
	if err != nil {
		t.Fatal(err)
	}
	w.do(t, write)
	if rev := w.revisions(t, id)[1]; rev.SettleClaimedAt == nil || !rev.SettleClaimedAt.Equal(*claimed) {
		t.Errorf("the job that ran out of time freed the revision the second run holds: %+v", rev)
	}
}
