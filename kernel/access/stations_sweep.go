package access

import (
	"context"
	"fmt"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/stationdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

const (
	// SweepKind is the kind of the job that removes the expired claims an Organization's Stations left in the database.
	SweepKind = "access.station_claims_sweep"
	// DefaultSweepEvery is the period of the job when RegisterJobs is given none.
	DefaultSweepEvery = time.Minute
	// sweepBatch is how many claims one run removes from one Organization.
	sweepBatch = 1000
)

// SweepSubscriber is the part of the job queue the Stations use to start the sweep of an Organization: *jobs.Queue implements it.
// The schedule starts in the transaction in which the Organization's first Station joins, so an Organization with no Station costs
// nothing; it is idempotent.
type SweepSubscriber interface {
	Subscribe(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string) error
}

var _ SweepSubscriber = (*jobs.Queue)(nil)

// RegisterJobs registers the background work of the identity part: the sweep of the trips to identity providers (SweepTrips) and the removal of the expired claims a server remembers, a
// job of its own for each Organization that has a Station (every, or DefaultSweepEvery when it is zero). A claim also removes what
// its own Station's earlier claims left, so the job only finds what Stations that went away left, and correctness never waits for it.
func RegisterJobs(reg *jobs.Registry, clk clock.Clock, every time.Duration) error {
	if every <= 0 {
		every = DefaultSweepEvery
	}
	if err := reg.Register("access", SweepKind, SweepClaims(clk), jobs.KindOptions{}); err != nil {
		return fmt.Errorf("access: register the sweep of the claims of Stations: %w", err)
	}
	if err := reg.EveryOrganization(SweepKind, every); err != nil {
		return fmt.Errorf("access: schedule the sweep of the claims of Stations: %w", err)
	}
	if err := reg.Register("access", SweepTripsKind, SweepTrips(clk), jobs.KindOptions{}); err != nil {
		return fmt.Errorf("access: register the sweep of the trips to identity providers: %w", err)
	}
	if err := reg.EveryOrganization(SweepTripsKind, every); err != nil {
		return fmt.Errorf("access: schedule the sweep of the trips to identity providers: %w", err)
	}
	if err := reg.Register("access", SweepMembersKind, SweepMembers(clk), jobs.KindOptions{}); err != nil {
		return fmt.Errorf("access: register the sweep of the invitations of members: %w", err)
	}
	if err := reg.EveryOrganization(SweepMembersKind, every); err != nil {
		return fmt.Errorf("access: schedule the sweep of the invitations of members: %w", err)
	}
	return nil
}

// SweepClaims is the handler of the sweep job: it removes one bounded batch of the Organization's claims that could no longer be
// accepted, skipping a row another transaction holds, so it never queues behind a claim. The runs after it remove the rest.
func SweepClaims(clk clock.Clock) jobs.Handler {
	return func(ctx context.Context, u *work.Unit, _ []byte) error {
		if _, err := stationdb.New(u.Tx()).PurgeClaimAssertions(ctx, stationdb.PurgeClaimAssertionsParams{OrgID: u.Organization(), Now: clk.Now(), Batch: sweepBatch}); err != nil {
			return fmt.Errorf("remove the expired claims of Stations: %w", err)
		}
		return nil
	}
}
