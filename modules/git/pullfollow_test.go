package git_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// recordedEvents records a push of one ref and answers the signals it sent, which the test delivers when it chooses.
func (w *mirrorWorld) recordedEvents(t *testing.T, ref, old, now string) [][]byte {
	t.Helper()
	w.events.take()
	w.recorded(t, map[string][2]string{ref: {old, now}})
	return w.events.take()
}

// deliver runs the subscriber for each signal, each in a unit of its own.
func (w *mirrorWorld) deliver(t *testing.T, events ...[]byte) {
	t.Helper()
	follow(t, w.h, func(fn func(ctx context.Context, u *work.Unit) error) error { return w.tryIn(t.Context(), fn) }, events)
}

// The signals of pushes reach the subscriber in any order and more than once: a push that was recorded earlier than one the pull request
// follows already is ignored, and one that was delivered before is ignored, so the pull request ends where the last push left it, with one
// revision for each push that moved it, however the signals came.
func TestSignalsOfPushesDeliveredOutOfOrderAndTwiceLeaveThePullRequestWhereTheLastPushLeftIt(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}})
	id := w.pull(t, 1, "topic", "main", "open")
	first := w.recordedEvents(t, "refs/heads/topic", hex("1"), hex("3"))
	second := w.recordedEvents(t, "refs/heads/topic", hex("3"), hex("4"))
	third := w.recordedEvents(t, "refs/heads/topic", hex("4"), hex("5"))
	if a, b, c := refEvent(t, first[0]).Order, refEvent(t, second[0]).Order, refEvent(t, third[0]).Order; a >= b || b >= c {
		t.Fatalf("the pushes were numbered %d, %d, %d: want each later than the one before", a, b, c)
	}
	w.deliver(t, third[0], second[0], first[0], third[0], first[0])
	w.wants(t, "after the signals of three pushes, the last first", 1, hex("5"), hex("2"), hex("2"), 2)
	w.wantsRevision(t, "the revision the last push gave", id, 1, 2, hex("5"), false)
	if got := w.entriesOf(git.KindPullsMoved); got != 1 {
		t.Errorf("%d entries of pull requests that followed a push, want the one of the push the pull request followed", got)
	}
	if got := w.row(t, 1).SourcePushOrder; got != refEvent(t, third[0]).Order {
		t.Errorf("the pull request follows the push numbered %d, want the last, %d", got, refEvent(t, third[0]).Order)
	}
}

// A branch that was made or deleted moves no tip: a live pull request that names it is left as it is, and only the number of the push it
// has followed moves, so that a read of the tips made before the push does not write over it. Each is a push the pull request has followed.
func TestAPushThatMakesOrDeletesABranchLeavesThePullRequestAsItIsAndMovesItsNumber(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}})
	w.pull(t, 1, "topic", "main", "open")
	zero := hex("0")
	deleted := w.recordedEvents(t, "refs/heads/topic", hex("1"), zero)
	w.deliver(t, deleted...)
	w.wants(t, "after the branch was deleted", 1, hex("1"), hex("2"), hex("2"), 1)
	if got := w.row(t, 1).SourcePushOrder; got != refEvent(t, deleted[0]).Order {
		t.Errorf("after a deletion the pull request follows the push numbered %d, want %d", got, refEvent(t, deleted[0]).Order)
	}
	made := w.recordedEvents(t, "refs/heads/topic", zero, hex("7"))
	w.deliver(t, made...)
	w.wants(t, "after the branch was made again", 1, hex("1"), hex("2"), hex("2"), 1)
	if got := w.row(t, 1).SourcePushOrder; got != refEvent(t, made[0]).Order {
		t.Errorf("after the branch was made the pull request follows the push numbered %d, want %d", got, refEvent(t, made[0]).Order)
	}
	if n := w.entriesOf(git.KindPullRevised); n != 0 || w.entriesOf(git.KindPullsMoved) != 2 || !strings.Contains(lastFacts(w, git.KindPullsMoved), `"pulls":0`) {
		t.Errorf("%d entries of a revision after a branch was made and deleted, and the push entries: %d, the last %s", n, w.entriesOf(git.KindPullsMoved), lastFacts(w, git.KindPullsMoved))
	}
}

// A push that leaves the branch at the commit the pull request holds gives it no revision, and still moves the number of the push it has
// followed: that is what tells a read of the tips that was made before it that a later push came (D3).
func TestAPushThatLeavesTheBranchWhereThePullRequestHoldsItMovesOnlyItsNumber(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}})
	w.pull(t, 1, "topic", "main", "open")
	before := w.row(t, 1).SourcePushOrder
	events := w.recordedEvents(t, "refs/heads/topic", hex("3"), hex("1"))
	w.deliver(t, events...)
	got := w.row(t, 1)
	if got.RevisionCount != 1 || got.SourcePushOrder != refEvent(t, events[0]).Order || got.SourcePushOrder <= before {
		t.Errorf("after a push to the tip it holds: %+v (the number was %d)", got, before)
	}
	if !strings.Contains(lastFacts(w, git.KindPullsMoved), `"pulls":0`) || w.entriesOf(git.KindPullRevised) != 0 {
		t.Errorf("the entry of a push that moved no pull request: %s", lastFacts(w, git.KindPullsMoved))
	}
}

// The signal of a push may arrive once its repository is in the trash. It is followed there, so a repository that is restored has its pull requests
// where their branches are.
func TestAPushWhoseSignalArrivesInTheTrashIsFollowedSoARestoreShowsIt(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{tip: hex("4"), got: gitview.Compare{MergeBase: hex("9")}})
	w.pull(t, 1, "topic", "main", "open")
	repo := w.repo
	late := w.recordedEvents(t, "refs/heads/topic", hex("1"), hex("3"))
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		repo, err = w.h.Trash(ctx, u, repo.ID, repo.Version)
		return err
	})
	w.deliver(t, late...)
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.Restore(ctx, u, repo.ID, repo.Version, "")
		return err
	})
	if got := w.row(t, 1).Head; got != hex("3") {
		t.Errorf("after the restore the pull request is at %s, want the push's %s", got, hex("3"))
	}
	w.do(t, w.readBranch(t))
	if got := w.row(t, 1).Head; got != hex("4") {
		t.Errorf("after the read of the branch it is at %s, want %s", got, hex("4"))
	}
}

