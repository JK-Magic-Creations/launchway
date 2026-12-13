package api

import (
	"context"
	"fmt"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/apidb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

const (
	// purgeBatch is how many expired keys one run of the job removes from one Organization.
	purgeBatch = 200
	// PurgeKind is the kind of the job that removes the expired idempotency keys of an Organization.
	PurgeKind = "api.idempotency_purge"
	// DefaultPurgeEvery is the period of the job when RegisterJobs is given none.
	DefaultPurgeEvery = 5 * time.Minute
)

// KeySubscriber is the part of the jobs queue the API uses to start the purge schedule of an Organization: *jobs.Queue implements
// it. The schedule starts in the transaction of the first request of the Organization that claims a key, so an Organization
// that never uses a key costs nothing.
type KeySubscriber interface {
	// Subscribe starts the schedule of a kind for the Organization of the scope, in the given transaction; it is idempotent.
	Subscribe(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string) error
}

var _ KeySubscriber = (*jobs.Queue)(nil)

// RegisterJobs registers the background work of the API part: the removal of expired idempotency keys, a job of its own for each
// Organization that has used a key (every, or DefaultPurgeEvery when it is zero). Give the same registry to the queue that
// Config.Jobs names. A request never removes an expired key: a claim takes over its row and a read does not see it, so
// correctness never waits for this job.
func RegisterJobs(reg *jobs.Registry, clk clock.Clock, every time.Duration) error {
	if every <= 0 {
		every = DefaultPurgeEvery
	}
	if err := reg.Register(corePart, PurgeKind, PurgeExpiredKeys(clk), jobs.KindOptions{}); err != nil {
		return fmt.Errorf("api: register the purge of idempotency keys: %w", err)
	}
	if err := reg.EveryOrganization(PurgeKind, every); err != nil {
		return fmt.Errorf("api: schedule the purge of idempotency keys: %w", err)
	}
	return nil
}

// PurgeExpiredKeys is the handler of the purge job: it removes one bounded batch of the Organization's expired keys (expired by
// the clock given), skipping a row another transaction holds, so it never queues behind a request. The rest is removed by the
// runs after it.
func PurgeExpiredKeys(clk clock.Clock) jobs.Handler {
	return func(ctx context.Context, u *work.Unit, _ []byte) error {
		_, err := apidb.New(u.Tx()).PurgeExpiredKeys(ctx, apidb.PurgeExpiredKeysParams{OrgID: u.Organization(), Now: clk.Now(), Batch: purgeBatch})
		if err != nil {
			return fmt.Errorf("remove the expired idempotency keys: %w", err)
		}
		return nil
	}
}
