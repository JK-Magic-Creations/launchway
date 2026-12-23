package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix/ledgerfixdb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// diskCall is one call the module made on the disk.
type diskCall struct {
	op        string
	org, repo uuid.UUID
}

// faultDisk is the real storage with faults put in: a call may fail before it does anything, or do its work and then fail, which
// is what a crash between the disk and the record looks like to the retry that follows.
type faultDisk struct {
	inner gitmodule.Disk

	mu           sync.Mutex
	calls        []diskCall
	failBefore   map[string]int // op -> times to fail before any work
	failAfter    map[string]int // op -> times to fail after the work
	afterOrgDone func(org uuid.UUID)
}

func (f *faultDisk) take(m map[string]int, op string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if m[op] > 0 {
		m[op]--
		return true
	}
	return false
}

func (f *faultDisk) note(op string, org, repo uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, diskCall{op: op, org: org, repo: repo})
}

var errCrash = errors.New("the server stopped here")

func (f *faultDisk) Ensure(ctx context.Context, org, repo uuid.UUID, branch string) error {
	f.note("ensure", org, repo)
	if f.take(f.failBefore, "ensure") {
		return errCrash
	}
	if err := f.inner.Ensure(ctx, org, repo, branch); err != nil {
		return err
	}
	if f.take(f.failAfter, "ensure") {
		return errCrash
	}
	return nil
}

func (f *faultDisk) Remove(ctx context.Context, org, repo uuid.UUID) error {
	f.note("remove", org, repo)
	if f.take(f.failBefore, "remove") {
		return errCrash
	}
	if err := f.inner.Remove(ctx, org, repo); err != nil {
		return err
	}
	if f.take(f.failAfter, "remove") {
		return errCrash
	}
	return nil
}

func (f *faultDisk) RemoveOrganization(ctx context.Context, org uuid.UUID, limit int) (bool, error) {
	f.note("remove_organization", org, uuid.Nil)
	done, err := f.inner.RemoveOrganization(ctx, org, limit)
	f.mu.Lock()
	hook := f.afterOrgDone
	if done && hook != nil {
		f.afterOrgDone = nil
	} else {
		hook = nil
	}
	f.mu.Unlock()
	if hook != nil {
		hook(org)
	}
	return done, err
}

func (f *faultDisk) Exists(org, repo uuid.UUID) (bool, error) { return f.inner.Exists(org, repo) }

func (f *faultDisk) Head(org, repo uuid.UUID) (string, error) { return f.inner.Head(org, repo) }

func (f *faultDisk) SetHead(ctx context.Context, org, repo uuid.UUID, branch string) error {
	return f.inner.SetHead(ctx, org, repo, branch)
}

func (f *faultDisk) List(org uuid.UUID, limit int) ([]uuid.UUID, error) {
	return f.inner.List(org, limit)
}

func (f *faultDisk) SweepRemoved(limit int) (bool, error) { return f.inner.SweepRemoved(limit) }

func (f *faultDisk) Maintain(ctx context.Context, org, repo uuid.UUID) error {
	return f.inner.Maintain(ctx, org, repo)
}

func (f *faultDisk) callsOf(op string) (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c.op == op {
			n++
		}
	}
	return n
}

// outcomes hands the ends of the jobs' runs to the test.
type outcomes struct{ runs chan operate.Outcome }

func (o outcomes) Finished(_ string, outcome operate.Outcome, _ time.Duration) { o.runs <- outcome }
func (outcomes) Round(string)                                                  {}
func (outcomes) Claimed(string, time.Duration)                                 {}
func (outcomes) Error(string, error)                                           {}
func (outcomes) Late(string, time.Duration, string)                            {}
func (outcomes) Leaked(string, int)                                            {}
func (outcomes) Counts(operate.View)                                           {}
func (outcomes) Backlog(int64, time.Duration, int64)                           {}

type diskAnyone struct{}

func (diskAnyone) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return api.Principal{ID: uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60"), Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
	}
	return api.Principal{}, api.ErrUnauthenticated
}

type diskEverything struct{}

func (diskEverything) Authorize(context.Context, api.AuthzRequest) error { return nil }

// diskWorld is the Git module started as the server starts it, with its job queue and a real storage on disk, in a cell with two
// Organizations.
type diskWorld struct {
	cell    *admin.Cell
	url     string
	a, b    tenancy.Scope
	storage *role.Storage
	root    string
	disk    *faultDisk
	link    *gitmodule.DiskLink
	queue   *operate.Queue
	runner  *operate.Running
	runs    chan operate.Outcome
	ts      *httptest.Server
	started *module.Started
	rec     *records.Recorder
}

type diskOptions struct {
	retry     time.Duration // the wait before a failed job is tried again
	diskBatch int
	page      int32 // the records one reconcile job compares
	hold      bool  // leave the queue stopped until start is called
	// served runs the queue as a server does: its own look at the queue and its own pace, not a test's quick ones.
	served bool
}

// register gives the modules the register of resources and the graph, as the server does.
func register(t *testing.T, set *module.Set, deps *module.Deps) {
	t.Helper()
	if err := moduletest.Register(set, deps); err != nil {
		t.Fatal(err)
	}
}