// A repository that is being purged is followed by no one: the signal of a push is ignored, with no pull request row written.
func TestTheSubscriberDoesNothingForARepositoryBeingPurged(t *testing.T) {
	w := newMirrorWorldWith(t, git.Config{EraseBatch: 1})
	w.h.SetBrowserForTest(&cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}})
	w.pull(t, 1, "topic", "main", "open")
	w.pull(t, 2, "other", "main", "open")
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
		t.Fatal("a purge of two pull requests in batches of one was done in its first unit")
	}
	w.deliver(t, append(w.recordedEvents(t, "refs/heads/topic", hex("1"), hex("3")), w.recordedEvents(t, "refs/heads/other", hex("1"), hex("3"))...)...)
	for _, number := range []int32{1, 2} {
		w.do(t, func(ctx context.Context, u *work.Unit) error {
			// A pull request the first batch of the purge erased is not there to be followed.
			row, err := gitdb.New(u.Tx()).GetPullRequest(ctx, gitdb.GetPullRequestParams{OrgID: u.Organization(), RepositoryID: w.repo.ID, Number: number})
			if err == nil && (row.RevisionCount != 1 || row.SourcePushOrder != 0) {
				t.Errorf("pull request %d was followed in a repository that is being purged: %+v", number, row)
			}
			return nil
		})
	}
	if n := w.entriesOf(git.KindPullsMoved); n != 0 {
		t.Errorf("%d entries of a push followed in a repository that is being purged", n)
	}
}

// A read of a branch that was made before the purge of its repository began writes nothing after it: no pull request the purge has not erased yet
// is moved, no revision made and no job queued.
func TestTheReadOfABranchWritesNothingInARepositoryBeingPurged(t *testing.T) {
	w := newMirrorWorldWith(t, git.Config{EraseBatch: 1})
	w.h.SetBrowserForTest(&cmpBrowser{tip: hex("4")})
	w.pull(t, 1, "topic", "main", "open")
	w.pull(t, 2, "other", "topic", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	write := w.readBranch(t)
	trashed := w.repo
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		trashed, err = w.h.Trash(ctx, u, trashed.ID, trashed.Version)
		return err
	})
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.Purge(ctx, u, trashed.ID, trashed.Version, trashed.Name)
		return err
	})
	queued := len(w.branchJobs())
	w.do(t, write)
	left := 0
	for _, number := range []int32{1, 2} {
		w.do(t, func(ctx context.Context, u *work.Unit) error {
			row, err := gitdb.New(u.Tx()).GetPullRequest(ctx, gitdb.GetPullRequestParams{OrgID: u.Organization(), RepositoryID: w.repo.ID, Number: number})
			if tenancy.IsNoRows(err) {
				return nil // the first batch of the purge erased it
			}
			if err != nil {
				return err
			}
			left++
			if at := map[int32]string{1: row.Head, 2: row.Base}[number]; at != hex("3") {
				t.Errorf("pull request %d was moved to %s in a repository that is being purged", number, at)
			}
			return nil
		})
	}
	if left == 0 {
		t.Fatal("the purge left no pull request to look at")
	}
	if n := w.entriesOf(git.KindPullsRetipped); n != 0 || len(w.branchJobs()) != queued {
		t.Errorf("%d entries of pull requests brought to the branch, %d jobs queued", n, len(w.branchJobs())-queued)
	}
}

// Of the pushes of a repository the one that was recorded later wins even when the record of the earlier one commits after the pull
// request was opened: a pull request opened from a read of Git made after a push is not moved back by the signal of an earlier push.
func TestAPullRequestOpenedFromAFresherReadIsNotMovedBackBySignalsOfEarlierPushes(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}})
	earlier := w.recordedEvents(t, "refs/heads/topic", hex("1"), hex("3"))
	var floor int64
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		floor, err = git.PushFloor(ctx, u)
		return err
	})
	if floor != refEvent(t, earlier[0]).Order {
		t.Fatalf("the floor is %d, want the number of the last push, %d", floor, refEvent(t, earlier[0]).Order)
	}
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		found, _, err := w.h.LookupRepo(ctx, u, w.repo.ID)
		if last := found.Attributes[git.AttributeLastPush]; last != strconv.FormatInt(floor, 10) {
			t.Errorf("the lookup of the repository says %q is the last push, want %d", last, floor)
		}
		return err
	})
	id := uuid.New()
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		if err := w.insertPull(ctx, u, id, 1, "topic", "main"); err != nil {
			return err
		}
		_, err := gitdb.New(u.Tx()).StampPullPushFloor(ctx, gitdb.StampPullPushFloorParams{OrgID: u.Organization(), ID: id, PushFloor: floor})
		return err
	})
	w.deliver(t, earlier...)
	w.wants(t, "after the signal of the push the pull request was opened after", 1, hex("1"), hex("2"), hex("2"), 1)
}

