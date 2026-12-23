package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// KindMaintain is the kind of the job that packs a repository on disk after pushes to it.
const KindMaintain = "git.maintain"

// maintainAfter is how long after a push the repository is looked at: one look waits for a repository at a time, so a run of pushes
// is packed once.
const maintainAfter = 10 * time.Minute

// maintainJobTime is the time the job may take: a little more than the run of the disk, which bounds itself to half an hour.
const maintainJobTime = 31 * time.Minute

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

// maintainLater queues the look again, for a repository that waits for the server's one place.
func (h *Hosting) maintainLater(ctx context.Context, u *work.Unit, repo uuid.UUID) error {
	_, err := h.jobs.EnqueueFor(ctx, u, KindMaintain, maintainTask{Repository: repo}, jobs.Delay(time.Minute), jobs.DedupKey(KindMaintain+"/"+repo.String()))
	return err
}

// maintain packs the repository on disk. It changes no record, so it records nothing.
func (h *Hosting) maintain(ctx context.Context, ref work.Ref, payload []byte) (jobs.Record, error) {
	return h.maintainFor(ctx, ref.Organization(), payload)
}

// maintainFor is the job for the Organization given.
func (h *Hosting) maintainFor(ctx context.Context, org uuid.UUID, payload []byte) (jobs.Record, error) {
	var t maintainTask
	if err := json.Unmarshal(payload, &t); err != nil || t.Repository == uuid.Nil {
		return nil, fmt.Errorf("git: the maintenance job names no repository: %w", err)
	}
	if h.disk == nil {
		return nil, ErrDiskNotReady
	}
	err := h.disk.Maintain(ctx, org, t.Repository)
	switch {
	case errors.Is(err, gitview.ErrMaintainLater):
		return func(ctx context.Context, u *work.Unit) error { return h.maintainLater(ctx, u, t.Repository) }, nil
	case errors.Is(err, gitview.ErrMaintainNoRoom):
		h.log.LogAttrs(ctx, slog.LevelWarn, "a repository is not repacked: less than twice its size is free on the Git disk",
			slog.String("organization", org.String()), slog.String("repository", t.Repository.String()))
		return nil, nil
	}
	return nil, err
}
