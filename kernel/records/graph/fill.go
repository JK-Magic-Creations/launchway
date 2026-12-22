package graph

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// FillFarIDs gives their far ids to a batch of the Organization's edges that have none (written by a build that did not know them),
// at most MaxBatch, and answers how many it filled: fewer than MaxBatch means none are left. It changes nothing a read says. Call
// it in a transaction of its own until it answers fewer.
func (g *Graph) FillFarIDs(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (int, error) {
	if tx == nil {
		return 0, ErrNoTransaction
	}
	if err := tenancy.BoundTo(ctx, tx, scope); err != nil {
		return 0, err
	}
	most, err := int32Of(g.set.MaxBatch)
	if err != nil {
		return 0, err
	}
	q, org := recordsdb.New(tx), id0(scope)
	rows, err := q.UnfilledEdges(ctx, recordsdb.UnfilledEdgesParams{OrgID: org, Most: most})
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	p := recordsdb.FillEdgeFarIDsParams{OrgID: org, Ids: make([]uuid.UUID, len(rows)), OutFarIds: make([]uuid.UUID, len(rows)), InFarIds: make([]uuid.UUID, len(rows))}
	for i, r := range rows {
		p.Ids[i], p.OutFarIds[i], p.InFarIds[i] = r.ID, FarID(r.KindName, r.ToKind), FarID(r.KindName, r.FromKind)
	}
	n, err := q.FillEdgeFarIDs(ctx, p)
	return int(n), err
}
