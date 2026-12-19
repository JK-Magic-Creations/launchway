package git

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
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