func newDiskWorld(t *testing.T, o diskOptions) *diskWorld {
	t.Helper()
	link := gitmodule.NewDiskLink()
	set, err := module.Load(gitmodule.Module{Config: gitmodule.Config{EraseDiskBatch: max(o.diskBatch, 0), ReconcilePage: max(o.page, 0)}, Disk: link})
	if err != nil {
		t.Fatal(err)
	}
	reg, late, keys := operate.NewRegistry(), &jobs.Late{}, crypttest.New(t)
	deps := moduletest.Deps()
	deps.Jobs, deps.Queue, deps.Crypt = jobs.RegistryOf(reg), late.Units(), keys
	register(t, set, &deps)
	started, err := set.Start(t.Context(), deps)
	if err != nil {
		t.Fatal(err)
	}
	participants := append([]tenancy.Participant{keys.Participant()}, set.Participants(clock.NewFake(time.Now()))...)
	man := gitmodule.Module{}.Manifest()
	cell, url := wall.NewCellWith(t, wall.Pool{Participants: participants, Erase: true},
		wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	a, b := wall.NewOrganization(t, cell, "acme"), wall.NewOrganization(t, cell, "other")
	crypttest.Provision(t, keys, a)
	crypttest.Provision(t, keys, b)
	reg2 := entry.NewRegistry()
	if err = errors.Join(api.DeclareKinds(reg2), set.DeclareKinds(reg2)); err != nil {
		t.Fatal(err)
	}
	rec, err := records.New(t.Context(), reg2, wall.Housekeep(cell), entry.WithClock(gitDoorClock{}))
	if err != nil {
		t.Fatal(err)
	}
	units := wall.Checker(t, cell, man.Bookkeeping...)
	srv, err := api.NewServer(t.Context(), api.Config{
		Modules: append(started.API(), diskStationPermission{}), Units: units, Organizations: api.CellOrganizations(cell), Authenticator: diskAnyone{}, Authorizer: diskEverything{},
		Clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), Logger: slog.New(slog.DiscardHandler),
		CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)}, Recorder: rec, Crypt: keys, Ready: started.Ready(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	w := &diskWorld{rec: rec, cell: cell, url: url, a: a, b: b, link: link, ts: ts, started: started, runs: make(chan operate.Outcome, 1024), root: privateRoot(t)}
	w.openStorage(t)
	retry := o.retry
	if retry == 0 {
		retry = time.Millisecond
	}
	w.queue, err = operate.NewQueue(operate.Config{Cell: cell, Registry: reg, Crypt: keys, Recorder: rec, Units: units, Clock: gitDoorClock{},
		Observer: outcomes{runs: w.runs}, Poll: o.pace(), Tick: o.pace(), Retry: operate.Retry{Base: retry, Limit: retry}})
	if err != nil {
		t.Fatal(err)
	}
	if err = late.Set(jobs.QueueOf(w.queue)); err != nil {
		t.Fatal(err)
	}
	if err = link.Set(w.disk); err != nil {
		t.Fatal(err)
	}
	if !o.hold {
		w.start(t)
	}
	return w
}

// pace is the queue's Poll and Tick: a few milliseconds, or zero (the queue's own) for a world that is served.
func (o diskOptions) pace() time.Duration {
	if o.served {
		return 0
	}
	return 5 * time.Millisecond
}

// openStorage makes the real storage under the world's private root and wraps it so faults can be put in.
func (w *diskWorld) openStorage(t *testing.T) {
	t.Helper()
	var err error
	w.storage, err = role.NewStorage(t.Context(), w.root, testlib.NeedTool(t, "git"), gitRunner{clk: gitDoorClock{}})
	if err != nil {
		t.Fatal(err)
	}
	w.disk = &faultDisk{inner: w.storage, failBefore: map[string]int{}, failAfter: map[string]int{}}
}

func (w *diskWorld) start(t *testing.T) {
	t.Helper()
	var err error
	if w.runner, err = w.queue.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second) // the test's own context has ended by now
		defer cancel()
		if err := w.runner.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
}

type diskAnswer struct {
	status int
	etag   string
	body   map[string]any
}

func (w *diskWorld) call(t *testing.T, org, method, path, body string, header ...string) diskAnswer {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, w.ts.URL+"/v1/organizations/"+org+"/git"+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer x")
	req.Header.Set("Idempotency-Key", uuid.NewString())
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := w.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	out := diskAnswer{status: res.StatusCode, etag: res.Header.Get("ETag"), body: map[string]any{}}
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > 0 {
		if err = json.Unmarshal(raw, &out.body); err != nil {
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, raw)
		}
	}
	return out
}

// create makes a repository through the API and returns its id.
func (w *diskWorld) create(t *testing.T, org, name string) uuid.UUID {
	t.Helper()
	a := w.call(t, org, "POST", "/repositories", fmt.Sprintf(`{"name":%q}`, name))
	if a.status != 201 {
		t.Fatalf("create %s: %+v", name, a)
	}
	return uuid.MustParse(fmt.Sprint(a.body["id"]))
}

// purge moves a repository to the trash and removes it for good.
func (w *diskWorld) purge(t *testing.T, org, name string, id uuid.UUID) {
	t.Helper()
	got := w.call(t, org, "GET", "/repositories/"+name, "")
	trashed := w.call(t, org, "DELETE", "/repositories/"+name, "", "If-Match", got.etag)
	if trashed.status != 200 {
		t.Fatalf("trash %s: %+v", name, trashed)
	}
	if a := w.call(t, org, "POST", "/trash/"+id.String()+"/purge", fmt.Sprintf(`{"confirm":%q}`, name), "If-Match", trashed.etag); a.status != 204 {
		t.Fatalf("purge %s: %+v", name, a)
	}
}

