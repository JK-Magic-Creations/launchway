package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// The repositories of the platform's Git server live on disk, and the database record is the authority over them: a repository
// exists when its row does. The unit that makes or purges a row enqueues, in the same transaction, a job that makes or removes the
// repository on disk, so the two cannot disagree for longer than a job takes. The job repeats safely at any point: making a
// repository that is there and removing one that is not are both quiet. A job that ran late, after the record had moved on (a
// repository made and purged before its first job ran), is caught when it ends and answered with a removal.

// KindDiskSync is the kind of the job that brings one repository on disk to what its record says.
const KindDiskSync = "git.disk_sync"

// NeedsRepositories is what the jobs of the module that touch a repository need of the server that runs them (jobs.KindOptions.Needs): its
// disk and a Git that reads it, which the server with the Git transport has and the others do not. They work on the disk (KindDiskSync
// and KindReconcile) or read history (KindPullRead, KindPullRetip,
// KindPullBranch, KindCommitSettle). The other jobs read and write the database alone, and any server runs them.
const NeedsRepositories = "git"

// diskAttempts is how many times a disk job is tried before the queue parks it, where an operator sees it among the stuck jobs and
// retries it. The disk may be unavailable for a while at start, so the number is above the queue's default.
const diskAttempts = 10

// Disk is where the platform's Git server keeps its repositories. Every method is safe to repeat and to run after a crash at any
// point, and works on the ids it is given and nothing else.
type Disk interface {
	// Ensure makes the repository, whose HEAD names defaultBranch, and does nothing if it is already there.
	Ensure(ctx context.Context, org, repo uuid.UUID, defaultBranch string) error
	// Head is the branch the HEAD of the repository names, which a clone checks out, and SetHead makes it name another.
	Head(org, repo uuid.UUID) (string, error)
	SetHead(ctx context.Context, org, repo uuid.UUID, branch string) error
	// Remove removes the repository, and does nothing if it is not there.
	Remove(ctx context.Context, org, repo uuid.UUID) error
	// RemoveOrganization removes at most limit of one Organization's repositories, with the directories that held them, and says
	// whether nothing of the Organization is left on disk.
	RemoveOrganization(ctx context.Context, org uuid.UUID, limit int) (done bool, err error)
	// Exists says whether the repository is on disk and fit to serve.
	Exists(org, repo uuid.UUID) (bool, error)
	// List names at most limit of the repositories on disk under one Organization, by the id in each directory name.
	List(org uuid.UUID, limit int) ([]uuid.UUID, error)
	// SweepRemoved erases at most limit of the removed repositories that have been kept for the whole retention, and says whether
	// more are due.
	SweepRemoved(limit int) (more bool, err error)
	// Maintain packs a repository that has gathered enough to be worth it, and does nothing to any other or to one that is not there.
	Maintain(ctx context.Context, org, repo uuid.UUID) error
}

// ErrDiskNotReady means the disk was asked for before the server gave it: the work is tried again.
var ErrDiskNotReady = errors.New("git: the disk of the repositories is not ready yet")

// ErrStorageNotVerified means a repository was asked for on a disk the server has not verified yet: a record made now would have no
// directory behind it until the check ends, so nothing is made and the caller tries again.
var ErrStorageNotVerified = errors.New("git: the storage is not verified yet")

// ErrDiskSet means a DiskLink was given its disk twice, or none.
var ErrDiskSet = errors.New("git: the disk is nil or was already set")

// DiskLink is the disk as the module is given it: the modules start before the Git transport makes its storage, so the server
// makes a link, gives it to the module (Module.Disk) and sets the disk once it exists. A module made with no link keeps records
// only and touches no disk.
type DiskLink struct {
	d      atomic.Pointer[Disk]
	browse browserHolder
}

// NewDiskLink makes a link with no disk yet.
func NewDiskLink() *DiskLink { return &DiskLink{} }

// Set gives the link its disk, once.
func (l *DiskLink) Set(d Disk) error {
	if d == nil || !l.d.CompareAndSwap(nil, &d) {
		return ErrDiskSet
	}
	return nil
}

// Ready says the link was given its disk, which the server does once the storage is verified (see ErrStorageNotVerified).
func (l *DiskLink) Ready() bool { return l.d.Load() != nil }

// Serves says the server has the repositories at hand now: the disk was given, so it is verified, and there is a Git to read it. It is what the
// server says of NeedsRepositories; a server with no transport has no link and serves none.
func (l *DiskLink) Serves() bool { return l != nil && l.Ready() && l.browse.b.Load() != nil }

