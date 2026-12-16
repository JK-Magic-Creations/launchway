package access

import (
	"fmt"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
)

const (
	// LostKind is the kind of the job that hands the items a claim failed as lost to the module that queued each one.
	LostKind = "access.station-items-lost"
	// SweepItemsKind is the kind of the job that removes the finished items of the queue once their retention has passed.
	SweepItemsKind = "access.station-items-sweep"
	// DefaultItemsEvery is the period of both jobs when RegisterItemJobs is given none.
	DefaultItemsEvery = time.Minute
)

// RegisterItemJobs registers the kernel's two jobs of the queue of station items, each a schedule of its own for every Organization
// that has a Station (every, or DefaultItemsEvery when it is zero): the hand-off of the items a claim failed as lost, and the removal
// of the finished items past their retention. lost maps each kind of item whose module asked to hear of a loss to the kind of the
// job it is handed to (module.Set.LostHandlers); a kind not in it is never handed on.
func RegisterItemJobs(reg *jobs.Registry, q *stations.Queue, enqueue stations.Enqueuer, lost map[string]string, every time.Duration) error {
	if every <= 0 {
		every = DefaultItemsEvery
	}
	if err := reg.Register("access", LostKind, stations.HandOnLost(q, enqueue, lost), jobs.KindOptions{}); err != nil {
		return fmt.Errorf("access: register the hand-off of lost station items: %w", err)
	}
	if err := reg.EveryOrganization(LostKind, every); err != nil {
		return fmt.Errorf("access: schedule the hand-off of lost station items: %w", err)
	}
	if err := reg.Register("access", SweepItemsKind, stations.SweepItems(q), jobs.KindOptions{}); err != nil {
		return fmt.Errorf("access: register the sweep of station items: %w", err)
	}
	if err := reg.EveryOrganization(SweepItemsKind, every); err != nil {
		return fmt.Errorf("access: schedule the sweep of station items: %w", err)
	}
	return nil
}
