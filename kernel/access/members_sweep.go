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
	// FormerNameKept is how long the name of a member who left is kept, so that the audit trail can say who an id was.
	FormerNameKept = 365 * 24 * time.Hour
	// SweepMembersKind is the kind of the job that removes what is left of invitations that ran out and of members who left.
	SweepMembersKind = "access.members_sweep"
	// KindMembersSwept records a run of the job that removed something.
	KindMembersSwept entry.Kind = "access.members.swept"
)

// SweepMembers is the handler of the job: it removes one bounded batch of the Organization's invitations that ran out invitationKept ago
// and one of the names of members who left FormerNameKept ago, and leaves the rest to the runs after it. Its schedule starts with the
// Organization's first invitation or removal. An invitation is refused from its expiry on, whether it was swept or not.
func SweepMembers(clk clock.Clock) jobs.Handler {
	return func(ctx context.Context, u *work.Unit, _ []byte) error {
		q, org, now := memberdb.New(u.Tx()), u.Organization(), clk.Now()
		ended, err := q.SweepMemberInvitations(ctx, memberdb.SweepMemberInvitationsParams{OrgID: org, Before: now.Add(-invitationKept), RowLimit: sweepBatch})
		if err != nil {
			return fmt.Errorf("remove the invitations that ran out: %w", err)
		}
		names, err := q.SweepFormerNames(ctx, memberdb.SweepFormerNamesParams{OrgID: org, Before: now.Add(-FormerNameKept), RowLimit: sweepBatch})
		if err != nil {
			return fmt.Errorf("remove the names of former members: %w", err)
		}
		if ended+names == 0 {
			return nil
		}
		return u.Record(ctx, entry.Entry{Kind: KindMembersSwept, Target: entry.Ref{Kind: "organization", ID: org}, Facts: map[string]any{"invitations": ended, "names": names}})
	}
}
