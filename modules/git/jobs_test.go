package git_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// scriptDisk is a disk the test tells what to answer, and that keeps what it was asked.
type scriptDisk struct {
	mu          sync.Mutex
	calls       []string
	ensureErr   error
	removeErr   error
	sweepErr    error
	existsErr   error
	maintainErr error
	missing     map[uuid.UUID]bool   // repositories the disk does not have
	heads       map[uuid.UUID]string // what HEAD names, main where nothing is said
	headErr     error
	listed      []uuid.UUID // the directories the disk has for any Organization
}

func (d *scriptDisk) note(call string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, call)
}

func (d *scriptDisk) called(call string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, c := range d.calls {
		if c == call {
			n++
		}
	}
	return n
}

func (d *scriptDisk) Ensure(context.Context, uuid.UUID, uuid.UUID, string) error {
	d.note("ensure")
	return d.ensureErr
}

func (d *scriptDisk) Remove(context.Context, uuid.UUID, uuid.UUID) error {
	d.note("remove")
	return d.removeErr
}

func (d *scriptDisk) Exists(_, repo uuid.UUID) (bool, error) {
	d.note("exists")
	return !d.missing[repo], d.existsErr
}

func (d *scriptDisk) Head(_, repo uuid.UUID) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if head, ok := d.heads[repo]; ok {
		return head, nil
	}
	return "main", nil
}

func (d *scriptDisk) SetHead(_ context.Context, _, repo uuid.UUID, branch string) error {
	d.note("head")
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.headErr == nil {
		d.heads[repo] = branch
	}
	return d.headErr
}

func (d *scriptDisk) List(uuid.UUID, int) ([]uuid.UUID, error) {
	d.note("list")
	return d.listed, nil
}

func (d *scriptDisk) Maintain(context.Context, uuid.UUID, uuid.UUID) error {
	d.note("maintain")
	return d.maintainErr
}

func (d *scriptDisk) SweepRemoved(int) (bool, error) {
	d.note("sweep")
	return false, d.sweepErr
}

func (d *scriptDisk) RemoveOrganization(context.Context, uuid.UUID, int) (bool, error) {
	d.note("erase")
	return true, nil
}

// jobWorld is the world with a disk the test controls in the place of the one that does nothing.
type jobWorld struct {
	*world
	disk *scriptDisk
}

func newJobWorld(t *testing.T) *jobWorld {
	t.Helper()
	w := newWorld(t)
	disk := &scriptDisk{missing: map[uuid.UUID]bool{}, heads: map[uuid.UUID]string{}}
	h, err := git.NewOnDisk(git.Config{ReconcilePage: 2}, disk, w.queue)
	if err != nil {
		t.Fatal(err)
	}
	w.h = h
	return &jobWorld{world: w, disk: disk}
}

// run runs a job's handler for the Organization a with the given attempt, and the unit it returns, as the queue does.
func (w *jobWorld) run(t *testing.T, handler func(context.Context, uuid.UUID, int, []byte) (jobs.Record, error), attempt int, payload string) (handlerErr, unitErr error) {
	t.Helper()
	rec, err := handler(t.Context(), w.a.Organization().ID(), attempt, []byte(payload))
	if err != nil || rec == nil {
		return err, nil
	}
	return nil, w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return rec(ctx, u) })
}

// fails says a job, run once, asked to be tried again: its handler or its unit ended in an error.
func (w *jobWorld) fails(t *testing.T, handler func(context.Context, uuid.UUID, int, []byte) (jobs.Record, error), attempt int, payload string) bool {
	t.Helper()
	herr, uerr := w.run(t, handler, attempt, payload)
	return herr != nil || uerr != nil
}

func diskPayload(repo uuid.UUID, wanted string) string {
	return fmt.Sprintf(`{"repository":%q,"wanted":%q,"branch":"main"}`, repo, wanted)
}