// The push record touches no pull request and takes no pull lock, ever: no statement of its unit names a table of the pull requests (a lock of
// the table is held from the first statement that names it to the end of the unit), and no advisory lock is taken, for pushes of one ref and of
// several, with and without live pull requests on them. The probe is proved by the controls: the same unit that then takes the pull lock, or reads
// a pull request, is seen to hold what the push record does not.
func TestThePushRecordTouchesNoPullRequestAndTakesNoPullLock(t *testing.T) {
	w := newMirrorWorld(t)
	w.pull(t, 1, "topic", "main", "open")
	w.pull(t, 2, "other", "main", "open")
	zero := hex("0")
	cases := []struct {
		name  string
		pulls bool
		refs  map[string][2]string
	}{
		{"one ref no pull request names", true, map[string][2]string{"refs/heads/free": {zero, hex("3")}}},
		{"one ref a pull request names", true, map[string][2]string{"refs/heads/topic": {hex("1"), hex("3")}}},
		{"several refs, two that pull requests name", true, map[string][2]string{
			"refs/heads/topic": {hex("3"), hex("4")}, "refs/heads/other": {hex("1"), hex("4")}, "refs/heads/main": {hex("2"), hex("4")}, "refs/tags/v1": {zero, hex("4")},
		}},
		{"a ref a pull request names is deleted", true, map[string][2]string{"refs/heads/topic": {hex("4"), zero}}},
	}
	// The kernel takes locks of its own to begin a unit: what a statement of the module adds to them is what is looked for.
	for _, c := range cases {
		w.do(t, func(ctx context.Context, u *work.Unit) error {
			begun := wall.LocksHeld(ctx, t, u.Tx(), "git", "pull_")
			if err := w.h.RecordTransport(ctx, u, w.repo.ID, c.refs); err != nil {
				return err
			}
			if held := wall.LocksHeld(ctx, t, u.Tx(), "git", "pull_"); !slices.Equal(held, begun) {
				t.Errorf("%s: the unit held %q when it began and holds %q after the push record", c.name, begun, held)
			}
			return nil
		})
	}
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		begun := wall.LocksHeld(ctx, t, u.Tx(), "git", "pull_")
		if err := w.h.HoldPullLock(ctx, u, w.repo.ID); err != nil {
			return err
		}
		if held := wall.LocksHeld(ctx, t, u.Tx(), "git", "pull_"); len(held) != len(begun)+1 {
			t.Errorf("the pull lock is not seen by the probe: %q after %q", held, begun)
		}
		if _, err := gitdb.New(u.Tx()).GetPullRequest(ctx, gitdb.GetPullRequestParams{OrgID: u.Organization(), RepositoryID: w.repo.ID, Number: 1}); err != nil {
			return err
		}
		if held := wall.LocksHeld(ctx, t, u.Tx(), "git", "pull_"); !slices.ContainsFunc(held, func(l string) bool { return strings.HasPrefix(l, "relation pull_requests") }) {
			t.Errorf("a read of a pull request is not seen by the probe: %q", held)
		}
		return nil
	})
}

// Every writer of the pull requests of a repository takes the pull lock of the repository first, before any row, so they wait in one line and
// none waits in a circle: with the lock held, the subscriber of two pushes of branches whose pull requests are in opposite orders of their ids, the
// write of a settle, and a purge step all queue on the lock (the test sees each waiting, and counts no pause) and, when it is let go, all end.
func TestTheSubscriberTheWriteOfASettleAndAPurgeStepAllWaitForTheLockOfTheRepositoryInOneLine(t *testing.T) {
	w := newMirrorWorldWith(t, git.Config{EraseBatch: 1000})
	w.h.SetBrowserForTest(&cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}})
	w.pull(t, 1, "r1", "main", "open")
	w.pull(t, 2, "r2", "main", "open")
	w.moved(t, "refs/heads/r1", hex("1"), hex("3"))
	one := w.recordedEvents(t, "refs/heads/r1", hex("3"), hex("4"))
	two := w.recordedEvents(t, "refs/heads/r2", hex("1"), hex("3"))
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		return w.h.SettlePulls(ctx, u, []byte(`{"repository":"`+w.repo.ID.String()+`"}`))
	})
	read := w.jobs.payloads(t, git.KindPullRead)
	write, err := w.h.ReadPulls(t.Context(), w.scope.Organization().ID(), read[len(read)-1])
	if err != nil || write == nil {
		t.Fatalf("the read of the settle: %v", err)
	}
	watch := testlib.Watch(t, w.appURL)
	release, holder := w.holdPullLock(t)
	const waiting = 3
	ended := make(chan error, waiting)
	w.besideAsync(t, ended, func(ctx context.Context, u *work.Unit) error { return w.h.FollowPush(ctx, u, one[0]) })
	w.besideAsync(t, ended, func(ctx context.Context, u *work.Unit) error { return w.h.FollowPush(ctx, u, two[0]) })
	w.besideAsync(t, ended, write)
	for watch.LockWaiters(t.Context()) < waiting {
		select {
		case err := <-ended:
			t.Fatalf("a writer of pull requests ended while the lock of the repository was held: %v", err)
		default:
		}
	}
	release()
	if err := <-holder; err != nil {
		t.Fatal(err)
	}
	for range waiting {
		if err := <-ended; err != nil {
			t.Errorf("a writer that waited for the lock: %v", err)
		}
	}
}

// A purge step takes the pull lock of the repository first and then the rows it erases, as every writer does, so it waits in the line of
// the others and not in a circle.
func TestAPurgeStepWaitsForThePullLockOfTheRepositoryBeforeItErasesAnything(t *testing.T) {
	w := newMirrorWorldWith(t, git.Config{EraseBatch: 1})
	w.pull(t, 1, "topic", "main", "open")
	w.pull(t, 2, "other", "main", "open")
	trashed := w.repo
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		trashed, err = w.h.Trash(ctx, u, trashed.ID, trashed.Version)
		return err
	})
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.Purge(ctx, u, trashed.ID, trashed.Version, trashed.Name)
		return err
	})
	step := w.jobs.payloads(t, git.KindRepositoryPurge)[0]
	watch := testlib.Watch(t, w.appURL)
	release, holder := w.holdPullLock(t)
	ended := make(chan error, 1)
	w.besideAsync(t, ended, func(ctx context.Context, u *work.Unit) error { return w.h.PurgeStep(ctx, u, step) })
	for watch.LockWaiters(t.Context()) < 1 {
		select {
		case err := <-ended:
			t.Fatalf("a purge step ended while the pull lock was held: %v", err)
		default:
		}
	}
	release()
	if err := <-holder; err != nil {
		t.Fatal(err)
	}
	if err := <-ended; err != nil {
		t.Errorf("the purge step: %v", err)
	}
}

