package stations

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations/internal/itemdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Lost is an item a claim failed as lost, or a revoked Station's begun item, as the kernel hands it to the module that queued it.
type Lost struct {
	Item    uuid.UUID
	Kind    string
	Subject uuid.UUID
	// Attempt is how many claims the item had, the last of which ended without a finish; Fence is the fence the loss took.
	Attempt int
	Fence   int64
	// Code is the result code the loss took: station_revoked for an item its revoked Station had begun, else empty.
	Code string
	// Until is when the lease the Station was given last ends. A Station that cannot be reached may work on the item until then, and no longer.
	Until time.Time
}

// NotifyLost takes at most batch items of the Organization that a claim failed as lost, of the kinds given, that were not handed on
// before: each is marked handed on in the caller's transaction, so a rolled-back transaction hands on none and a second call finds
// none. It writes no entry: the module that is handed the item records its own. A batch is bounded by MaxClaim, as a claim is.
func (q *Queue) NotifyLost(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kinds []string, batch int) ([]Lost, error) {
	if len(kinds) == 0 || batch <= 0 {
		return nil, nil
	}
	rows, err := itemdb.New(tx).NotifyLost(ctx, itemdb.NotifyLostParams{
		OrgID: scope.Organization().ID(), Topics: kinds, Batch: clamp32(min(batch, q.limits.MaxClaim)), Now: q.clock.Now(),
	})
	if err != nil {
		return nil, err
	}
	out := make([]Lost, 0, len(rows))
	for _, r := range rows {
		out = append(out, Lost{Item: r.ID, Kind: r.Topic, Subject: r.Subject, Attempt: int(r.Attempts), Fence: r.Fence, Code: deref(r.ResultCode), Until: r.DueAt})
	}
	return out, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