// finished waits for n runs of jobs to end and returns how each ended.
func (w *diskWorld) finished(t *testing.T, n int) (succeeded, failed int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for range n {
		select {
		case o := <-w.runs:
			if o == operate.Succeeded {
				succeeded++
			} else {
				failed++
			}
		case <-ctx.Done():
			t.Fatalf("waiting for %d job runs: %v", n, ctx.Err())
		}
	}
	return succeeded, failed
}

// onDisk is the number of repository directories under an Organization, read from the disk and nothing else.
func (w *diskWorld) onDisk(t *testing.T, org tenancy.Scope) int {
	t.Helper()
	base := filepath.Join(w.root, "repositories", org.Organization().ID().String())
	shards, err := os.ReadDir(base)
	if errors.Is(err, os.ErrNotExist) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, s := range shards {
		entries, err := os.ReadDir(filepath.Join(base, s.Name()))
		if err != nil {
			t.Fatal(err)
		}
		n += len(entries)
	}
	return n
}

// rowsOf counts what the module keeps of an Organization, as the owner of the database sees it: live repositories, repositories in
// the trash and Git servers. It binds the owner's transaction to the Organization by its id, so it works for an Organization that is gone.
func (w *diskWorld) rowsOf(t *testing.T, org tenancy.Scope) int {
	t.Helper()
	n := 0
	testlib.AsOwner(t, w.url, func(ctx context.Context, tx data.DBTX) error {
		q := gitdb.New(tx)
		id := org.Organization().ID()
		if err := ledgerfixdb.New(tx).BindOrganization(ctx, id.String()); err != nil {
			return err
		}
		live, err := q.ListLive(ctx, gitdb.ListLiveParams{OrgID: id, After: []byte{}, PageSize: 10000})
		if err != nil {
			return err
		}
		trashed, err := q.ListTrashed(ctx, gitdb.ListTrashedParams{OrgID: id, After: uuid.Nil, PageSize: 10000})
		if err != nil {
			return err
		}
		servers, err := q.ListServers(ctx, gitdb.ListServersParams{OrgID: id, After: uuid.Nil, Size: 10000})
		n = len(live) + len(trashed) + len(servers)
		return err
	})
	return n
}

// A repository made through the API is made on disk by the job its unit enqueued, for its own Organization only.
func TestARepositoryMadeThroughTheAPIIsMadeOnDiskByItsJob(t *testing.T) {
	w := newDiskWorld(t, diskOptions{})
	idA := w.create(t, "acme", "payments")
	idB := w.create(t, "other", "ledger")
	if ok, failed := w.finished(t, 2); ok != 2 || failed != 0 {
		t.Fatalf("the jobs: %d succeeded, %d failed", ok, failed)
	}
	for _, c := range []struct {
		scope tenancy.Scope
		id    uuid.UUID
	}{{w.a, idA}, {w.b, idB}} {
		if ok, err := w.storage.Exists(c.scope.Organization().ID(), c.id); err != nil || !ok {
			t.Errorf("the repository %s is not on disk: %v, %v", c.id, ok, err)
		}
		if n := w.onDisk(t, c.scope); n != 1 {
			t.Errorf("Organization %s has %d repositories on disk, want 1", c.scope.Organization().ID(), n)
		}
	}
	// A repository is never looked for under another Organization's directory.
	for _, c := range w.disk.calls {
		if c.org != w.a.Organization().ID() && c.org != w.b.Organization().ID() {
			t.Errorf("the disk was asked about an Organization nobody made: %+v", c)
		}
		if (c.repo == idA) != (c.org == w.a.Organization().ID()) && (c.repo == idB) != (c.org == w.b.Organization().ID()) {
			t.Errorf("a repository was asked for under another Organization: %+v", c)
		}
	}
}

// A repository purged for good is removed from disk by the job its unit enqueued; one in the trash stays, since it can be restored.
func TestAPurgedRepositoryIsRemovedFromDiskAndATrashedOneStays(t *testing.T) {
	w := newDiskWorld(t, diskOptions{})
	gone, kept := w.create(t, "acme", "gone"), w.create(t, "acme", "kept")
	w.finished(t, 2)
	got := w.call(t, "acme", "GET", "/repositories/kept", "")
	if a := w.call(t, "acme", "DELETE", "/repositories/kept", "", "If-Match", got.etag); a.status != 200 {
		t.Fatalf("trash: %+v", a)
	}
	w.purge(t, "acme", "gone", gone)
	if ok, failed := w.finished(t, 1); ok != 1 || failed != 0 {
		t.Fatalf("the removal: %d succeeded, %d failed", ok, failed)
	}
	if ok, err := w.storage.Exists(w.a.Organization().ID(), gone); err != nil || ok {
		t.Errorf("a purged repository is still on disk: %v, %v", ok, err)
	}
	if ok, err := w.storage.Exists(w.a.Organization().ID(), kept); err != nil || !ok {
		t.Errorf("a repository in the trash left the disk: %v, %v", ok, err)
	}
}

