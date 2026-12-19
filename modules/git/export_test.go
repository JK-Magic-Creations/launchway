package git

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// DiskQueue is the queue a Hosting that keeps repositories on disk is given, for the tests of the records of the module.
type DiskQueue = diskQueue

// KeepOnDisk gives the Hosting a disk and a queue to make its jobs in, as the module has once the server starts it with a disk.
func (h *Hosting) KeepOnDisk(d Disk, q DiskQueue) { h.disk, h.jobs = d, q }

// GiveUp is what a disk job does on its last attempt, for the tests of what it leaves.
func (h *Hosting) GiveUp(ctx context.Context, u *work.Unit, repo uuid.UUID, wanted string, cause error) error {
	return h.giveUp(ctx, u, repo, wanted, cause)
}

// The two things a disk job wants.
const (
	WantPresent = wantPresent
	WantAbsent  = wantAbsent
)
