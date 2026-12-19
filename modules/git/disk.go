package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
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

// diskAttempts is how many times a disk job is tried before the queue parks it, where an operator sees it among the stuck jobs and
// retries it. The disk may be unavailable for a while at start, so the number is above the queue's default.
const diskAttempts = 10

// Disk is where the platform's Git server keeps its repositories. Every method is safe to repeat and to run after a crash at any
// point, and works on the ids it is given and nothing else.
type Disk interface {
	// Ensure makes the repository, whose HEAD names defaultBranch, and does nothing if it is already there.
	Ensure(ctx context.Context, org, repo uuid.UUID, defaultBranch string) error
	// Remove removes the repository, and does nothing if it is not there.
	Remove(ctx context.Context, org, repo uuid.UUID) error
	// RemoveOrganization removes at most limit of one Organization's repositories, with the directories that held them, and says
	// whether nothing of the Organization is left on disk.
	RemoveOrganization(ctx context.Context, org uuid.UUID, limit int) (done bool, err error)
}

// ErrDiskNotReady means the disk was asked for before the server gave it: the work is tried again.
var ErrDiskNotReady = errors.New("git: the disk of the repositories is not ready yet")

// ErrDiskSet means a DiskLink was given its disk twice, or none.
var ErrDiskSet = errors.New("git: the disk is nil or was already set")

// DiskLink is the disk as the module is given it: the modules start before the Git transport makes its storage, so the server
// makes a link, gives it to the module (Module.Disk) and sets the disk once it exists. A module made with no link keeps records
// only and touches no disk.
type DiskLink struct{ d atomic.Pointer[Disk] }

// NewDiskLink makes a link with no disk yet.
func NewDiskLink() *DiskLink { return &DiskLink{} }

// Set gives the link its disk, once.
func (l *DiskLink) Set(d Disk) error {
	if d == nil || !l.d.CompareAndSwap(nil, &d) {
		return ErrDiskSet
	}
	return nil
}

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

// Remove is Disk.Remove on the disk the link was given.
func (l *DiskLink) Remove(ctx context.Context, org, repo uuid.UUID) error {
	d, err := l.get()
	if err != nil {
		return err
	}
	return d.Remove(ctx, org, repo)
}

// RemoveOrganization is Disk.RemoveOrganization on the disk the link was given.
func (l *DiskLink) RemoveOrganization(ctx context.Context, org uuid.UUID, limit int) (bool, error) {
	d, err := l.get()
	if err != nil {
		return false, err
	}
	return d.RemoveOrganization(ctx, org, limit)
}

// The two things a disk job may be asked for.
const (
	wantPresent = "present"
	wantAbsent  = "absent"
)

// diskTask is the payload of a disk job. It names a repository of the Organization the job belongs to and nothing else: the
// Organization is the job's own, and the job cannot name another.
type diskTask struct {
	Repository string `json:"repository"`
	Wanted     string `json:"wanted"`
	Branch     string `json:"branch,omitempty"`
}

// wantDisk enqueues, in the unit's transaction, the job that makes the repository of the record on disk (wantPresent) or removes
// it (wantAbsent). It does nothing when the module keeps no disk, or when the repository's Git server is one the customer runs.
func (h *Hosting) wantDisk(ctx context.Context, u *work.Unit, server Server, repo uuid.UUID, wanted, branch string) error {
	if h.disk == nil || server.RunBy != RunByPlatform {
		return nil
	}
	return h.enqueueDisk(ctx, u, diskTask{Repository: repo.String(), Wanted: wanted, Branch: branch})
}

func (h *Hosting) enqueueDisk(ctx context.Context, u *work.Unit, t diskTask) error {
	_, err := h.jobs.EnqueueFor(ctx, u, KindDiskSync, t, jobs.MaxAttempts(diskAttempts))
	return err
}

// diskSync is the handler of the disk job: it does the disk's part with no transaction held, then returns the short unit that
// checks the record again.
func (h *Hosting) diskSync(ctx context.Context, ref work.Ref, payload []byte) (jobs.Record, error) {
	var t diskTask
	if err := json.Unmarshal(payload, &t); err != nil {
		return nil, fmt.Errorf("git: the disk job's payload is not one: %w", err)
	}
	repo, err := uuid.Parse(t.Repository)
	if err != nil || repo == uuid.Nil {
		return nil, fmt.Errorf("git: the disk job names no repository: %q", t.Repository)
	}
	// The Organization is the job's own.
	org := ref.Organization()
	switch t.Wanted {
	case wantPresent:
		err = h.disk.Ensure(ctx, org, repo, t.Branch)
	case wantAbsent:
		err = h.disk.Remove(ctx, org, repo)
	default:
		return nil, fmt.Errorf("git: the disk job wants %q", t.Wanted)
	}
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, u *work.Unit) error { return h.settle(ctx, u, repo, t.Wanted) }, nil
}

// settle ends a disk job by reading the record again. A repository made on disk whose record is gone (it was purged while the job
// ran, or before it started) is removed by a job of its own: the disk answered an old question, and the record, which is the
// authority, has moved on. A removal needs no check, because a purged repository never comes back.
func (h *Hosting) settle(ctx context.Context, u *work.Unit, repo uuid.UUID, wanted string) error {
	if wanted != wantPresent {
		return nil
	}
	_, err := gitdb.New(u.Tx()).RepositoryExists(ctx, gitdb.RepositoryExistsParams{OrgID: u.Organization(), ID: repo})
	if !tenancy.IsNoRows(err) {
		return err // nil: the record is there, and the repository on disk is what it should be
	}
	return h.enqueueDisk(ctx, u, diskTask{Repository: repo.String(), Wanted: wantAbsent})
}