// A job that fails before it does anything, and one that does its work and fails before the record is checked (a crash between the
// disk and the end of the job), are both tried again and leave exactly one repository.
func TestACrashAtEachStepOfTheCreateJobIsRetriedToOneRepository(t *testing.T) {
	for name, faults := range map[string]struct{ before, after int }{
		"before the disk is touched":     {before: 2},
		"after the disk, before the end": {after: 2},
		"both, one after the other":      {before: 1, after: 1},
	} {
		t.Run(name, func(t *testing.T) {
			w := newDiskWorld(t, diskOptions{})
			w.disk.failBefore["ensure"], w.disk.failAfter["ensure"] = faults.before, faults.after
			id := w.create(t, "acme", "retried")
			ok, failed := w.finished(t, faults.before+faults.after+1)
			if ok != 1 || failed != faults.before+faults.after {
				t.Fatalf("the runs: %d succeeded, %d failed", ok, failed)
			}
			if exists, err := w.storage.Exists(w.a.Organization().ID(), id); err != nil || !exists {
				t.Errorf("the repository is not on disk: %v, %v", exists, err)
			}
			if n := w.onDisk(t, w.a); n != 1 {
				t.Errorf("%d repositories on disk, want 1", n)
			}
		})
	}
}

// The same for the removal: a crash before or after the disk's work is retried, and removing what is gone is quiet.
func TestACrashAtEachStepOfTheRemoveJobIsRetriedToNothingOnDisk(t *testing.T) {
	for name, faults := range map[string]struct{ before, after int }{
		"before the disk is touched":     {before: 2},
		"after the disk, before the end": {after: 2},
	} {
		t.Run(name, func(t *testing.T) {
			w := newDiskWorld(t, diskOptions{})
			id := w.create(t, "acme", "short-lived")
			w.finished(t, 1)
			w.disk.failBefore["remove"], w.disk.failAfter["remove"] = faults.before, faults.after
			w.purge(t, "acme", "short-lived", id)
			ok, failed := w.finished(t, faults.before+faults.after+1)
			if ok != 1 || failed != faults.before+faults.after {
				t.Fatalf("the runs: %d succeeded, %d failed", ok, failed)
			}
			if n := w.onDisk(t, w.a); n != 0 {
				t.Errorf("%d repositories left on disk", n)
			}
		})
	}
}

// A repository made and purged before its first job ran: the job that makes it comes after the one that removed it, and the record it
// finds gone sends a removal of its own, so the disk ends with nothing.
func TestARepositoryPurgedBeforeItsCreateJobRanLeavesNothingOnDisk(t *testing.T) {
	w := newDiskWorld(t, diskOptions{retry: 300 * time.Millisecond, hold: true})
	// The create job fails once, so the removal runs first and the create runs after it, as a late job would.
	w.disk.failBefore["ensure"] = 1
	id := w.create(t, "acme", "raced")
	w.purge(t, "acme", "raced", id)
	w.start(t)
	// The create fails, the removal succeeds, the create is tried again and succeeds, and its record sends the second removal.
	ok, failed := w.finished(t, 4)
	if ok != 3 || failed != 1 {
		t.Fatalf("the runs: %d succeeded, %d failed", ok, failed)
	}
	if got := w.disk.callsOf("remove"); got != 2 {
		t.Errorf("%d removals, want 2: the one the purge enqueued and the one the late create sent", got)
	}
	if n := w.onDisk(t, w.a); n != 0 {
		t.Errorf("%d repositories left on disk", n)
	}
}

// Deleting an Organization erases its repositories from disk, in steps of a bounded size, along with its rows, and leaves another
// Organization's rows and directories as they were. A repository a job made after the last step of the disk but before the rows went
// is removed by the last look.
func TestDeletingAnOrganizationErasesItsRowsAndItsDirectoriesAndNothingOfAnother(t *testing.T) {
	w := newDiskWorld(t, diskOptions{diskBatch: 2})
	for i := range 7 {
		w.create(t, "acme", fmt.Sprintf("repo-%d", i))
	}
	trashed := w.create(t, "acme", "in-the-trash")
	for i := range 3 {
		w.create(t, "other", fmt.Sprintf("repo-%d", i))
	}
	w.finished(t, 11)
	got := w.call(t, "acme", "GET", "/repositories/in-the-trash", "")
	if a := w.call(t, "acme", "DELETE", "/repositories/in-the-trash", "", "If-Match", got.etag); a.status != 200 {
		t.Fatalf("trash: %+v", a)
	}
	_ = trashed
	rowsA, rowsB := w.rowsOf(t, w.a), w.rowsOf(t, w.b)
	dirsA, dirsB := w.onDisk(t, w.a), w.onDisk(t, w.b)
	if rowsA < 9 || dirsA != 8 || rowsB < 4 || dirsB != 3 {
		t.Fatalf("before: acme %d rows %d directories, other %d rows %d directories", rowsA, dirsA, rowsB, dirsB)
	}
	// A repository the Organization's own job made while the deletion was running: put on disk right after the disk first said done.
	late := uuid.New()
	w.disk.afterOrgDone = func(org uuid.UUID) {
		if err := w.storage.Ensure(t.Context(), org, late, "main"); err != nil {
			t.Error(err)
		}
	}
	wall.DeleteOrganization(t, w.cell, w.a, 50)
	if rows, dirs := w.rowsOf(t, w.a), w.onDisk(t, w.a); rows != 0 || dirs != 0 {
		t.Errorf("after the deletion acme still has %d rows and %d directories", rows, dirs)
	}
	if _, err := os.Stat(filepath.Join(w.root, "repositories", w.a.Organization().ID().String())); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the Organization's directory is still there: %v", err)
	}
	if rows, dirs := w.rowsOf(t, w.b), w.onDisk(t, w.b); rows != rowsB || dirs != dirsB {
		t.Errorf("the other Organization changed: %d rows %d directories, was %d and %d", rows, dirs, rowsB, dirsB)
	}
	if steps := w.disk.callsOf("remove_organization"); steps < 5 {
		t.Errorf("the disk was erased in %d calls: a batch of 2 over 8 repositories takes more", steps)
	}
}