func (l *DiskLink) get() (Disk, error) {
	d := l.d.Load()
	if d == nil {
		return nil, ErrDiskNotReady
	}
	return *d, nil
}

// Ensure is Disk.Ensure on the disk the link was given.
func (l *DiskLink) Ensure(ctx context.Context, org, repo uuid.UUID, defaultBranch string) error {
	d, err := l.get()
	if err != nil {
		return err
	}
	return d.Ensure(ctx, org, repo, defaultBranch)
}

// Head is Disk.Head on the disk the link was given.
func (l *DiskLink) Head(org, repo uuid.UUID) (string, error) {
	d, err := l.get()
	if err != nil {
		return "", err
	}
	return d.Head(org, repo)
}

// SetHead is Disk.SetHead on the disk the link was given.
func (l *DiskLink) SetHead(ctx context.Context, org, repo uuid.UUID, branch string) error {
	d, err := l.get()
	if err != nil {
		return err
	}
	return d.SetHead(ctx, org, repo, branch)
}

// Remove is Disk.Remove on the disk the link was given.
func (l *DiskLink) Remove(ctx context.Context, org, repo uuid.UUID) error {
	d, err := l.get()
	if err != nil {
		return err
	}
	return d.Remove(ctx, org, repo)
}

// Exists is Disk.Exists on the disk the link was given.
func (l *DiskLink) Exists(org, repo uuid.UUID) (bool, error) {
	d, err := l.get()
	if err != nil {
		return false, err
	}
	return d.Exists(org, repo)
}

// List is Disk.List on the disk the link was given.
func (l *DiskLink) List(org uuid.UUID, limit int) ([]uuid.UUID, error) {
	d, err := l.get()
	if err != nil {
		return nil, err
	}
	return d.List(org, limit)
}

// Maintain is Disk.Maintain on the disk the link was given.
func (l *DiskLink) Maintain(ctx context.Context, org, repo uuid.UUID) error {
	d, err := l.get()
	if err != nil {
		return err
	}
	return d.Maintain(ctx, org, repo)
}

// SweepRemoved is Disk.SweepRemoved on the disk the link was given.
func (l *DiskLink) SweepRemoved(limit int) (bool, error) {
	d, err := l.get()
	if err != nil {
		return false, err
	}
	return d.SweepRemoved(limit)
}

// RemoveOrganization is Disk.RemoveOrganization on the disk the link was given.
func (l *DiskLink) RemoveOrganization(ctx context.Context, org uuid.UUID, limit int) (bool, error) {
	d, err := l.get()
	if err != nil {
		return false, err
	}
	return d.RemoveOrganization(ctx, org, limit)
}

// The three things a disk job may be asked for.
const (
	wantHead    = "head"
	wantPresent = "present"
	wantAbsent  = "absent"
)

// Queue is the part of the kernel's job queue the module uses: it adds a job in the unit's transaction (module.Jobs).
type Queue interface {
	EnqueueFor(ctx context.Context, u *work.Unit, kind string, payload any, opts ...jobs.Option) (jobs.JobID, error)
}

// diskTask is the payload of a disk job. It names a repository of the Organization the job belongs to and nothing else: the
// Organization is the job's own, and the job cannot name another.
type diskTask struct {
	Repository string `json:"repository"`
	Wanted     string `json:"wanted"`
	Branch     string `json:"branch,omitempty"`
}

// wantDisk enqueues, in the unit's transaction, the job that makes the repository of the record on disk (wantPresent) or removes
// it (wantAbsent), or has its HEAD follow the record (wantHead). It does nothing when the repository's Git server is one the customer runs; a repository on the platform's server
// with no disk to keep it is refused (the unit that made the record is ended with it), so a record of the platform's server always has a
// directory or a job that makes it. A removal is never refused: the job waits for a server that has the disk.
func (h *Hosting) wantDisk(ctx context.Context, u *work.Unit, server Server, repo uuid.UUID, wanted, branch string) error {
	if server.RunBy != RunByPlatform || (wanted == wantAbsent && h.recordsOnly) {
		return nil
	}
	if wanted == wantAbsent {
		// Any server records a removal; the job waits for the one that has the disk.
		return h.enqueueDisk(ctx, u, diskTask{Repository: repo.String(), Wanted: wanted})
	}
	if h.disk == nil && !h.heldByPeer {
		if h.recordsOnly {
			return nil
		}
		return h.noDisk()
	}
	if link, ok := h.disk.(*DiskLink); ok && !link.Ready() {
		return ErrStorageNotVerified
	}
	if err := h.enqueueDisk(ctx, u, diskTask{Repository: repo.String(), Wanted: wanted, Branch: branch}); err != nil || wanted == wantHead {
		return err // a repository whose HEAD follows the record is there, and goes on being served
	}
	// Looked at again later, in case a server of an earlier release, which ends no wait, takes the job: one such look waits at a time.
	if _, err := h.jobs.EnqueueFor(ctx, u, KindReconcile, reconcileTask{Waiting: true}, jobs.Delay(waitLook), jobs.DedupKey(waitLookKey)); err != nil {
		return err
	}
	return gitdb.New(u.Tx()).StorageWanted(ctx, gitdb.StorageWantedParams{OrgID: u.Organization(), RepositoryID: repo, At: u.Now()})
}