// Every unit of a purge waits for the pull lock holding no lock of the repository's own row: an opening that holds the pull lock then needs that
// row, and would wait in a circle with a purge that held it. While each unit waits, another locks the row at once.
func TestAPurgeThatWaitsForThePullLockHoldsNoLockOfTheRowOfTheRepository(t *testing.T) {
	w := newMirrorWorldWith(t, git.Config{EraseBatch: 1})
	for i := range 4 {
		w.pull(t, int32(i+1), "topic"+string(rune('a'+i)), "main", "open")
	}
	trashed := w.repo
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		trashed, err = w.h.Trash(ctx, u, trashed.ID, trashed.Version)
		return err
	})
	inTrash := func(ctx context.Context, u *work.Unit) error {
		_, err := gitdb.New(u.Tx()).LockTrashed(ctx, gitdb.LockTrashedParams{OrgID: u.Organization(), ID: trashed.ID})
		return err
	}
	purging := func(ctx context.Context, u *work.Unit) error {
		_, err := gitdb.New(u.Tx()).LockPurging(ctx, gitdb.LockPurgingParams{OrgID: u.Organization(), ID: trashed.ID})
		return err
	}
	watch := testlib.Watch(t, w.appURL)
	for _, c := range []struct {
		name string
		row  func(ctx context.Context, u *work.Unit) error
		unit func(ctx context.Context, u *work.Unit) error
	}{
		{"the purge", inTrash, func(ctx context.Context, u *work.Unit) error {
			_, err := w.h.Purge(ctx, u, trashed.ID, trashed.Version, trashed.Name)
			return err
		}},
		{"the purge asked for again", purging, func(ctx context.Context, u *work.Unit) error {
			_, err := w.h.RepurgeForTest(ctx, u, trashed.ID, trashed.Name)
			return err
		}},
		{"the job of the purge", purging, func(ctx context.Context, u *work.Unit) error {
			return w.h.PurgeStep(ctx, u, []byte(`{"repository":"`+trashed.ID.String()+`"}`))
		}},
	} {
		release, holder := w.holdPullLock(t)
		ended := make(chan error, 1)
		w.besideAsync(t, ended, c.unit)
		for watch.LockWaiters(t.Context()) < 1 {
			select {
			case err := <-ended:
				t.Fatalf("%s ended while the pull lock was held: %v", c.name, err)
			default:
			}
		}
		units, _ := w.beside(t)
		ctx, cancel := context.WithTimeout(actortest.User(context.Background(), uuid.New(), uuid.New()), pushBudget)
		if err := units.Do(ctx, w.scope, false, c.row); err != nil {
			t.Errorf("%s: the row of the repository could not be locked while it waited for the pull lock: %v", c.name, err)
		}
		cancel()
		release()
		if err := <-holder; err != nil {
			t.Fatal(err)
		}
		if err := <-ended; err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// A purge whose job was lost is begun on again: the same request that began it, made again for a repository that is being purged, queues the
// next step, and the steps run to the end of the purge; for a repository that is not being purged, or the wrong name, it does nothing.
func TestAPurgeWhoseJobWasLostIsDrivenOnByAskingAgain(t *testing.T) {
	w := newMirrorWorldWith(t, git.Config{EraseBatch: 1})
	for i := range 3 {
		w.pull(t, int32(i+1), "topic"+string(rune('a'+i)), "main", "open")
	}
	trashed := w.repo
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		trashed, err = w.h.Trash(ctx, u, trashed.ID, trashed.Version)
		return err
	})
	var found bool
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		found, err = w.h.RepurgeForTest(ctx, u, trashed.ID, trashed.Name)
		return err
	})
	if found {
		t.Error("a repository that is in the trash and is not being purged was driven on")
	}
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.Purge(ctx, u, trashed.ID, trashed.Version, trashed.Name)
		return err
	})
	queued := w.jobs.count(git.KindRepositoryPurge)
	if queued != 1 {
		t.Fatalf("%d steps queued by the purge, want the first", queued)
	}
	// The job is lost: nothing runs it. The request made again queues the next step.
	if err := w.try(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.RepurgeForTest(ctx, u, trashed.ID, "not the name")
		return err
	}); !errors.Is(err, git.ErrConfirm) {
		t.Errorf("a purge driven on with the wrong name: %v", err)
	}
	if w.jobs.count(git.KindRepositoryPurge) != queued {
		t.Error("a purge driven on with the wrong name queued a step")
	}
	for step := 0; step < 10 && w.pullsOf(t, trashed.ID, 3) > 0; step++ {
		w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
			found, err = w.h.RepurgeForTest(ctx, u, trashed.ID, trashed.Name)
			return err
		})
		if !found {
			break
		}
		raws := w.jobs.payloads(t, git.KindRepositoryPurge)
		if err := w.try(t, func(ctx context.Context, u *work.Unit) error { return w.h.PurgeStep(ctx, u, raws[len(raws)-1]) }); err != nil {
			t.Fatal(err)
		}
	}
	if left := w.pullsOf(t, trashed.ID, 3); left != 0 {
		t.Errorf("%d pull requests of the purged repository are left after the purge was driven on", left)
	}
	if w.entriesOf(git.KindPurged) != 1 {
		t.Errorf("%d entries of a finished purge, want 1", w.entriesOf(git.KindPurged))
	}
}

