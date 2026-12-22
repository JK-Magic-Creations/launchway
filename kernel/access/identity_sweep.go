package access

import (
	"context"
	"fmt"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/memberdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

const (
	// SweepTripsKind is the kind of the job that removes the ended trips to an Organization's identity providers.
	SweepTripsKind = "access.identity_trips_sweep"
	// tripKept is how long a trip is kept after it could last have been ended.
	tripKept = time.Hour
)

// SweepTrips is the handler of the job: it removes one bounded batch of the Organization's trips that ended or expired tripKept ago,
// records how many in one entry, and leaves the rest to the runs after it. Its schedule starts with the Organization's first connection. Nothing waits on it for correctness: a
// trip is refused from its expiry on.
func SweepTrips(clk clock.Clock) jobs.Handler {
	return func(ctx context.Context, u *work.Unit, _ []byte) error {
		n, err := memberdb.New(u.Tx()).SweepIdentityCeremonies(ctx, memberdb.SweepIdentityCeremoniesParams{OrgID: u.Organization(), Before: clk.Now().Add(-tripKept), RowLimit: sweepBatch})
		if err != nil {
			return fmt.Errorf("remove the ended trips to identity providers: %w", err)
		}
		if n == 0 {
			return nil
		}
		return u.Record(ctx, entry.Entry{Kind: KindTripsSwept, Target: entry.Ref{Kind: "organization", ID: u.Organization()}, Facts: map[string]any{"trips": n}})
	}
}