// A module made with a disk and a server that gives no job queue does not start: it would make records no job follows.
func TestAModuleWithADiskDoesNotStartWithoutAJobQueue(t *testing.T) {
	set, err := module.Load(gitmodule.Module{Disk: gitmodule.NewDiskLink()})
	if err != nil {
		t.Fatal(err)
	}
	deps := moduletest.Deps()
	deps.Crypt = crypttest.New(t)
	register(t, set, &deps)
	if _, err = set.Start(t.Context(), deps); !errors.Is(err, module.ErrStart) {
		t.Errorf("start with no queue: %v", err)
	}
}

// The module is given the transport's storage only after what a crash left in it was erased, and a server with the transport off
// makes no link, so the module keeps records only.
func TestTheTransportErasesWhatACrashLeftBeforeItGivesTheModuleItsStorage(t *testing.T) {
	root := privateRoot(t)
	binary := testlib.NeedTool(t, "git")
	storage, err := role.NewStorage(t.Context(), root, binary, gitRunner{clk: gitDoorClock{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{".removed/half-erased", ".tmp/new-half-built"} {
		if err = os.MkdirAll(filepath.Join(root, d, "objects"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := gitmodule.NewDiskLink()
	org, repo := uuid.New(), uuid.New()
	if err = link.Ensure(t.Context(), org, repo, "main"); !errors.Is(err, gitmodule.ErrDiskNotReady) {
		t.Fatalf("the disk before it was given: %v", err)
	}
	if err = bindDisk(slog.New(slog.NewTextHandler(io.Discard, nil)), storage, link, nil, ""); err != nil {
		t.Fatal(err)
	}
	// What was removed is kept for its retention (this one is young), and what a crash left half-built is erased.
	for d, want := range map[string]int{".removed": 1, ".tmp": 0} {
		if entries, rerr := os.ReadDir(filepath.Join(root, d)); rerr != nil || len(entries) != want {
			t.Errorf("%s holds %d entries after the start (%v), want %d", d, len(entries), rerr, want)
		}
	}
	if err = link.Ensure(t.Context(), org, repo, "main"); err != nil {
		t.Errorf("the disk after it was given: %v", err)
	}
	if err = bindDisk(slog.New(slog.NewTextHandler(io.Discard, nil)), storage, link, nil, ""); !errors.Is(err, gitmodule.ErrDiskSet) {
		t.Errorf("a second disk: %v", err)
	}
	if (gitArgs{}).newDisk() != nil || (gitArgs{listen: "127.0.0.1:0"}).newDisk() == nil {
		t.Error("the link is made when, and only when, the transport is on")
	}
	if err = bindDisk(slog.New(slog.NewTextHandler(io.Discard, nil)), storage, nil, nil, ""); err != nil {
		t.Errorf("no link: %v", err)
	}
}

// entriesOf are the entries of one kind in the Organization acme's ledger, read back from the database.
func (w *diskWorld) entriesOf(t *testing.T, kind entry.Kind) []entry.Row {
	t.Helper()
	var rows []entry.Row
	err := wall.InOrg(t.Context(), w.a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		page, rerr := records.Read(ctx, tx, w.a, records.Query{Kind: kind, From: time.Now().Add(-time.Hour), Until: time.Now().Add(time.Hour)})
		rows = page.Rows
		return rerr
	})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// enqueueDisk puts a disk job straight into the queue, as a record that moved on, a restored backup or an import would leave one.
func (w *diskWorld) enqueueDisk(t *testing.T, scope tenancy.Scope, repo uuid.UUID, wanted string) {
	t.Helper()
	err := wall.InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.queue.Enqueue(ctx, tx, scope, gitmodule.KindDiskSync, map[string]string{"repository": repo.String(), "wanted": wanted})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A removal job whose record exists (live, or in the trash) removes nothing, whatever the ids were used for before: it is recorded as
// refused. Safety does not rest on ids never being reused.
func TestARemovalJobForARecordThatExistsRemovesNothing(t *testing.T) {
	w := newDiskWorld(t, diskOptions{})
	live, trashed := w.create(t, "acme", "live"), w.create(t, "acme", "trashed")
	w.finished(t, 2)
	got := w.call(t, "acme", "GET", "/repositories/trashed", "")
	if a := w.call(t, "acme", "DELETE", "/repositories/trashed", "", "If-Match", got.etag); a.status != 200 {
		t.Fatalf("trash: %+v", a)
	}
	w.enqueueDisk(t, w.a, live, "absent")
	w.enqueueDisk(t, w.a, trashed, "absent")
	if ok, failed := w.finished(t, 2); ok != 2 || failed != 0 {
		t.Fatalf("the runs: %d succeeded, %d failed", ok, failed)
	}
	if n := w.disk.callsOf("remove"); n != 0 {
		t.Errorf("%d removals reached the disk for records that exist", n)
	}
	if n := w.onDisk(t, w.a); n != 2 {
		t.Errorf("%d repositories on disk, want 2", n)
	}
	if n := len(w.entriesOf(t, gitmodule.KindDiskRefused)); n != 2 {
		t.Errorf("%d refusals recorded, want 2", n)
	}
}

// A job that fails every attempt gives up in the open on its last: a ledger entry, no error left for nobody to see, and the disk as it
// was.
func TestAJobThatFailsEveryAttemptGivesUpInTheLedger(t *testing.T) {
	w := newDiskWorld(t, diskOptions{})
	w.disk.failBefore["ensure"] = 1000
	w.create(t, "acme", "stuck")
	w.create(t, "acme", "stuck-too")
	if ok, failed := w.finished(t, 20); ok != 2 || failed != 18 {
		t.Fatalf("the twenty attempts: %d succeeded, %d failed, want 18 failed and the last of each a recorded give-up", ok, failed)
	}
	if n := len(w.entriesOf(t, gitmodule.KindDiskGaveUp)); n != 2 {
		t.Fatalf("%d give-up entries, want 2", n)
	}
	// Both are looked for again later by the reconciler, which is one job for the Organization however many gave up; beside it waits
	// the one look at the repositories that are waited for, which their creation queued.
	if n := w.scheduled(t); n != 2 {
		t.Fatalf("%d jobs wait to run later, want the reconcile and the look at what is waited for", n)
	}
	if n := w.onDisk(t, w.a); n != 0 {
		t.Fatalf("%d repositories on disk, want none", n)
	}
}

// scheduled is how many jobs of the Organization acme wait to run later.
func (w *diskWorld) scheduled(t *testing.T) int64 {
	t.Helper()
	var stats operate.Stats
	err := wall.InOrg(t.Context(), w.a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		stats, err = w.queue.Stats(ctx, tx, w.a)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return stats.Scheduled
}

// The reconciler, a page of two records at a time, makes the repositories that have a record and no directory, reports a directory
// with no record, and removes nothing.
func TestTheReconcilerMakesWhatIsMissingReportsWhatHasNoRecordAndRemovesNothing(t *testing.T) {
	w := newDiskWorld(t, diskOptions{page: 2})
	org := w.a.Organization().ID()
	for i := range 5 {
		w.create(t, "acme", fmt.Sprintf("repo-%d", i))
	}
	w.finished(t, 5)
	listed, err := w.storage.List(org, 100)
	if err != nil || len(listed) != 5 {
		t.Fatalf("listing: %v, %v", listed, err)
	}
	for _, repo := range listed[:3] {
		if err = w.storage.Remove(t.Context(), org, repo); err != nil {
			t.Fatal(err)
		}
	}
	orphan := uuid.New()
	if err = w.storage.Ensure(t.Context(), org, orphan, "main"); err != nil {
		t.Fatal(err)
	}
	removes := w.disk.callsOf("remove") // the three the test removed itself went through the storage, not the module's disk
	if a := w.call(t, "acme", "POST", "/disk/reconcile", "{}"); a.status != 202 {
		t.Fatalf("reconcile: %+v", a)
	}
	// Five records in pages of two: three reconcile jobs, and the three missing repositories are made.
	if ok, failed := w.finished(t, 3+3); ok != 6 || failed != 0 {
		t.Fatalf("the runs: %d succeeded, %d failed", ok, failed)
	}
	if n := w.onDisk(t, w.a); n != 5+1 {
		t.Errorf("%d directories on disk, want 5 records and the orphan", n)
	}
	if ok, eerr := w.storage.Exists(org, orphan); eerr != nil || !ok {
		t.Errorf("the reconciler removed a directory that has no record: %v, %v", ok, eerr)
	}
	if n := w.disk.callsOf("remove") - removes; n != 0 {
		t.Errorf("the reconciler asked for %d removals", n)
	}
	w.expectReportNaming(t, orphan)
}

// expectReportNaming says the reconciler's reports in the ledger name the directory that has no record.
func (w *diskWorld) expectReportNaming(t *testing.T, orphan uuid.UUID) {
	t.Helper()
	var all []string
	for _, r := range w.entriesOf(t, gitmodule.KindDiskReconciled) {
		all = append(all, string(r.Facts))
	}
	if report := strings.Join(all, " "); !strings.Contains(report, orphan.String()) {
		t.Errorf("the reports are %s, want one that names the directory %s with no record", report, orphan)
	}
}

// A removal that fails every attempt gives up in the open too, and leaves the repository where it was.
func TestARemovalThatFailsEveryAttemptGivesUpAndLeavesTheRepository(t *testing.T) {
	w := newDiskWorld(t, diskOptions{})
	id := w.create(t, "acme", "stays")
	w.finished(t, 1)
	w.disk.failBefore["remove"] = 1000
	w.purge(t, "acme", "stays", id)
	if ok, failed := w.finished(t, 10); ok != 1 || failed != 9 {
		t.Fatalf("the ten attempts: %d succeeded, %d failed", ok, failed)
	}
	if n := len(w.entriesOf(t, gitmodule.KindDiskGaveUp)); n != 1 {
		t.Errorf("%d give-up entries, want 1", n)
	}
	if n := w.scheduled(t); n != 1 { // the creation's look at what is waited for
		t.Errorf("%d jobs wait to run later after a removal gave up, want only the creation's: a removal is not looked for again", n)
	}
	if n := w.onDisk(t, w.a); n != 1 {
		t.Errorf("%d repositories on disk, want the one the removal could not take", n)
	}
}

// A repository removed by a purge is kept whole under .removed, not erased.
func TestAPurgedRepositoryIsKeptWholeUnderRemoved(t *testing.T) {
	w := newDiskWorld(t, diskOptions{})
	id := w.create(t, "acme", "kept-a-while")
	w.finished(t, 1)
	w.purge(t, "acme", "kept-a-while", id)
	w.finished(t, 1)
	days, err := os.ReadDir(filepath.Join(w.root, ".removed"))
	if err != nil || len(days) != 1 {
		t.Fatalf(".removed holds %v (%v), want one day directory", days, err)
	}
	kept, err := os.ReadDir(filepath.Join(w.root, ".removed", days[0].Name()))
	if err != nil || len(kept) != 1 || !strings.HasPrefix(kept[0].Name(), id.String()+"-") {
		t.Fatalf("the day holds %v (%v), want the purged repository, whole", kept, err)
	}
	if _, err = os.Stat(filepath.Join(w.root, ".removed", days[0].Name(), kept[0].Name(), "HEAD")); err != nil {
		t.Errorf("the kept directory is not whole: %v", err)
	}
}

// A second process on one storage root is refused at start, with the error that says so; the first lets go when it stops.
func TestASecondGitTransportOnOneStorageRootIsRefused(t *testing.T) {
	root := privateRoot(t)
	args := gitArgs{listen: "127.0.0.1:0", root: root, binary: "/usr/bin/git"}
	wrap := func(*role.Server) (http.Handler, error) { return http.NotFoundHandler(), nil }
	stop, err := startGit(t.Context(), slog.New(slog.DiscardHandler), gitTestClock(), args, versionRunner{}, wrap)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = startGit(t.Context(), slog.New(slog.DiscardHandler), gitTestClock(), args, versionRunner{}, wrap); !errors.Is(err, role.ErrRootLocked) {
		t.Errorf("a second transport on the root: %v, want ErrRootLocked", err)
	}
	grace, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err = stop(grace); err != nil {
		t.Fatal(err)
	}
	stop, err = startGit(t.Context(), slog.New(slog.DiscardHandler), gitTestClock(), args, versionRunner{}, wrap)
	if err != nil {
		t.Fatalf("the root after the first stopped: %v", err)
	}
	if err = stop(grace); err != nil {
		t.Fatal(err)
	}
}

// A storage whose clock cannot be trusted to age the removed repositories keeps them and says so, and the server still starts; the
// operator's flag says the clock is right, and then it erases by it.
func TestAClockThatCannotBeTrustedKeepsTheRemovedAndNotTheServerFromStarting(t *testing.T) {
	root := privateRoot(t)
	if err := os.WriteFile(filepath.Join(root, ".highwater"), []byte("1577836800\n"), 0o600); err != nil { // 2020
		t.Fatal(err)
	}
	clk := gitTestClock()
	// In this order: trusting the clock moves the mark to it, for good.
	for _, c := range []struct {
		name string
		g    gitArgs
	}{{"the clock is not trusted", gitArgs{}}, {"the operator trusts it", gitArgs{trustClock: gitTestClock().Now().UTC().Format(time.DateOnly)}}} {
		name, g := c.name, c.g
		storage, err := role.NewStorage(t.Context(), root, "/usr/bin/git", versionRunner{}, g.storageOptions(clk)...)
		if err != nil {
			t.Fatal(err)
		}
		var log bytes.Buffer
		if err = bindDisk(slog.New(slog.NewTextHandler(&log, nil)), storage, gitmodule.NewDiskLink(), nil, ""); err != nil {
			t.Fatalf("%s: the server did not start: %v", name, err)
		}
		warned := strings.Contains(log.String(), "cannot be trusted")
		if warned == (g.trustClock != "") {
			t.Errorf("%s: warned %v, log %q", name, warned, log.String())
		}
		if err = storage.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// The retention flag below a day is refused when the transport is on.
func TestTheRemovedRetentionOfTheTransportIsAtLeastADay(t *testing.T) {
	if err := (gitArgs{listen: "127.0.0.1:0", root: "/x", retention: time.Hour}).validate(); err == nil {
		t.Error("a retention of an hour was accepted")
	}
	if err := (gitArgs{listen: "127.0.0.1:0", root: "/x", retention: 24 * time.Hour}).validate(); err != nil {
		t.Errorf("a retention of a day: %v", err)
	}
	if err := (gitArgs{listen: "127.0.0.1:0", root: "/x"}).validate(); err != nil {
		t.Errorf("the default retention: %v", err)
	}
}

// diskStationPermission is the one thing of the identity part the module's Station routes need to be a valid contract: the permission
// Stations hold, which the identity part declares in the server.
type diskStationPermission struct{}

func (diskStationPermission) Name() string { return "access" }
func (diskStationPermission) Contract() contract.Fragment {
	return contract.Fragment{Name: "access", Data: []byte("x-launchway-permissions:\n  stations.work:\n    description: \"Lets a Station work its pool.\"\n    held: station\n")}
}
func (diskStationPermission) Register(*api.Registry) error { return nil }

// How long a new repository waits for the disk, with the queue as a server runs it, when it has nothing to do and when a hundred other
// jobs of the Organization wait ahead. This is how long a repository says it is preparing.
//
// Measured on 2026-12-22 (a workstation, capped at four cores): idle, half within 0.21 s and all within 0.24 s; a
// hundred waiting, half within 1.2 s and all within 1.5 s.
func TestHowLongANewRepositoryWaitsForItsDiskJob(t *testing.T) {
	const samples, others = 10, 100
	w := newDiskWorld(t, diskOptions{served: true})
	waited := func(name string) time.Duration {
		began := gitDoorClock{}.Now()
		id := w.create(t, "acme", name)
		dir := filepath.Join(w.root, "repositories", w.a.Organization().ID().String(), id.String()[len(id.String())-2:], id.String()+".git")
		if _, err := untilThere(t.Context(), dir); err != nil {
			t.Fatal(err)
		}
		return gitDoorClock{}.Now().Sub(began)
	}
	var idle, busy []time.Duration
	for i := range samples {
		idle = append(idle, waited(fmt.Sprintf("idle-%d", i)))
	}
	first := w.create(t, "acme", "first")
	for i := range 3 {
		err := wall.InOrg(t.Context(), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			payloads := make([]any, others)
			for j := range payloads {
				payloads[j] = map[string]string{"repository": first.String(), "wanted": "present"}
			}
			_, err := w.queue.EnqueueMany(ctx, tx, w.a, gitmodule.KindDiskSync, payloads)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		busy = append(busy, waited(fmt.Sprintf("busy-%d", i)))
	}
	slices.Sort(idle)
	slices.Sort(busy)
	t.Logf("idle: half within %s, all within %s; %d jobs waiting: half within %s, all within %s", idle[samples/2], idle[samples-1], others, busy[len(busy)/2], busy[len(busy)-1])
	if idle[samples-1] > 1500*time.Millisecond {
		t.Errorf("a new repository waited %s for the disk on an idle queue", idle[samples-1])
	}
}

// A Git server of the release before makes a repository and knows nothing of the row that says it is being made. The reconciler, which
// an operator runs and a creation queues for later, takes the row away once the repository is on disk, and leaves a row of one that is not.
func TestTheReconcilerEndsTheWaitOfARepositoryThatIsOnDisk(t *testing.T) {
	for name, start := range map[string]func(t *testing.T, w *diskWorld){
		"run by an operator": func(t *testing.T, w *diskWorld) {
			if a := w.call(t, "acme", "POST", "/disk/reconcile", "{}"); a.status != 202 {
				t.Fatalf("reconcile: %+v", a)
			}
		},
		"queued by a creation": func(t *testing.T, w *diskWorld) {
			err := wall.InOrg(t.Context(), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
				_, qerr := w.queue.Enqueue(ctx, tx, w.a, gitmodule.KindReconcile, map[string]bool{"waiting": true})
				return qerr
			})
			if err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newDiskWorld(t, diskOptions{})
			id := w.create(t, "acme", "made-by-the-old")
			w.finished(t, 1)
			err := wall.InOrg(t.Context(), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
				return gitdb.New(tx).StorageWanted(ctx, gitdb.StorageWantedParams{OrgID: w.a.Organization().ID(), RepositoryID: id, At: time.Now()})
			})
			if err != nil {
				t.Fatal(err)
			}
			if a := w.call(t, "acme", "GET", "/repositories/made-by-the-old", ""); a.body["storage"] != "preparing" {
				t.Fatalf("before: %+v", a)
			}
			start(t, w)
			if ok, failed := w.finished(t, 1); ok != 1 || failed != 0 {
				t.Fatalf("the runs: %d succeeded, %d failed", ok, failed)
			}
			if a := w.call(t, "acme", "GET", "/repositories/made-by-the-old", ""); a.body["storage"] != "ready" {
				t.Errorf("after: %+v", a)
			}
		})
	}
}

// Asking for a pass of the reconciler again while one waits to start queues no second one, and another Organization's waits on its own.
func TestOneAskedForPassOfTheReconcilerWaitsForAnOrganization(t *testing.T) {
	w := newDiskWorld(t, diskOptions{hold: true})
	for _, org := range []string{"acme", "acme", "acme", "other"} {
		if a := w.call(t, org, "POST", "/disk/reconcile", "{}"); a.status != 202 {
			t.Fatalf("reconcile of %s: %+v", org, a)
		}
	}
	w.start(t)
	if ok, failed := w.finished(t, 2); ok != 2 || failed != 0 {
		t.Fatalf("the passes: %d succeeded, %d failed", ok, failed)
	}
	if err := wait.For(t.Context(), "a third pass, which must not come", time.Second); err != nil {
		t.Fatal(err)
	}
	select {
	case o := <-w.runs:
		t.Errorf("a third pass ran: %v", o)
	default:
	}
}
