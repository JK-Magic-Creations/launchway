package blob_test

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
)

// The calls of the statements that carry the policy of the objects: lifetimes, use, undo, the check of the digest, content in a scope,
// the erasure row and the platform's holds.

// viaQ turns a method of the queries into the function a call of the table runs.
func viaQ[P, R any](f func(*blobdb.Queries, context.Context, P) (R, error)) func(context.Context, *blobdb.Queries, P) (R, error) {
	return func(ctx context.Context, q *blobdb.Queries, p P) (R, error) { return f(q, ctx, p) }
}

func policyCalls() []call.Call[blobdb.Queries] {
	return append(erasureCalls(), digestCalls()...)
}

func erasureCalls() []call.Call[blobdb.Queries] {
	at := callTime()
	return []call.Call[blobdb.Queries]{
		oneCall("ErasureDue", func(v call.Values) blobdb.ErasureDueParams {
			return blobdb.ErasureDueParams{OrgID: v.OrgID(), Now: &at, FenceMs: 1000}
		}, func(d *[]string, p blobdb.ErasureDueParams) { call.ID(d, p.OrgID) },
			viaQ((*blobdb.Queries).ErasureDue)),
		oneCall("IsSuspended", func(v call.Values) uuid.UUID { return v.OrgID() }, orgOnly,
			viaQ((*blobdb.Queries).IsSuspended)),
		rowsCall("EraseSession", func(v call.Values) blobdb.EraseSessionParams {
			return blobdb.EraseSessionParams{OrgID: v.OrgID(), ID: v.ID()}
		}, func(d *[]string, p blobdb.EraseSessionParams) { call.ID(d, p.OrgID); call.ID(d, p.ID) },
			viaQ((*blobdb.Queries).EraseSession)),
		listCall("NextAsserted", func(v call.Values) blobdb.NextAssertedParams {
			return blobdb.NextAssertedParams{OrgID: v.OrgID(), Batch: 10}
		}, func(d *[]string, p blobdb.NextAssertedParams) { call.ID(d, p.OrgID) },
			viaQ((*blobdb.Queries).NextAsserted),
			func(d *[]string, r blobdb.NextAssertedRow) { call.ID(d, r.ID); call.Text(d, r.KindName) }),
		listCall("NextExpired", func(v call.Values) blobdb.NextExpiredParams {
			return blobdb.NextExpiredParams{OrgID: v.OrgID(), Now: call.Ptr(at), Batch: 10}
		}, func(d *[]string, p blobdb.NextExpiredParams) { call.ID(d, p.OrgID) },
			viaQ((*blobdb.Queries).NextExpired),
			func(d *[]string, r blobdb.NextExpiredRow) { call.ID(d, r.ID); call.Text(d, r.KindName) }),
	}
}