// Who pushed the branches of a repository goes with it, a batch at a time, and a branch that is deleted has nobody.
func TestThePushersOfARepositoryGoWithItABatchAtATime(t *testing.T) {
	w := newMirrorWorldWith(t, git.Config{EraseBatch: 1})
	branches := []string{"a", "b", "c", "d"}
	known := func() int {
		n := 0
		w.do(t, func(ctx context.Context, u *work.Unit) error {
			n = 0
			for _, b := range branches {
				_, err := gitdb.New(u.Tx()).BranchPusher(ctx, gitdb.BranchPusherParams{OrgID: u.Organization(), RepositoryID: w.repo.ID, Branch: b, Commit: hex("2")})
				if err == nil {
					n++
				} else if !tenancy.IsNoRows(err) {
					return err
				}
			}
			return nil
		})
		return n
	}
	for _, b := range branches {
		w.moved(t, "refs/heads/"+b, hex("1"), hex("2"))
	}
	w.moved(t, "refs/tags/a", hex("1"), hex("2"))
	if n := known(); n != 4 {
		t.Fatalf("the pushers of %d branches are known, want 4", n)
	}
	w.moved(t, "refs/heads/d", hex("2"), strings.Repeat("0", 40))
	if n := known(); n != 3 {
		t.Errorf("after a branch was deleted %d are known, want 3", n)
	}
	trashed := w.repo
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		trashed, err = w.h.Trash(ctx, u, trashed.ID, trashed.Version)
		return err
	})
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.Purge(ctx, u, trashed.ID, trashed.Version, trashed.Name)
		return err
	})
	for want := 2; want >= 0; want-- {
		if n := known(); n != want {
			t.Errorf("%d are left, want %d", n, want)
		}
		raws := w.jobs.payloads(t, git.KindRepositoryPurge)
		w.do(t, func(ctx context.Context, u *work.Unit) error { return w.h.PurgeStep(ctx, u, raws[len(raws)-1]) })
	}
	if w.entriesOf(git.KindPurged) != 1 {
		t.Errorf("%d entries of a finished purge, want 1", w.entriesOf(git.KindPurged))
	}
}

// A revision a cause outside the revision keeps from being read (the storage is not ready, or busy) is put off with a wait that doubles, and
// when it has been put off for a day it is given up on as unread with the reason unavailable, and an entry says so; a push gives it a fresh try.
func TestARevisionThatCannotBeReadForADayIsGivenUpOnAsUnavailable(t *testing.T) {
	for _, c := range []struct {
		name  string
		cause error
	}{{"the storage is not ready", gitview.ErrNotReady}, {"the storage is busy", gitview.ErrBusy}} {
		cause := c.cause
		t.Run(c.name, func(t *testing.T) {
			w := newMirrorWorld(t)
			fb := &cmpBrowser{err: cause}
			w.h.SetBrowserForTest(fb)
			id := w.pull(t, 1, "topic", "main", "open")
			w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
			start := w.clk.Now()
			for w.clk.Now().Sub(start) < 23*time.Hour {
				w.settleLater(t)
				w.clk.Advance(10 * time.Minute)
				if rev := w.revisions(t, id)[1]; !rev.IsPending || rev.IsUnread || rev.SettleAttempts != 0 {
					t.Fatalf("after %s: %+v", w.clk.Now().Sub(start), rev)
				}
			}
			w.clk.Advance(61 * time.Minute)
			w.settleLater(t)
			rev := w.revisions(t, id)[1]
			if rev.IsPending || !rev.IsUnread || rev.UnreadReason != "unavailable" || rev.SettleAttempts != 0 {
				t.Fatalf("after a day: %+v", rev)
			}
			if !strings.Contains(lastFacts(w, git.KindPullUnread), `"reason":"unavailable"`) || !strings.Contains(lastFacts(w, git.KindPullUnread), `"given_up":true`) {
				t.Errorf("the entry of the revision given up on: %s", lastFacts(w, git.KindPullUnread))
			}
			fb.err = nil
			fb.got = gitview.Compare{MergeBase: hex("9")}
			w.moved(t, "refs/heads/topic", hex("3"), hex("4"))
			if rev = w.revisions(t, id)[1]; !rev.IsPending || rev.IsUnread || rev.SettleDeferredAt != nil {
				t.Errorf("after a push the revision is not tried again: %+v", rev)
			}
		})
	}
}

// A failure of the command Git ran for the revision is the revision's own cause: it is charged an attempt each time, and given up on at the
// cap with the reason git_failed.
func TestARevisionWhoseGitCommandFailsIsChargedAndGivenUpOn(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{err: gitview.ErrCommandFailed})
	id := w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	w.readUntilGivenUpFor(t, id, "git_failed")
}

// A read that took longer than the role allows one read (it says it was too slow) is the revision's own cause too: charged each time, given up
// on at the cap with the reason too_slow, and not mistaken for the size of the read.
func TestARevisionThatIsAlwaysTooSlowReachesItsAttemptCap(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{err: gitview.ErrTooSlow})
	id := w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	w.readUntilGivenUpFor(t, id, "too_slow")
}

// The limit of one read is less than the time of a run: a module whose read may use the whole run is refused at its start.
func TestAModuleWhoseReadMayUseAWholeRunIsRefusedAtItsStart(t *testing.T) {
	for _, cfg := range []git.Config{
		{PullSettleBudget: time.Second, PullReadLimit: time.Second},
		{PullSettleBudget: time.Second, PullReadLimit: 2 * time.Second},
	} {
		if _, err := git.NewOnDisk(cfg, &nothingDisk{}, &fakeQueue{}); err == nil {
			t.Errorf("a read limit of %s for a run of %s was accepted", cfg.PullReadLimit, cfg.PullSettleBudget)
		}
	}
	if _, err := git.NewOnDisk(git.Config{PullSettleBudget: 2 * time.Second, PullReadLimit: time.Second}, &nothingDisk{}, &fakeQueue{}); err != nil {
		t.Errorf("a read limit less than the run was refused: %v", err)
	}
}

// A run that used its time gives back the revisions it did not reach and the one it was reading, and they wait a few seconds: the next run does
// not take them at once, as a run that never reads anything would loop.
func TestRevisionsGivenBackByARunThatRanOutOfTimeWaitBeforeTheyAreTakenAgain(t *testing.T) {
	w := newMirrorWorldWith(t, git.Config{PullSettleBudget: time.Millisecond, PullReadLimit: time.Microsecond})
	w.h.SetBrowserForTest(&cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}, slow: true})
	w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	w.settle(t)
	if got := w.claimReads(t); got != 0 {
		t.Errorf("the revisions given back were taken at once: %d reads", got)
	}
	w.clk.Advance(5 * time.Second)
	if got := w.claimReads(t); got != 1 {
		t.Errorf("the revisions given back were not taken after their wait: %d reads", got)
	}
}

