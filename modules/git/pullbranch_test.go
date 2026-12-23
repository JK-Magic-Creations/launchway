package git_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// branchJobs are the payloads of the reads of a branch that were queued, in order.
func (w *mirrorWorld) branchJobs() [][]byte { return w.jobs.rawPayloads(git.KindPullBranch) }

// readBranch runs the read of the last job that reads a branch, and answers the unit that writes what it found, not run.
func (w *mirrorWorld) readBranch(t *testing.T) jobs.Record {
	t.Helper()
	raws := w.branchJobs()
	if len(raws) == 0 {
		t.Fatal("no read of a branch was queued")
	}
	write, err := w.h.SettleBranch(t.Context(), w.scope.Organization().ID(), raws[len(raws)-1])
	if err != nil {
		t.Fatal(err)
	}
	return write
}

// orderOf is the number of the push a read of a branch was queued for, and how many times it was tried before.
func orderOf(t *testing.T, raw []byte) (order int64, retries int) {
	t.Helper()
	var p struct {
		Order   int64 `json:"push_order"`
		Retries int   `json:"retries"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	return p.Order, p.Retries
}

// A push to a branch many pull requests name queues one read of the branch and no read of any pull request, and what the read found is written
// by one statement on the pull requests and one on their revisions, whatever their number: three cost what forty do.
func TestAPushCostsOneReadAndTheSameStatementsWhateverTheNumberOfPullRequests(t *testing.T) {
	const few, many = int32(3), int32(40)
	queued := map[int32]int{}
	for _, n := range []int32{few, many} {
		w := newMirrorWorld(t)
		w.h.SetBrowserForTest(&cmpBrowser{tip: hex("7")})
		for i := range n {
			w.pull(t, i+1, fmt.Sprintf("topic-%d", i), "main", "open")
		}
		// The push does not begin where the pull requests are: the numbers do not say where the branch is.
		w.moved(t, "refs/heads/main", hex("5"), hex("6"))
		if reads, retips := len(w.branchJobs()), w.jobs.count(git.KindPullRetip); reads != 1 || retips != 0 {
			t.Fatalf("%d pull requests: %d reads of the branch and %d of a pull request queued, want 1 and 0", n, reads, retips)
		}
		write := w.readBranch(t)
		before := len(w.jobs.kinds())
		w.do(t, func(ctx context.Context, u *work.Unit) error {
			if err := write(ctx, u); err != nil {
				return err
			}
			for _, table := range []string{"pull_requests", "pull_revisions"} {
				if got := wall.StatementsThatWrote(ctx, t, u.Tx(), "git", table); got != 1 {
					t.Errorf("%d pull requests: %d statements wrote %s, want 1", n, got, table)
				}
			}
			return nil
		})
		queued[n] = len(w.jobs.kinds()) - before
		for _, number := range []int32{1, n} {
			w.wants(t, "at the branch", number, hex("1"), hex("7"), hex("2"), 3)
		}
		if !strings.Contains(lastFacts(w, git.KindPullsRetipped), fmt.Sprintf(`"pulls":%d`, n)) {
			t.Errorf("the entry of the pull requests brought to the branch: %s", lastFacts(w, git.KindPullsRetipped))
		}
	}
	if queued[few] != queued[many] {
		t.Errorf("the write queued %d jobs for %d pull requests and %d for %d", queued[few], few, queued[many], many)
	}
}

// The lists of the revisions a push gives are read side by side, once: joined by their positions they were read again for every row, and a push to
// a branch thousands of pull requests name ran into the limit of a statement.
func TestTheRevisionsOfAPushAreWrittenWithNoJoinOfTheirLists(t *testing.T) {
	w := newMirrorWorld(t)
	pull := w.pull(t, 1, "topic", "main", "open")
	const many = 200
	list := func(kind string, item func(i int) string) string {
		items := make([]string, 0, many)
		for i := range many {
			items = append(items, item(i))
		}
		return "'{" + strings.Join(items, ",") + "}'::" + kind + "[]"
	}
	same := func(v string) func(int) string { return func(int) string { return v } }
	org := w.scope.Organization().ID().String()
	p := testlib.ExplainGenericBound(t, w.appURL, org, "modules/git/gitdb", "insertPendingPullRevisions",
		"'"+org+"'::uuid", list("uuid", func(int) string { return uuid.NewString() }), "'"+w.repo.ID.String()+"'::uuid", list("uuid", same(pull.String())),
		list("int", func(i int) string { return strconv.Itoa(i + 2) }), list("text", same(hex("1"))), list("text", same(hex("2"))), list("text", same("source")),
		"'person'", "'"+uuid.NewString()+"'::uuid", "'person'", "'"+uuid.NewString()+"'::uuid", "now()")
	if p.Joins != 0 {
		t.Errorf("the statement that writes %d revisions joins its lists %d times, want no join", many, p.Joins)
	}
}

// A push that no pull request follows (none names the branch, or it was followed before) queues no read, and a push in order queues one that finds
// nothing to do: it gives no revision, leaves no entry and queues nothing.
func TestAReadThatFindsThePullRequestsAtTheBranchDoesNothing(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{tip: hex("3")}
	w.h.SetBrowserForTest(fb)
	w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/free", hex("5"), hex("6"))
	if n := len(w.branchJobs()); n != 0 {
		t.Errorf("a push to a branch no pull request names queued %d reads", n)
	}
	events := w.recordedEvents(t, "refs/heads/topic", hex("1"), hex("3"))
	w.deliver(t, events[0], events[0])
	if n := len(w.branchJobs()); n != 1 {
		t.Fatalf("a push delivered twice queued %d reads, want 1", n)
	}
	before := len(w.jobs.kinds())
	w.do(t, w.readBranch(t))
	w.wants(t, "after the read", 1, hex("3"), hex("2"), hex("2"), 2)
	if n := len(w.jobs.kinds()) - before; n != 0 || w.entriesOf(git.KindPullsRetipped) != 0 {
		t.Errorf("a read that found nothing to do queued %d jobs and left %d entries", n, w.entriesOf(git.KindPullsRetipped))
	}
	// A branch that is gone when it is read leaves the pull requests as they are.
	fb.tipErr = gitview.Missing("there is no branch, tag or commit")
	if write := w.readBranch(t); write != nil {
		t.Error("a read of a branch that is gone has something to write")
	}
}

// What was read before a later push was followed is older than that push: it is not written over it, and the branch is read again at the last
// number.
func TestAReadOlderThanALaterPushWritesNothingAndIsMadeAgain(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{tip: hex("3")})
	w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	write := w.readBranch(t)
	w.moved(t, "refs/heads/topic", hex("3"), hex("4"))
	before := len(w.branchJobs())
	w.do(t, write)
	w.wants(t, "after the older read", 1, hex("4"), hex("2"), hex("2"), 3)
	raws := w.branchJobs()
	if len(raws) != before+1 {
		t.Fatalf("%d reads queued by the older one, want 1", len(raws)-before)
	}
	if order, _ := orderOf(t, raws[before]); order != w.row(t, 1).SourcePushOrder {
		t.Errorf("the read is made again for the push %d, want the last, %d", order, w.row(t, 1).SourcePushOrder)
	}
}

// A pull request opened while a read was running, from a newer read of the branch, has followed no later push than the read: the older commit is
// written over the newer one, and because pushes were numbered since, the branch is read once more, which puts it right and ends there.
func TestAReadThatMovedAPullRequestOpenedMeanwhileIsMadeAgain(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{tip: hex("3")}
	w.h.SetBrowserForTest(fb)
	w.pull(t, 1, "other", "main", "open")
	first := refEvent(t, w.recordedEvents(t, "refs/heads/topic", hex("0"), hex("3"))[0]).Order
	raw := fmt.Sprintf(`{"repository":%q,"branch":"topic","push_order":%d}`, w.repo.ID, first)
	write, err := w.h.SettleBranch(t.Context(), w.scope.Organization().ID(), []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	// The branch moves to where the pull request will be opened, and the push finds no pull request to follow it.
	fb.tip = hex("1")
	w.moved(t, "refs/heads/topic", hex("3"), hex("1"))
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		id := uuid.New()
		if ierr := w.insertPull(ctx, u, id, 2, "topic", "main"); ierr != nil {
			return ierr
		}
		_, serr := gitdb.New(u.Tx()).StampPullPushFloor(ctx, gitdb.StampPullPushFloorParams{OrgID: u.Organization(), ID: id, PushFloor: first})
		return serr
	})
	w.do(t, write)
	w.wants(t, "after the older read", 2, hex("3"), hex("2"), hex("2"), 2)
	if n := len(w.branchJobs()); n != 1 {
		t.Fatalf("%d reads queued by the one that moved it, want 1", n)
	}
	w.do(t, w.readBranch(t))
	w.wants(t, "after the read that was made again", 2, hex("1"), hex("2"), hex("2"), 3)
	if n := len(w.branchJobs()); n != 1 {
		t.Errorf("the reads did not end: %d queued", n)
	}
}

// A read that cannot be made now is tried again, counted, while a live pull request names the branch, and for a day in all, which an entry says.
func TestAReadOfABranchThatCannotBeMadeIsTriedAgainForADay(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{tipErr: gitview.ErrBusy}
	w.h.SetBrowserForTest(fb)
	w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	for try := 1; try <= 3; try++ {
		w.do(t, w.readBranch(t))
		raws := w.branchJobs()
		if _, retries := orderOf(t, raws[len(raws)-1]); len(raws) != try+1 || retries != try {
			t.Fatalf("after %d tries: %d jobs, the last with %d retries", try, len(raws), retries)
		}
	}
	queued := len(w.branchJobs())
	w.clk.Advance(25 * time.Hour)
	w.do(t, w.readBranch(t))
	if n := len(w.branchJobs()); n != queued || w.entriesOf(git.KindPullBranchEnded) != 1 {
		t.Errorf("after a day: %d jobs, had %d, and %d entries of an end", n, queued, w.entriesOf(git.KindPullBranchEnded))
	}
	closing := w.row(t, 1)
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		_, err := git.MovePull(ctx, u, uuid.New(), closing, pulls.EventClose)
		return err
	})
	w.do(t, w.readBranch(t))
	if n := len(w.branchJobs()); n != queued || w.entriesOf(git.KindPullBranchEnded) != 1 {
		t.Errorf("with no live pull request left: %d jobs, had %d, and %d entries of an end", n, queued, w.entriesOf(git.KindPullBranchEnded))
	}
}

// waitingRetries is how many reads of a branch wait in the real queue to be tried again after what a test did: one for each key, as the queue takes
// no second job for a key that waits (kernel/jobs).
func (w *mirrorWorld) waitingRetries() int {
	keys := map[string]bool{}
	for _, k := range w.jobs.dedups(git.KindPullBranch) {
		if strings.Contains(k, "/retry") {
			keys[k] = true
		}
	}
	return len(keys)
}

// Fifty pushes to a branch that cannot be read leave one read that is tried again, not fifty.
func TestManyPushesToABranchThatCannotBeReadLeaveOneReadThatIsTriedAgain(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{tipErr: gitview.ErrBusy})
	w.pull(t, 1, "topic", "main", "open")
	at := hex("1")
	for i := range 50 {
		next := fmt.Sprintf("%040x", 0xabc000+i)
		w.moved(t, "refs/heads/topic", at, next)
		w.do(t, w.readBranch(t))
		at = next
	}
	if n := w.waitingRetries(); n != 1 {
		t.Errorf("%d reads wait to be tried again after 50 pushes, want 1", n)
	}
}

// The one read that is tried again stands for the pushes that came after it. When its day is over and a pull request followed a later push, the
// tries begin again, at once and for a day of their own, at the last number, and nothing says they ended; the read then settles the branch.
func TestAReadThatIsGivenUpBeginsAgainAtTheLastPushWhenThereWasALaterOne(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{tipErr: gitview.ErrBusy}
	w.h.SetBrowserForTest(fb)
	w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	w.do(t, w.readBranch(t))
	raws := w.branchJobs()
	first := raws[len(raws)-1]
	w.clk.Advance(23 * time.Hour)
	w.moved(t, "refs/heads/topic", hex("5"), hex("4"))
	w.moved(t, "refs/heads/topic", hex("3"), hex("5"))
	w.clk.Advance(2 * time.Hour)
	queued := len(w.branchJobs())
	write, err := w.h.SettleBranch(t.Context(), w.scope.Organization().ID(), first)
	if err != nil {
		t.Fatal(err)
	}
	w.do(t, write)
	raws = w.branchJobs()
	if len(raws) != queued+1 {
		t.Fatalf("the read that was given up queued %d", len(raws)-queued)
	}
	if order, retries := orderOf(t, raws[len(raws)-1]); order != w.row(t, 1).SourcePushOrder || retries != 0 {
		t.Errorf("it began again at push %d with %d retries, want push %d and none", order, retries, w.row(t, 1).SourcePushOrder)
	}
	if n := w.entriesOf(git.KindPullBranchEnded); n != 0 {
		t.Errorf("%d entries say the reads ended", n)
	}
	// The day is a new one: a try that fails now is tried again.
	w.do(t, w.readBranch(t))
	if raws = w.branchJobs(); len(raws) != queued+2 {
		t.Errorf("the first try of the new day that failed queued %d", len(raws)-queued-1)
	}
	fb.tipErr, fb.tip = nil, hex("4")
	w.do(t, w.readBranch(t))
	if got := w.row(t, 1).Head; got != hex("4") {
		t.Errorf("the pull request is at %s, want the branch's %s", got, hex("4"))
	}
}

// The reads of a branch that are to run now are one job to the queue, whatever the push, so a burst of pushes costs one; another branch is another.
// A read that is tried again has a key of its own, so a new push never waits out its delay. A name as long as a name may be still gives a key
// the queue takes.
func TestABurstOfPushesToABranchQueuesOneReadThatWaitsBehindNoRetry(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{tipErr: gitview.ErrBusy})
	long := strings.Repeat("b", git.DefaultConfig().MaxBranchLength)
	w.pull(t, 1, long, "main", "open")
	w.moved(t, "refs/heads/"+long, hex("1"), hex("3"))
	w.do(t, w.readBranch(t))
	w.moved(t, "refs/heads/"+long, hex("3"), hex("4"))
	w.moved(t, "refs/heads/main", hex("2"), hex("5"))
	keys := w.jobs.dedups(git.KindPullBranch)
	if len(keys) != 4 || keys[0] == "" || keys[0] == keys[1] {
		t.Fatalf("the keys of a read and of its next try: %q", keys)
	}
	if keys[2] != keys[0] || keys[3] == keys[0] {
		t.Errorf("the keys of two pushes to a branch and one to another: %q", keys)
	}
	if longest := slices.MaxFunc(keys, func(a, b string) int { return len(a) - len(b) }); len(longest) > 200 {
		t.Errorf("a key of %d bytes", len(longest))
	}
}

// The one read of a burst carries the number of its first push. The later pushes are recorded in the other order than Git made them in, so the pull
// request is left at a commit that is not the branch's: the read finds it and is made again at the last number, which settles it.
func TestTheOneReadOfABurstSettlesThePushesThatCameAfterIt(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{tip: hex("4")})
	w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	first := w.readBranch(t)
	w.moved(t, "refs/heads/topic", hex("5"), hex("4"))
	w.moved(t, "refs/heads/topic", hex("3"), hex("5"))
	if got := w.row(t, 1).Head; got != hex("5") {
		t.Fatalf("the pull request follows the largest number: it is at %s", got)
	}
	queued := len(w.branchJobs()) // the queue of the tests keeps the jobs the real one finds waiting under the same key
	w.do(t, first)
	raws := w.branchJobs()
	if order, _ := orderOf(t, raws[len(raws)-1]); len(raws) != queued+1 || order != w.row(t, 1).SourcePushOrder {
		t.Fatalf("the read of the burst queued %d more, the last after push %d", len(raws)-queued, order)
	}
	w.do(t, w.readBranch(t))
	if got := w.row(t, 1).Head; got != hex("4") {
		t.Errorf("after the read of the burst the pull request is at %s, want the branch's %s", got, hex("4"))
	}
}

// A read of a branch has ten seconds and not the time of a run that reads many revisions.
func TestAReadOfABranchHasAShortTimeOfItsOwn(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{tip: hex("3")}
	w.h.SetBrowserForTest(fb)
	w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	w.readBranch(t)
	if fb.tipTime <= 0 || fb.tipTime > 10*time.Second {
		t.Errorf("a read of a branch was given %v", fb.tipTime)
	}
}

// The job that takes the revisions to read waits for a unit that gave revisions and has not committed. That unit queued no job of its own when this
// one was still waiting in the queue (one waits for a repository), so a job that looked before the commit, found nothing and ended would leave
// the revisions with no job to read them.
func TestTheClaimOfRevisionsWaitsForAPushThatIsBeingFollowed(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}})
	w.pull(t, 1, "topic", "main", "open")
	event := w.recordedEvents(t, "refs/heads/topic", hex("1"), hex("3"))[0]
	watch := testlib.Watch(t, w.appURL)
	followed, gate := make(chan struct{}), make(chan struct{})
	follow, claim := make(chan error, 1), make(chan error, 1)
	w.besideAsync(t, follow, func(ctx context.Context, u *work.Unit) error {
		err := w.h.FollowPush(ctx, u, event)
		close(followed)
		<-gate
		return err
	})
	<-followed
	w.besideAsync(t, claim, func(ctx context.Context, u *work.Unit) error {
		return w.h.SettlePulls(ctx, u, []byte(`{"repository":"`+w.repo.ID.String()+`"}`))
	})
	early := false
	for !early && watch.LockWaiters(t.Context()) < 1 {
		select {
		case err := <-claim:
			early = true
			t.Errorf("the claim ended before the push it was queued for was followed: %v", err)
		default:
		}
	}
	close(gate)
	if err := <-follow; err != nil {
		t.Fatal(err)
	}
	if !early {
		if err := <-claim; err != nil {
			t.Fatal(err)
		}
	}
	if n := w.jobs.count(git.KindPullRead); n != 1 {
		t.Errorf("%d reads of the revision the push gave were queued, want 1", n)
	}
}