func (h *Hosting) enqueueDisk(ctx context.Context, u *work.Unit, t diskTask) error {
	_, err := h.jobs.EnqueueFor(ctx, u, KindDiskSync, t, jobs.MaxAttempts(diskAttempts))
	return err
}

// noDisk is the refusal of a repository on the platform's own Git server by a module that keeps no disk: records only are for the
// Git servers the customer runs.
func (*Hosting) noDisk() error {
	return refuse(ErrNotAvailable, "this server keeps no repositories on disk, so it cannot make a repository on the platform's Git server; a Git server the customer runs can hold it")
}

// waitLook is how long after a repository is asked for the waited-for ones are looked at, and waitLookKey keeps it to one look waiting.
const (
	waitLook    = 10 * time.Minute
	waitLookKey = "git.end-waits"
)

// reconcileRetry is how long after a creation gave up the reconciler looks again for what is missing on disk, and reconcileRetryKey
// keeps a second give-up from queueing a second one while the first is waiting.
const (
	reconcileRetry    = time.Hour
	reconcileRetryKey = "git.reconcile-after-give-up"
)

// sweepEvery is how many removed repositories past their retention a disk job erases when it ends: the erasure of what Delete kept
// is done a few at a time by the work that makes more of it, and at the start of the server.
const sweepEvery = 16

// diskSync is the handler of the disk job: it does the disk's part with no transaction held, then returns the short unit that
// checks the record again. A removal is done in that unit, after the record is read, never before: a record that exists is never
// answered with a removal, whatever the ids were used for before (an import that kept them, a database restored from a backup).
// A job that has failed its last attempt gives up in the open: an entry in the ledger and a line in the log, and the repository is
// left as it is (a removal keeps nothing to lose; a missing repository is made by the reconciler).
func (h *Hosting) diskSync(ctx context.Context, ref work.Ref, payload []byte) (jobs.Record, error) {
	return h.diskSyncFor(ctx, ref.Organization(), ref.Attempt(), payload)
}

// diskSyncFor is diskSync for the Organization and the attempt the job's reference says.
func (h *Hosting) diskSyncFor(ctx context.Context, org uuid.UUID, attempt int, payload []byte) (jobs.Record, error) {
	var t diskTask
	if err := json.Unmarshal(payload, &t); err != nil {
		return nil, fmt.Errorf("git: the disk job's payload is not one: %w", err)
	}
	repo, err := uuid.Parse(t.Repository)
	if err != nil || repo == uuid.Nil {
		return nil, fmt.Errorf("git: the disk job names no repository: %q", t.Repository)
	}
	if h.disk == nil {
		return nil, ErrDiskNotReady
	}
	last := attempt >= diskAttempts
	switch t.Wanted {
	case wantPresent:
		if err = h.disk.Ensure(ctx, org, repo, t.Branch); err != nil {
			return h.failed(repo, t.Wanted, last, err)
		}
		h.tidy()
		return func(ctx context.Context, u *work.Unit) error { return h.settle(ctx, u, repo) }, nil
	case wantHead:
		return func(ctx context.Context, u *work.Unit) error { return h.followHead(ctx, u, repo, last) }, nil
	case wantAbsent:
		h.tidy()
		return func(ctx context.Context, u *work.Unit) error { return h.removeGone(ctx, u, repo, last) }, nil
	}
	return nil, fmt.Errorf("git: the disk job wants %q", t.Wanted)
}

// failed ends a disk job that could not do its part: an error to be tried again, or on the last attempt a unit that records that the
// job gave up.
func (h *Hosting) failed(repo uuid.UUID, wanted string, last bool, err error) (jobs.Record, error) {
	if !last {
		return nil, err
	}
	return func(ctx context.Context, u *work.Unit) error { return h.giveUp(ctx, u, repo, wanted, err) }, nil
}