// Two retips of the same pull request at the same revision and numbers of push are one job to the queue (they have the same key), and the
// next try of each is another (the key says which try).
func TestRetipsOfTheSamePullRequestAtTheSameRevisionShareAKey(t *testing.T) {
	s := newHeldServer(t)
	expect(t, "opened", openPull(t, s.w, openFresh), 201, "number", "1")
	first := s.q.dedups(git.KindPullRetip)
	if len(first) != 1 || first[0] == "" {
		t.Fatalf("the keys of the retips the opening queued: %q", first)
	}
	s.fb.mu.Lock()
	s.fb.err = gitview.ErrBusy
	s.fb.mu.Unlock()
	raw := s.q.rawPayloads(git.KindPullRetip)[0]
	for range 2 {
		if err := s.retip(t, raw); err != nil {
			t.Fatal(err)
		}
	}
	keys := s.q.dedups(git.KindPullRetip)
	if len(keys) != 3 || keys[1] == "" || keys[1] != keys[2] || keys[1] == keys[0] {
		t.Errorf("the keys of the retips: %q, want the two tries of the same job to share one that is not the first's", keys)
	}
}

// A retip is given up on after a day of reads that could not be made: no more is queued and an entry says so.
func TestARetipIsGivenUpOnAfterADayOfReadsThatCouldNotBeMade(t *testing.T) {
	s := newHeldServer(t)
	expect(t, "opened", openPull(t, s.w, openFresh), 201, "number", "1")
	s.fb.mu.Lock()
	s.fb.err = gitview.ErrBusy
	s.fb.mu.Unlock()
	for range 23 {
		raws := s.q.rawPayloads(git.KindPullRetip)
		if err := s.retip(t, raws[len(raws)-1]); err != nil {
			t.Fatal(err)
		}
		s.w.clk.Advance(time.Hour)
	}
	if n := countOf(s.rec, git.KindPullRetipEnded); n != 0 {
		t.Fatalf("a retip was given up on after 23 hours: %d entries", n)
	}
	s.w.clk.Advance(2 * time.Hour)
	before := len(s.q.rawPayloads(git.KindPullRetip))
	if err := s.retip(t, s.q.rawPayloads(git.KindPullRetip)[before-1]); err != nil {
		t.Fatal(err)
	}
	if n := countOf(s.rec, git.KindPullRetipEnded); n != 1 || len(s.q.rawPayloads(git.KindPullRetip)) != before {
		t.Errorf("after a day: %d entries of an end, %d jobs queued since", n, len(s.q.rawPayloads(git.KindPullRetip))-before)
	}
}

// The sequence the number of the push exists for: a pull request is opened from a read of the branch at A; a push moves the branch to B and
// the subscriber finds no pull request to follow it; the retip job reads B; a push moves the branch back to A, which the pull request holds,
// so it gets no revision but its number of the push moves; and then the retip writes. It must write nothing: the branch is at A.
func TestARetipThatReadBetweenAPushAwayAndAPushBackWritesNothing(t *testing.T) {
	s := newHeldServer(t)
	s.git.armed.Store(true)
	opened := make(chan answer, 1)
	go func() { opened <- openPull(t, s.w, openFresh) }()
	<-s.git.reading
	s.git.armed.Store(false)
	away := hex("b")
	if err := s.pushTo("fresh", tipSource, away); err != nil {
		t.Fatal(err)
	}
	s.git.release <- struct{}{}
	expect(t, "opened at the commits it read", <-opened, 201, "number", "1", "head", tipSource, "revisions", "1")
	raws := s.q.rawPayloads(git.KindPullRetip)
	if len(raws) != 1 {
		t.Fatalf("%d retip jobs queued by the opening, want 1", len(raws))
	}
	write, err := s.h.RetipPull(t.Context(), s.w.scope.Organization().ID(), raws[0])
	if err != nil || write == nil {
		t.Fatalf("the retip read the branch at %s and has something to write: %v", away[:4], err)
	}
	if err = s.pushTo("fresh", away, tipSource); err != nil {
		t.Fatal(err)
	}
	expect(t, "a push back to the commit it holds gives no revision", s.w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "head", tipSource, "revisions", "1")
	if err = s.units.Do(t.Context(), s.w.scope, false, write); err != nil {
		t.Fatal(err)
	}
	expect(t, "the retip wrote nothing", s.w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "head", tipSource, "revisions", "1")
	if n := countOf(s.rec, git.KindPullRetipped); n != 0 {
		t.Errorf("%d entries of a retip, want none", n)
	}
}

// runReads runs every job that reads where branches are (of a pull request that was opened, and of a branch that was pushed to) that was queued
// since it last ran them, and the ones those queue, until none is left, as the queue would: each job once.
func (s *heldServer) runReads(t *testing.T) {
	t.Helper()
	const most = 20
	for done := false; !done; {
		done = true
		for kind, run := range map[string]func(*testing.T, []byte) error{git.KindPullRetip: s.retip, git.KindPullBranch: s.settleBranch} {
			for ; s.readsRun[kind] < len(s.q.rawPayloads(kind)); s.readsRun[kind]++ {
				if s.readsRun[kind] == most {
					t.Fatalf("more than %d jobs of the kind %s: they queue one another without end", most, kind)
				}
				if err := run(t, s.q.rawPayloads(kind)[s.readsRun[kind]]); err != nil {
					t.Fatal(err)
				}
				done = false
			}
		}
	}
}

// move is a push that moves a branch from one commit to another.
type move struct{ from, to string }

