package git

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// GiveUp is what a disk job does on its last attempt, for the tests of what it leaves.
func (h *Hosting) GiveUp(ctx context.Context, u *work.Unit, repo uuid.UUID, wanted string, cause error) error {
	return h.giveUp(ctx, u, repo, wanted, cause)
}

// The two things a disk job wants.
const (
	WantPresent = wantPresent
	WantAbsent  = wantAbsent
)

// DiskSync and Reconcile are the handlers of the two jobs, for the tests that run them with a disk of their own.
func (h *Hosting) DiskSync(ctx context.Context, org uuid.UUID, attempt int, payload []byte) (jobs.Record, error) {
	return h.diskSyncFor(ctx, org, attempt, payload)
}

func (h *Hosting) Reconcile(ctx context.Context, ref work.Ref, payload []byte) (jobs.Record, error) {
	return h.reconcile(ctx, ref, payload)
}

// DiskAttempts is how many attempts a disk job has.
const DiskAttempts = diskAttempts

type recordsOnlyModule struct{ Module }

func (m recordsOnlyModule) Start(_ context.Context, kit *module.Kit) error { return m.start(kit, true) }

// RecordsOnly is the module started so a repository of the platform's Git server is made with no disk: for the tests of the module's
// API, which look at the records and not at the directories.
func RecordsOnly(m Module) module.Module { return recordsOnlyModule{m} }