func (h *Hosting) giveUp(ctx context.Context, u *work.Unit, repo uuid.UUID, wanted string, cause error) error {
	if h.log != nil {
		h.log.Error("a disk job gave up", "repository", repo, "wanted", wanted, "attempts", diskAttempts, "error", cause)
	}
	if err := u.Record(ctx, entry.Entry{Kind: KindDiskGaveUp, Target: target(repo), Facts: map[string]any{"wanted": wanted, "attempts": int64(diskAttempts)}}); err != nil {
		return err
	}
	if wanted != wantPresent {
		return nil
	}
	if err := gitdb.New(u.Tx()).StorageFailed(ctx, gitdb.StorageFailedParams{OrgID: u.Organization(), RepositoryID: repo, Reason: storageReason(cause), At: u.Now()}); err != nil {
		return err
	}
	// A repository that could not be made is looked for again, later, by the reconciler: one job at a time per Organization, however
	// many repositories gave up, and it makes what is still missing. It is the way back for a disk that was full or gone for a while.
	_, err := h.jobs.EnqueueFor(ctx, u, KindReconcile, reconcileTask{}, jobs.Delay(reconcileRetry), jobs.DedupKey(reconcileRetryKey))
	return err
}

// tidy erases a few removed repositories that have been kept for the whole retention. It never fails a job: what it cannot erase now
// is erased by a later one or at the next start.
func (h *Hosting) tidy() {
	if _, err := h.disk.SweepRemoved(sweepEvery); err != nil && h.log != nil {
		h.log.Warn("the disk could not erase the removed repositories that are past their retention", "error", err)
	}
}

// settle ends a job that made a repository by reading the record again. A repository made on disk whose record is gone (it was
// purged while the job ran, or before it started) is removed by a job of its own: the disk answered an old question, and the record,
// which is the authority, has moved on. That job reads the record again before it removes anything.
func (h *Hosting) settle(ctx context.Context, u *work.Unit, repo uuid.UUID) error {
	_, err := gitdb.New(u.Tx()).RepositoryExists(ctx, gitdb.RepositoryExistsParams{OrgID: u.Organization(), ID: repo})
	if err == nil {
		// The record is there, and the repository on disk is what it should be: it is no longer being made.
		return gitdb.New(u.Tx()).StorageMade(ctx, gitdb.StorageMadeParams{OrgID: u.Organization(), RepositoryID: repo})
	}
	if !tenancy.IsNoRows(err) {
		return err
	}
	return h.enqueueDisk(ctx, u, diskTask{Repository: repo.String(), Wanted: wantAbsent})
}

// followHead makes the HEAD on disk name the default branch of the record, which is what a clone checks out. The record is read locked in the
// unit that sets the disk, so that of two changes of the branch the last one is what the disk ends with, in whatever order their jobs run. A
// repository that is not live is left: the reconciler looks at it once it is.
func (h *Hosting) followHead(ctx context.Context, u *work.Unit, repo uuid.UUID, last bool) error {
	row, err := gitdb.New(u.Tx()).LockLive(ctx, gitdb.LockLiveParams{OrgID: u.Organization(), ID: repo})
	if tenancy.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = h.disk.SetHead(ctx, u.Organization(), repo, row.DefaultBranch); err != nil && last {
		return h.giveUp(ctx, u, repo, wantHead, err)
	}
	return err
}

// removeGone removes a repository from disk when, and only when, its record is gone, in the unit that read the record (a record in
// any state, the trash included, forbids the removal: it is recorded as refused). The removal keeps the directory under .removed for
// the retention (see the Disk), so even a wrong one is recoverable.
func (h *Hosting) removeGone(ctx context.Context, u *work.Unit, repo uuid.UUID, last bool) error {
	_, err := gitdb.New(u.Tx()).RepositoryExists(ctx, gitdb.RepositoryExistsParams{OrgID: u.Organization(), ID: repo})
	switch {
	case err == nil:
		return u.Record(ctx, entry.Entry{Kind: KindDiskRefused, Target: target(repo)})
	case !tenancy.IsNoRows(err):
		return err
	}
	if err = h.disk.Remove(ctx, u.Organization(), repo); err != nil {
		if last {
			return h.giveUp(ctx, u, repo, wantAbsent, err)
		}
		return err
	}
	return nil
}