// A push is numbered when it is recorded, after Git moved the branch, so pushes that come together can be numbered in another order than Git
// made them in, and their signals delivered in any order again. Whatever the numbers and the deliveries, the pull request ends at the commit
// the branch is at, on the side of its source and of its target, and a branch deleted and made again is followed to its new commit. The moves of
// each case are in the order of their numbers; at is where Git left the branch. The reads the signals queue run after all of them, or after each.
func TestAPullRequestEndsWhereTheBranchIsWhateverTheOrderItsPushesWereNumberedAndDeliveredIn(t *testing.T) {
	zero, b, c, d := hex("0"), hex("b"), hex("c"), hex("d")
	for _, k := range []struct {
		name  string
		moves []move
		order []int
		at    string
	}{
		{"the second push is numbered first", []move{{b, c}, {tipSource, b}}, []int{0, 1}, c},
		{"the second push is numbered first and delivered last", []move{{b, c}, {tipSource, b}}, []int{1, 0}, c},
		{"the third of three is numbered first", []move{{c, d}, {tipSource, b}, {b, c}}, []int{0, 1, 2}, d},
		{"the third of three is numbered first and delivered last", []move{{c, d}, {tipSource, b}, {b, c}}, []int{1, 2, 0}, d},
		{"a push away and one back, the one back numbered first", []move{{b, tipSource}, {tipSource, b}}, []int{0, 1}, tipSource},
		{"a push away and one back, the one back numbered first and delivered last", []move{{b, tipSource}, {tipSource, b}}, []int{1, 0}, tipSource},
		{"the branch is deleted and made again", []move{{tipSource, zero}, {zero, b}}, []int{0, 1}, b},
		{"the branch is deleted and made again, delivered the other way", []move{{tipSource, zero}, {zero, b}}, []int{1, 0}, b},
		{"the making is numbered before the deletion", []move{{zero, b}, {tipSource, zero}}, []int{0, 1}, b},
		{"the making is numbered before the deletion and delivered last", []move{{zero, b}, {tipSource, zero}}, []int{1, 0}, b},
	} {
		for side, body := range map[string]string{
			"head": `{"title":"Source","source_branch":"topic","target_branch":"other"}`, "base": `{"title":"Target","source_branch":"fresh","target_branch":"topic"}`,
		} {
			for when, each := range map[string]bool{"read after all": false, "read after each": true} {
				t.Run(k.name+", "+side+", "+when, func(t *testing.T) {
					s := newHeldServer(t)
					expect(t, "opened", openPull(t, s.w, body), 201, "number", "1", side, tipSource)
					s.runReads(t)
					s.fb.setTip("topic", k.at)
					s.deliverNumbered(t, k.moves, k.order, each)
					expect(t, "the pull request is where the branch is", s.w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, side, k.at)
				})
			}
		}
	}
}

// deliverNumbered records the pushes of the branch topic in the order given, delivers their signals in another, and runs the reads they queue,
// after all of them or after each.
func (s *heldServer) deliverNumbered(t *testing.T, moves []move, order []int, each bool) {
	t.Helper()
	var events [][]byte
	for _, m := range moves {
		events = append(events, s.recordPush(t, "topic", m.from, m.to)...)
	}
	if first, second := refEvent(t, events[0]).Order, refEvent(t, events[1]).Order; first >= second {
		t.Fatalf("the pushes were numbered %d and %d, want them in the order they were recorded in", first, second)
	}
	for _, i := range order {
		s.events.put(events[i])
		if err := s.deliver(actortest.User(t.Context(), ann, uuid.New())); err != nil {
			t.Fatal(err)
		}
		if each {
			s.runReads(t)
		}
	}
	s.runReads(t)
}

// A pull request opened from a read of Git that already held two pushes, neither recorded yet, is moved back by the signal of the first of
// them; the read that signal queues brings it to the branch without waiting for the second.
func TestASignalDeliveredLateAroundAnOpeningDoesNotLeaveThePullRequestBehindTheBranch(t *testing.T) {
	s := newHeldServer(t)
	b, c := hex("b"), hex("c")
	s.fb.setTip("fresh", c)
	expect(t, "opened from a read of both pushes", openPull(t, s.w, openFresh), 201, "number", "1", "head", c)
	events := append(s.recordPush(t, "fresh", tipSource, b), s.recordPush(t, "fresh", b, c)...)
	for i, name := range []string{"after the first signal", "after the second signal"} {
		s.events.put(events[i])
		if err := s.deliver(actortest.User(t.Context(), ann, uuid.New())); err != nil {
			t.Fatal(err)
		}
		s.runReads(t)
		expect(t, name, s.w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "head", c)
	}
}

