package git

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// KindMaintain is the kind of the job that packs a repository on disk after pushes to it.
const KindMaintain = "git.maintain"

// maintainAfter is how long after a push the repository is looked at: one look waits for a repository at a time, so a run of pushes
// is packed once.
const maintainAfter = 10 * time.Minute

type maintainTask struct {
	Repository uuid.UUID `json:"repository"`
}

// wantMaintain queues the look at a repository that was pushed to, in the unit that records the push.
func (h *Hosting) wantMaintain(ctx context.Context, u *work.Unit, repo uuid.UUID) error {
	if h.disk == nil || h.jobs == nil {
		return nil
	}
	_, err := h.jobs.EnqueueFor(ctx, u, KindMaintain, maintainTask{Repository: repo}, jobs.Delay(maintainAfter), jobs.DedupKey(KindMaintain+"/"+repo.String()))
	return err
}

// maintain packs the repository on disk. It changes no record, so it records nothing.
func (h *Hosting) maintain(ctx context.Context, ref work.Ref, payload []byte) (jobs.Record, error) {
	var t maintainTask
	if err := json.Unmarshal(payload, &t); err != nil || t.Repository == uuid.Nil {
		return nil, fmt.Errorf("git: the maintenance job names no repository: %w", err)
	}
	if h.disk == nil {
		return nil, ErrDiskNotReady
	}
	return nil, h.disk.Maintain(ctx, ref.Organization(), t.Repository)
}
