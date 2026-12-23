package graph

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// FillPosition is how far a fill of an Organization's edges has come, so that the next batch goes on from there and does not read
// past the rows already filled. The zero value is the front.
type FillPosition struct {
	from, to uuid.UUID
	ended    string
}

// FillFarIDs gives their far ids to a batch of the Organization's edges that have none (written by a build that did not know them),
// at most MaxBatch, from the position after on, and answers how many it filled and where the next batch begins. It changes
// nothing a read says. Call it in a transaction of its own, from the front until it fills none, and again from the front while
// such a pass filled any.
func (g *Graph) FillFarIDs(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, after FillPosition) (int, FillPosition, error) {
	if tx == nil {
		return 0, after, ErrNoTransaction
	}
	if err := tenancy.BoundTo(ctx, tx, scope); err != nil {
		return 0, after, err
	}
	most, err := int32Of(g.set.MaxBatch)
	if err != nil {
		return 0, after, err
	}
	q, org := recordsdb.New(tx), id0(scope)
	p := recordsdb.UnfilledEdgesParams{OrgID: org, Most: most, AfterFrom: after.from, AfterEnded: after.ended, AfterTo: after.to}
	if p.AfterEnded == "" {
		p.AfterEnded = "-infinity"
	}
	rows, err := q.UnfilledEdges(ctx, p)
	if err != nil || len(rows) == 0 {
		return 0, after, err
	}
	filled := recordsdb.FillEdgeFarIDsParams{OrgID: org, Ids: make([]uuid.UUID, len(rows)), OutFarIds: make([]uuid.UUID, len(rows)), InFarIds: make([]uuid.UUID, len(rows))}
	for i, r := range rows {
		filled.Ids[i], filled.OutFarIds[i], filled.InFarIds[i] = r.ID, FarID(r.KindName, r.ToKind), FarID(r.KindName, r.FromKind)
	}
	last := rows[len(rows)-1]
	n, err := q.FillEdgeFarIDs(ctx, filled)
	return int(n), FillPosition{from: last.FromID, ended: last.Ended, to: last.ToID}, err
}