// waited is how many rows say that the repository is not there yet.
func (w *jobWorld) waited(t *testing.T, repo uuid.UUID) (n int) {
	t.Helper()
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		rows, err := gitdb.New(u.Tx()).StorageOf(ctx, gitdb.StorageOfParams{OrgID: u.Organization(), Ids: []uuid.UUID{repo}})
		n = len(rows)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

func (w *jobWorld) count(kind string) int {
	n := 0
	for _, k := range w.kinds() {
		if string(k) == kind {
			n++
		}
	}
	return n
}

// A job that makes a repository whose record is there ends at that; one whose record has gone queues the removal of what it made.
func TestAMakingJobEndsWhenTheRecordIsThereAndQueuesItsRemovalWhenTheRecordIsGone(t *testing.T) {
	w := newJobWorld(t)
	repo := w.mustCreate(t, w.a, "shop")
	before := len(w.queue.kinds())
	if herr, uerr := w.run(t, w.h.DiskSync, 1, diskPayload(repo.ID, git.WantPresent)); herr != nil || uerr != nil {
		t.Fatalf("a making job for a record that exists: %v, %v", herr, uerr)
	}
	if w.disk.called("ensure") != 1 || w.disk.called("sweep") != 1 || len(w.queue.kinds()) != before {
		t.Errorf("the job did %v and queued %v more", w.disk.calls, w.queue.kinds()[before:])
	}
	gone := uuid.New() // no record
	if herr, uerr := w.run(t, w.h.DiskSync, 1, diskPayload(gone, git.WantPresent)); herr != nil || uerr != nil {
		t.Fatalf("a making job for a record that is gone: %v, %v", herr, uerr)
	}
	if got := w.queue.kinds()[before:]; fmt.Sprint(got) != fmt.Sprint([]string{git.KindDiskSync}) {
		t.Errorf("a making job whose record is gone queued %v, want the removal", got)
	}
}

// A removal reads the record first: a record in any state refuses it and says so; with no record the disk removes.
func TestARemovalJobRemovesOnlyWhenNoRecordExistsAndRefusesInTheLedgerOtherwise(t *testing.T) {
	w := newJobWorld(t)
	repo := w.mustCreate(t, w.a, "shop")
	if herr, uerr := w.run(t, w.h.DiskSync, 1, diskPayload(repo.ID, git.WantAbsent)); herr != nil || uerr != nil {
		t.Fatalf("%v, %v", herr, uerr)
	}
	if w.disk.called("remove") != 0 || w.count(string(git.KindDiskRefused)) != 1 {
		t.Errorf("a removal for a record that exists: disk %v, refused entries %d", w.disk.calls, w.count(string(git.KindDiskRefused)))
	}
	if herr, uerr := w.run(t, w.h.DiskSync, 1, diskPayload(uuid.New(), git.WantAbsent)); herr != nil || uerr != nil {
		t.Fatalf("%v, %v", herr, uerr)
	}
	if w.disk.called("remove") != 1 {
		t.Errorf("a removal for a record that is gone did not remove: %v", w.disk.calls)
	}
}

// A job that fails is told to try again until its last attempt, which gives up in the ledger; a creation that gave up looks again by
// the reconciler, a removal that gave up does not.
func TestAFailingDiskJobTriesAgainUntilItsLastAttemptAndThenGivesUp(t *testing.T) {
	w := newJobWorld(t)
	w.disk.ensureErr, w.disk.removeErr = errors.New("the disk is full"), errors.New("the disk is full")
	repo := w.mustCreate(t, w.a, "shop")
	before := len(w.queue.kinds())
	for _, wanted := range []string{git.WantPresent, git.WantAbsent} {
		id := repo.ID
		if wanted == git.WantAbsent {
			id = uuid.New() // no record, so the removal is tried
		}
		if !w.fails(t, w.h.DiskSync, git.DiskAttempts-1, diskPayload(id, wanted)) {
			t.Errorf("%s: a job that is not on its last attempt did not ask to be tried again", wanted)
		}
		if herr, uerr := w.run(t, w.h.DiskSync, git.DiskAttempts, diskPayload(id, wanted)); herr != nil || uerr != nil {
			t.Errorf("%s: the last attempt ended in an error, %v, %v, want a recorded give-up", wanted, herr, uerr)
		}
	}
	if n := w.count(string(git.KindDiskGaveUp)); n != 2 {
		t.Errorf("%d give-up entries, want 2", n)
	}
	if got := w.queue.kinds()[before:]; slices.Contains(got, git.KindDiskSync) || fmt.Sprint(got) != fmt.Sprint([]string{git.KindReconcile}) {
		t.Errorf("the give-ups queued %v, want one reconcile", got)
	}
}

// A job whose payload names nothing, or something the job does not do, fails; a sweep that fails does not fail the job.
func TestADiskJobWithABadPayloadFailsAndAFailingSweepDoesNot(t *testing.T) {
	w := newJobWorld(t)
	for _, payload := range []string{`{`, `{"repository":"nothing","wanted":"present"}`, diskPayload(uuid.New(), "invented")} {
		if !w.fails(t, w.h.DiskSync, 1, payload) {
			t.Errorf("%s was accepted", payload)
		}
	}
	w.disk.sweepErr = errors.New("cannot erase")
	repo := w.mustCreate(t, w.a, "shop")
	if herr, uerr := w.run(t, w.h.DiskSync, 1, diskPayload(repo.ID, git.WantPresent)); herr != nil || uerr != nil {
		t.Errorf("a sweep that failed failed the job: %v, %v", herr, uerr)
	}
}

// The reconciler queues the making of what the disk lacks, reports a directory with no record, pages, and removes nothing.
func TestTheReconcilerQueuesWhatTheDiskLacksReportsWhatHasNoRecordAndPages(t *testing.T) {
	w := newJobWorld(t)
	var made []git.Repository
	for i := range 3 {
		made = append(made, w.mustCreate(t, w.a, fmt.Sprintf("repo-%d", i)))
	}
	orphan := uuid.New()
	w.disk.listed = []uuid.UUID{made[0].ID, orphan}
	w.disk.missing[made[0].ID] = true
	before := len(w.queue.kinds())
	if herr, uerr := w.run(t, w.reconcile, 1, `{}`); herr != nil || uerr != nil {
		t.Fatalf("%v, %v", herr, uerr)
	}
	// A page is two records: the first lacks its directory, so one making job; the page is full, so the next page is queued.
	if got := w.queue.kinds()[before:]; fmt.Sprint(got) != fmt.Sprint([]string{git.KindDiskSync, git.KindReconcile}) {
		t.Errorf("the first page queued %v", got)
	}
	if facts := w.facts(t); facts["missing"] != float64(1) || facts["orphans"] != float64(1) || facts["orphan_ids"] != orphan.String() {
		t.Errorf("the report is %v", facts)
	}
	if w.disk.called("remove") != 0 {
		t.Errorf("the reconciler removed something: %v", w.disk.calls)
	}
	// A page that has a directory that cannot be read counts it and queues nothing for it.
	w.disk.existsErr = errors.New("not as the server made it")
	w.disk.missing = map[uuid.UUID]bool{}
	if herr, uerr := w.run(t, w.reconcile, 1, fmt.Sprintf(`{"after":%q}`, made[1].ID)); herr != nil || uerr != nil {
		t.Fatalf("%v, %v", herr, uerr)
	}
	if facts := w.facts(t); facts["unreadable"] != float64(1) || facts["orphans"] != float64(0) {
		t.Errorf("the report of a page with a directory that cannot be read: %v", facts)
	}
	for _, payload := range []string{`{`, `{"after":"nothing"}`} {
		if !w.fails(t, w.reconcile, 1, payload) {
			t.Errorf("%s was accepted", payload)
		}
	}
}

// A clone checks out what HEAD names, so a change of the default branch queues a job that makes the disk follow. The job sets what the record
// says when it runs, so two changes end right in whatever order their jobs run; one that cannot is tried again and then gives up on the trail.
func TestTheHeadOnDiskFollowsTheDefaultBranchOfTheRecord(t *testing.T) {
	w := newJobWorld(t)
	repo := w.mustCreate(t, w.a, "shop")
	change := func(c git.Change) int {
		before := len(w.queue.kinds())
		if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
			repo, err = w.h.Update(ctx, u, repo.ID, repo.Version, c)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return len(w.queue.kinds()) - before
	}
	if n := change(git.Change{Name: ptr("store")}); n != 0 {
		t.Errorf("a rename queued %d jobs", n)
	}
	if n := change(git.Change{DefaultBranch: ptr("dev")}) + change(git.Change{DefaultBranch: ptr("next")}); n != 2 {
		t.Errorf("two changes of the default branch queued %d jobs", n)
	}
	head := diskPayload(repo.ID, git.WantHead)
	for range 2 {
		if herr, uerr := w.run(t, w.h.DiskSync, 1, head); herr != nil || uerr != nil || w.disk.heads[repo.ID] != "next" {
			t.Errorf("the job left HEAD at %q: %v, %v", w.disk.heads[repo.ID], herr, uerr)
		}
	}
	if herr, uerr := w.run(t, w.h.DiskSync, 1, diskPayload(uuid.New(), git.WantHead)); herr != nil || uerr != nil || w.disk.called("head") != 2 {
		t.Errorf("a repository that is gone: %v, %v, the disk was asked %d times", herr, uerr, w.disk.called("head"))
	}
	w.disk.headErr = errors.New("the disk is full")
	if !w.fails(t, w.h.DiskSync, git.DiskAttempts-1, head) {
		t.Error("a job that is not on its last attempt did not ask to be tried again")
	}
	if herr, uerr := w.run(t, w.h.DiskSync, git.DiskAttempts, head); herr != nil || uerr != nil || w.count(string(git.KindDiskGaveUp)) != 1 {
		t.Errorf("the last attempt: %v, %v, %d give-ups", herr, uerr, w.count(string(git.KindDiskGaveUp)))
	}
}

// A repository goes on being served while its HEAD follows: only one that is made is waited for.
func TestARepositoryIsThereWhileItsHeadFollows(t *testing.T) {
	w := newJobWorld(t)
	repo := w.mustCreate(t, w.a, "shop")
	if n := w.waited(t, repo.ID); n != 1 {
		t.Errorf("%d rows wait for a repository that is not on disk yet", n)
	}
	if herr, uerr := w.run(t, w.h.DiskSync, 1, diskPayload(repo.ID, git.WantPresent)); herr != nil || uerr != nil {
		t.Fatalf("make it on disk: %v %v", herr, uerr)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.Update(ctx, u, repo.ID, repo.Version, git.Change{DefaultBranch: ptr("next")})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if n := w.waited(t, repo.ID); n != 0 {
		t.Error("the repository is held for one that is still being made while its HEAD follows")
	}
}

// The reconciler finds a HEAD that does not name the default branch, as every change before this left it, and queues the job for it alone.
func TestTheReconcilerQueuesAHeadThatIsBehindTheRecord(t *testing.T) {
	w := newJobWorld(t)
	behind := w.mustCreate(t, w.a, "behind")
	w.mustCreate(t, w.a, "right")
	w.disk.heads[behind.ID] = "old"
	before := len(w.queue.kinds())
	if herr, uerr := w.run(t, w.reconcile, 1, `{}`); herr != nil || uerr != nil {
		t.Fatalf("%v, %v", herr, uerr)
	}
	if got := w.queue.kinds()[before:]; len(got) != 2 || got[0] != git.KindDiskSync || got[1] != git.KindReconcile {
		t.Errorf("queued %v, want one disk job and the next page", got)
	}
}

// reconcile is the handler of the reconcile job, which takes the job's reference for nothing the test needs.
func (w *jobWorld) reconcile(ctx context.Context, _ uuid.UUID, _ int, payload []byte) (jobs.Record, error) {
	return w.h.Reconcile(ctx, work.Ref{}, payload)
}

// A page of an Organization's repositories on the platform's server comes in id order, trash included, from that Organization's
// rows only, however many pages it takes.
func TestPlatformRepositoriesPagesOneOrganizationsRowsInIdOrder(t *testing.T) {
	w := newWorld(t)
	var a []uuid.UUID
	var third git.Repository
	for _, n := range []string{"one", "two", "three", "four", "five"} {
		r := w.mustCreate(t, w.a, n)
		if n == "three" {
			third = r
		}
		a = append(a, r.ID)
	}
	var b []uuid.UUID
	for _, n := range []string{"one", "two"} {
		b = append(b, w.mustCreate(t, w.b, n).ID)
	}
	w.mustTrash(t, w.a, third)
	walk := func(scope tenancy.Scope) []uuid.UUID {
		var got []uuid.UUID
		for after := uuid.Nil; ; {
			var page []uuid.UUID
			if err := w.do(t, scope, true, func(ctx context.Context, u *work.Unit) (err error) {
				page, err = git.PlatformRepositories(ctx, u.Tx(), u.Organization(), after, time.Now().Add(time.Hour), 2)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			got = append(got, page...)
			if len(page) < 2 {
				return got
			}
			after = page[len(page)-1]
		}
	}
	if got := walk(w.a); !sameIDs(got, a) {
		t.Errorf("the first Organization's walk: %v, want %v", got, a)
	}
	if got := walk(w.b); !sameIDs(got, b) {
		t.Errorf("the second Organization's walk: %v, want %v", got, b)
	}
	// Repositories made after the time are left out: one made while the start's check runs is not its business.
	var early []uuid.UUID
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		early, err = git.PlatformRepositories(ctx, u.Tx(), u.Organization(), uuid.Nil, time.Now().Add(-time.Hour), 100)
		return err
	}); err != nil || len(early) != 0 {
		t.Errorf("repositories made after the time: %v, %v", early, err)
	}
}

// While the disk is not given to the module (the server gives it once the storage is verified), a repository on the platform's server is
// not made: no record is left without a directory behind it. Once the disk is given, it is.
func TestNoRepositoryIsMadeWhileTheStorageIsNotVerified(t *testing.T) {
	w := newWorld(t)
	link := git.NewDiskLink()
	h, err := git.NewOnDisk(git.Config{}, link, &fakeQueue{})
	if err != nil {
		t.Fatal(err)
	}
	w.h = h
	if _, err = w.create(t, w.a, git.NewRepository{Name: "early"}); !errors.Is(err, git.ErrStorageNotVerified) {
		t.Fatalf("a repository made before the disk is given: %v, want ErrStorageNotVerified", err)
	}
	if _, _, ferr := w.find(t, w.a, "early"); !errors.Is(ferr, git.ErrNotFound) {
		t.Errorf("a record was left behind: %v", ferr)
	}
	if err = link.Set(&nothingDisk{}); err != nil {
		t.Fatal(err)
	}
	if _, err = w.create(t, w.a, git.NewRepository{Name: "early"}); err != nil {
		t.Errorf("a repository made after the disk is given: %v", err)
	}
}

func sameIDs(got, want []uuid.UUID) bool {
	w := slices.Clone(want)
	slices.SortFunc(w, func(x, y uuid.UUID) int { return strings.Compare(x.String(), y.String()) })
	return slices.Equal(got, w)
}

// A repository that waits for the server's one place is queued to be looked at again, one that does not fit on the disk is left,
// and another failure is the job's to try again.
func TestAPackingThatWaitsIsQueuedAgainAndOneWithNoRoomIsLeft(t *testing.T) {
	w := newJobWorld(t)
	w.h.SetLogForTest(slog.New(slog.DiscardHandler))
	payload := fmt.Sprintf(`{"repository":%q}`, uuid.New())
	run := func(err error) (queued int, herr, uerr error) {
		t.Helper()
		w.disk.maintainErr = err
		before := len(w.queue.dedups(git.KindMaintain))
		rec, herr := w.h.Maintain(t.Context(), w.a.Organization().ID(), []byte(payload))
		if herr == nil && rec != nil {
			uerr = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return rec(ctx, u) })
		}
		return len(w.queue.dedups(git.KindMaintain)) - before, herr, uerr
	}
	if queued, herr, uerr := run(gitview.ErrMaintainLater); herr != nil || uerr != nil || queued != 1 {
		t.Errorf("another repository is being packed: %v %v, %d queued", herr, uerr, queued)
	}
	if queued, herr, uerr := run(gitview.ErrMaintainNoRoom); herr != nil || uerr != nil || queued != 0 {
		t.Errorf("no room: %v, %d queued", herr, queued)
	}
	if _, herr, uerr := run(errors.New("the disk broke")); herr == nil || uerr != nil {
		t.Error("a failure that is not waiting was swallowed")
	}
}