// The subscriber, the writes of the reads of Git, the claim of the revisions to read and the purge call the key service before any lock, so a key service that answers slowly holds up the one call and no one else:
// the first call to the provider is held while the repository's pull lock is taken and let go by another unit, which would wait if it were held.
func TestAHeldKeyServiceHoldsNoLockOfTheSubscriberOfTheWriteOfAReadOrOfAPurge(t *testing.T) {
	s := newHeldServerWith(t, git.Config{EraseBatch: 1})
	s.withEarlierPull(t)
	expect(t, "another", openPull(t, s.w, openFresh), 201, "number", "2")
	beside := func(call func(ctx context.Context, u *work.Unit) error) error {
		ctx, cancel := context.WithTimeout(context.Background(), pushBudget)
		defer cancel()
		return s.units.Do(ctx, s.w.scope, false, call)
	}
	first := s.firstPull(t)
	holdThen := func(name string, call func(ctx context.Context, u *work.Unit) error) {
		t.Helper()
		s.w.keyClk.Advance(time.Hour)
		s.keys.taken.Store(false)
		s.keys.armed.Store(true)
		ended := make(chan error, 1)
		go func() { ended <- beside(call) }()
		select {
		case <-s.keys.reading:
		case err := <-ended:
			s.keys.armed.Store(false)
			t.Errorf("%s: it ended with no call to the key service: %v", name, err)
			return
		}
		s.keys.armed.Store(false)
		if err := beside(func(ctx context.Context, u *work.Unit) error { return s.h.HoldPullLock(ctx, u, s.repo) }); err != nil {
			t.Errorf("%s: the pull lock could not be taken while the key service was held: %v", name, err)
		}
		if err := beside(func(ctx context.Context, u *work.Unit) error {
			_, err := gitdb.New(u.Tx()).LockPullRequestByID(ctx, gitdb.LockPullRequestByIDParams{OrgID: u.Organization(), ID: first})
			return err
		}); err != nil {
			t.Errorf("%s: the row of a pull request could not be locked while the key service was held: %v", name, err)
		}
		// A call that ended on its own budget while it was held (it waited for a lock) is no longer there to let go.
		select {
		case s.keys.release <- struct{}{}:
			if err := <-ended; err != nil {
				t.Errorf("%s: %v", name, err)
			}
		case err := <-ended:
			t.Errorf("%s: the call ended while it was held: %v", name, err)
		}
	}
	s.fb.setTip("topic", hex("c"))
	events := s.recordPush(t, "topic", tipSource, hex("c"))
	holdThen("the subscriber", func(ctx context.Context, u *work.Unit) error { return s.h.FollowPush(ctx, u, events[0]) })
	expect(t, "followed", s.w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "head", hex("c"), "revisions", "2")
	s.holdTheWrites(t, holdThen)
	var trashed git.Repository
	if err := beside(func(ctx context.Context, u *work.Unit) (err error) {
		trashed, err = s.h.Trash(ctx, u, s.repo, 1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	holdThen("a purge", func(ctx context.Context, u *work.Unit) error {
		done, err := s.h.Purge(ctx, u, s.repo, trashed.Version, trashed.Name)
		if done && err == nil {
			err = errors.New("a purge of two pull requests in batches of one was done at once")
		}
		return err
	})
	steps := s.q.payloads(t, git.KindRepositoryPurge)
	if len(steps) == 0 {
		t.Fatal("the purge queued no step")
	}
	holdThen("a step of the purge", func(ctx context.Context, u *work.Unit) error { return s.h.PurgeStep(ctx, u, steps[0]) })
}

// holdTheWrites holds the key service in the units that write what the two jobs that read Git found: of a read that is put off, which queues the
// next run, of a retip and of a read of a branch that found it moved, which queue the read of the revisions they give, and in the claim of those.
func (s *heldServer) holdTheWrites(t *testing.T, holdThen func(name string, call func(ctx context.Context, u *work.Unit) error)) {
	t.Helper()
	org := s.w.scope.Organization().ID()
	if err := s.units.Do(t.Context(), s.w.scope, false, func(ctx context.Context, u *work.Unit) error {
		return s.h.SettlePulls(ctx, u, []byte(`{"repository":"`+s.repo.String()+`"}`))
	}); err != nil {
		t.Fatal(err)
	}
	reads := s.q.payloads(t, git.KindPullRead)
	if len(reads) != 1 {
		t.Fatalf("%d reads of revisions queued, want 1", len(reads))
	}
	s.fb.compareErr = gitview.ErrBusy
	write, err := s.h.ReadPulls(t.Context(), org, reads[0])
	if err != nil || write == nil {
		t.Fatalf("the read of a revision: %v", err)
	}
	s.fb.compareErr = nil
	holdThen("the write of a read", write)
	s.fb.setTip("fresh", hex("d"))
	retips := s.q.payloads(t, git.KindPullRetip)
	if write, err = s.h.RetipPull(t.Context(), org, retips[1]); err != nil || write == nil {
		t.Fatalf("the retip of the second pull request: %v", err)
	}
	holdThen("the write of a retip", write)
	s.fb.setTip("topic", hex("e"))
	branches := s.q.payloads(t, git.KindPullBranch)
	if write, err = s.h.SettleBranch(t.Context(), org, branches[0]); err != nil || write == nil {
		t.Fatalf("the read of the branch that was pushed to: %v", err)
	}
	holdThen("the write of a read of a branch", write)
	expect(t, "brought to the branch", s.w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "head", hex("e"), "revisions", "3")
	holdThen("the claim of the revisions to read", func(ctx context.Context, u *work.Unit) error {
		return s.h.SettlePulls(ctx, u, []byte(`{"repository":"`+s.repo.String()+`"}`))
	})
	expect(t, "retipped", s.w.call(t, "GET", "/repositories/payments/pulls/2", ""), 200, "head", hex("d"), "revisions", "2")
}

// firstPull is the id of the pull request with the number 1.
func (s *heldServer) firstPull(t *testing.T) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := s.units.Do(t.Context(), s.w.scope, false, func(ctx context.Context, u *work.Unit) error {
		row, err := gitdb.New(u.Tx()).GetPullRequest(ctx, gitdb.GetPullRequestParams{OrgID: u.Organization(), RepositoryID: s.repo, Number: 1})
		id = row.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

// recordPush records a push of one branch and answers the signals it sent, not delivered.
func (s *heldServer) recordPush(t *testing.T, branch, from, to string) [][]byte {
	t.Helper()
	s.events.take()
	if err := s.units.Do(actortest.User(t.Context(), ann, uuid.New()), s.w.scope, false, func(ctx context.Context, u *work.Unit) error {
		return s.h.RecordTransport(ctx, u, s.repo, map[string][2]string{"refs/heads/" + branch: {from, to}})
	}); err != nil {
		t.Fatal(err)
	}
	return s.events.take()
}

// besideIn runs a unit that can run while others of the world do: one recorder runs the units that use it one at a time.
func (w *mirrorWorld) besideIn(t *testing.T, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	units, _ := w.beside(t)
	return units.Do(actortest.User(context.Background(), uuid.New(), uuid.New()), w.scope, false, fn)
}

// besideAsync runs a unit that can run while others of the world do, on a goroutine of its own, and sends how it ended.
func (w *mirrorWorld) besideAsync(t *testing.T, ended chan<- error, fn func(ctx context.Context, u *work.Unit) error) {
	t.Helper()
	go func() { ended <- w.besideIn(t, fn) }()
}

// holdPullLock takes the pull lock of the repository in a unit of its own and holds it until release is closed; the second answer is how the
// unit ended.
func (w *mirrorWorld) holdPullLock(t *testing.T) (release func(), ended chan error) {
	t.Helper()
	held, gate, ended := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	var once sync.Once
	release = func() { once.Do(func() { close(gate) }) }
	// A test that fails before it lets the lock go does not leave the unit open.
	t.Cleanup(release)
	w.besideAsync(t, ended, func(ctx context.Context, u *work.Unit) error {
		if err := w.h.HoldPullLock(ctx, u, w.repo.ID); err != nil {
			return err
		}
		close(held)
		<-gate
		return nil
	})
	select {
	case <-held:
	case err := <-ended:
		t.Fatalf("the unit that was to hold the pull lock ended: %v", err)
	}
	return release, ended
}