func digestCalls() []call.Call[blobdb.Queries] {
	at := callTime()
	return []call.Call[blobdb.Queries]{
		oneCall("FindByContent", func(v call.Values) blobdb.FindByContentParams {
			return blobdb.FindByContentParams{OrgID: v.OrgID(), ContentScope: v.ID(), Candidates: [][]byte{make([]byte, 33)}}
		}, func(d *[]string, p blobdb.FindByContentParams) { call.ID(d, p.OrgID) },
			viaQ((*blobdb.Queries).FindByContent)),
		listCall("NeighbourKeys", func(v call.Values) blobdb.NeighbourKeysParams {
			return blobdb.NeighbourKeysParams{OrgID: v.OrgID(), KindName: "source", Store: FSStore, ID: v.ID(), Batch: 10}
		}, func(d *[]string, p blobdb.NeighbourKeysParams) { call.ID(d, p.OrgID) },
			viaQ((*blobdb.Queries).NeighbourKeys), func(d *[]string, key string) { call.Text(d, key) }),
		listCall("NextQuarantinedObjects", func(v call.Values) blobdb.NextQuarantinedObjectsParams {
			return blobdb.NextQuarantinedObjectsParams{OrgID: v.OrgID(), Batch: 10}
		}, func(d *[]string, p blobdb.NextQuarantinedObjectsParams) { call.ID(d, p.OrgID) },
			viaQ((*blobdb.Queries).NextQuarantinedObjects), func(d *[]string, id uuid.UUID) { call.ID(d, id) }),
		rowsCall("ReleaseObject", func(v call.Values) blobdb.ReleaseObjectParams {
			return blobdb.ReleaseObjectParams{OrgID: v.OrgID(), ID: v.ID()}
		}, func(d *[]string, p blobdb.ReleaseObjectParams) { call.ID(d, p.OrgID); call.ID(d, p.ID) },
			viaQ((*blobdb.Queries).ReleaseObject)),
		rowsCall("DeferGrowing", func(v call.Values) blobdb.DeferGrowingParams {
			return blobdb.DeferGrowingParams{OrgID: v.OrgID(), ID: v.ID(), Now: &at}
		}, func(d *[]string, p blobdb.DeferGrowingParams) { call.ID(d, p.OrgID); call.ID(d, p.ID) },
			viaQ((*blobdb.Queries).DeferGrowing)),
		rowsCall("ReleaseGrowing", func(v call.Values) blobdb.ReleaseGrowingParams {
			return blobdb.ReleaseGrowingParams{OrgID: v.OrgID(), ID: v.ID()}
		}, func(d *[]string, p blobdb.ReleaseGrowingParams) { call.ID(d, p.OrgID); call.ID(d, p.ID) },
			viaQ((*blobdb.Queries).ReleaseGrowing)),
		rowsCall("VerifyObject", func(v call.Values) blobdb.VerifyObjectParams {
			return blobdb.VerifyObjectParams{OrgID: v.OrgID(), ID: v.ID()}
		}, func(d *[]string, p blobdb.VerifyObjectParams) { call.ID(d, p.OrgID); call.ID(d, p.ID) },
			viaQ((*blobdb.Queries).VerifyObject)),
		rowsCall("QuarantineObject", func(v call.Values) blobdb.QuarantineObjectParams {
			return blobdb.QuarantineObjectParams{OrgID: v.OrgID(), ID: v.ID(), Now: call.Ptr(at)}
		}, func(d *[]string, p blobdb.QuarantineObjectParams) { call.ID(d, p.OrgID); call.ID(d, p.ID) },
			viaQ((*blobdb.Queries).QuarantineObject)),
		rowsCall("RestoreObject", func(v call.Values) blobdb.RestoreObjectParams {
			return blobdb.RestoreObjectParams{OrgID: v.OrgID(), ID: v.ID(), Now: call.Ptr(at)}
		}, func(d *[]string, p blobdb.RestoreObjectParams) { call.ID(d, p.OrgID); call.ID(d, p.ID) },
			viaQ((*blobdb.Queries).RestoreObject)),
		rowsCall("SetExpiry", func(v call.Values) blobdb.SetExpiryParams {
			return blobdb.SetExpiryParams{OrgID: v.OrgID(), ID: v.ID(), ExpiresAt: call.Ptr(at)}
		}, func(d *[]string, p blobdb.SetExpiryParams) { call.ID(d, p.OrgID); call.ID(d, p.ID) },
			viaQ((*blobdb.Queries).SetExpiry)),
		rowsCall("TouchTotalsForSync", func(v call.Values) blobdb.TouchTotalsForSyncParams {
			return blobdb.TouchTotalsForSyncParams{OrgID: v.OrgID(), Now: at}
		}, func(d *[]string, p blobdb.TouchTotalsForSyncParams) { call.ID(d, p.OrgID) },
			viaQ((*blobdb.Queries).TouchTotalsForSync)),
		rowsCall("TouchObjects", func(v call.Values) blobdb.TouchObjectsParams {
			return blobdb.TouchObjectsParams{OrgID: v.OrgID(), Ids: []uuid.UUID{v.ID()}, KindName: "cache", UsedAt: at, ExpiresAt: at.Add(time.Hour)}
		}, func(d *[]string, p blobdb.TouchObjectsParams) { call.ID(d, p.OrgID) },
			viaQ((*blobdb.Queries).TouchObjects)),
	}
}
