package blob_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
)

// growNames are the queries of growing objects.
var growNames = []string{"AbandonGrowing", "AppendSegment", "CommitGrowing", "DeleteGrowing", "DeleteSegments", "EndGrowing", "EraseGrowing", "ExtendReservation",
	"GetGrowing", "GetSegmentAt", "InsertGrowing", "MarkComposed", "NextCommittedGrowing", "NextEndedGrowing", "NextGrowing", "NextIdleGrowing",
	"NextQuarantinedGrowing", "QuarantineGrowing", "RenewLease", "SegmentsFrom", "SetGrowingGeneration", "SetSessionDigest", "TakeLease"}

func orgAndID(d *[]string, org, id uuid.UUID) { call.ID(d, org); call.ID(d, id) }

func eachID(d *[]string, id uuid.UUID) { call.ID(d, id) }

// growCalls are the calls of the queries of growing objects.
func growCalls() []call.Call[blobdb.Queries] {
	return append(growWrites(), growReads()...)
}

func growWrites() []call.Call[blobdb.Queries] {
	at := callTime()
	token := int64(1)
	return []call.Call[blobdb.Queries]{
		oneCall("InsertGrowing", func(v call.Values) blobdb.InsertGrowingParams {
			return blobdb.InsertGrowingParams{OrgID: v.OrgID(), ID: v.ID(), KindName: "log", Store: "fs", SealMode: "hosted", KeyVersion: call.Ptr(int32(1)), PlacementGeneration: 1,
				HolderName: "r", HolderID: v.ID(), LeaseUntil: at, ReservedBytes: 1, Slices: []int16{0}, SliceBytes: []int64{1}, SliceObjects: []int64{1}, Now: at}
		}, func(d *[]string, p blobdb.InsertGrowingParams) { orgAndID(d, p.OrgID, p.ID) },
			func(ctx context.Context, q *blobdb.Queries, p blobdb.InsertGrowingParams) (struct{}, error) {
				return struct{}{}, q.InsertGrowing(ctx, p)
			}),
		rowsCall("AppendSegment", func(v call.Values) blobdb.AppendSegmentParams {
			return blobdb.AppendSegmentParams{OrgID: v.OrgID(), ObjectID: v.ID(), ID: v.ID(), Token: token, PlainBytes: 1, StoredBytes: 1, Checksum: make([]byte, 32),
				ContentDigestSealed: crypttest.Envelope(), Now: at, LeaseUntil: at, MaxSegments: 10, MaxSize: 10}
		}, func(d *[]string, p blobdb.AppendSegmentParams) { orgAndID(d, p.OrgID, p.ObjectID) },
			viaQ((*blobdb.Queries).AppendSegment)),
		rowsCall("AbandonGrowing", func(v call.Values) blobdb.AbandonGrowingParams {
			return blobdb.AbandonGrowingParams{OrgID: v.OrgID(), ID: v.ID(), Token: &token, IdleBefore: at}
		}, func(d *[]string, p blobdb.AbandonGrowingParams) { orgAndID(d, p.OrgID, p.ID) },
			viaQ((*blobdb.Queries).AbandonGrowing)),
		rowsCall("CommitGrowing", func(v call.Values) blobdb.CommitGrowingParams {
			return blobdb.CommitGrowingParams{OrgID: v.OrgID(), ID: v.ID(), Token: token, Now: &at, ContentCheck: "none"}
		}, func(d *[]string, p blobdb.CommitGrowingParams) { orgAndID(d, p.OrgID, p.ID) },
			viaQ((*blobdb.Queries).CommitGrowing)),
		rowsCall("DeleteGrowing", func(v call.Values) blobdb.DeleteGrowingParams {
			return blobdb.DeleteGrowingParams{OrgID: v.OrgID(), ID: v.ID()}
		}, func(d *[]string, p blobdb.DeleteGrowingParams) { orgAndID(d, p.OrgID, p.ID) },
			viaQ((*blobdb.Queries).DeleteGrowing)),
		rowsCall("DeleteSegments", func(v call.Values) blobdb.DeleteSegmentsParams {
			return blobdb.DeleteSegmentsParams{OrgID: v.OrgID(), Ids: []uuid.UUID{v.ID()}}
		}, func(d *[]string, p blobdb.DeleteSegmentsParams) { call.ID(d, p.OrgID) },
			viaQ((*blobdb.Queries).DeleteSegments)),
		rowsCall("EndGrowing", func(v call.Values) blobdb.EndGrowingParams {
			return blobdb.EndGrowingParams{OrgID: v.OrgID(), ID: v.ID(), Now: &at, HolderName: "r", HolderID: v.ID()}
		}, func(d *[]string, p blobdb.EndGrowingParams) { orgAndID(d, p.OrgID, p.ID) },
			viaQ((*blobdb.Queries).EndGrowing)),
		rowsCall("EraseGrowing", func(v call.Values) blobdb.EraseGrowingParams {
			return blobdb.EraseGrowingParams{OrgID: v.OrgID(), ID: v.ID()}
		}, func(d *[]string, p blobdb.EraseGrowingParams) { orgAndID(d, p.OrgID, p.ID) },
			viaQ((*blobdb.Queries).EraseGrowing)),
		rowsCall("ExtendReservation", func(v call.Values) blobdb.ExtendReservationParams {
			return blobdb.ExtendReservationParams{OrgID: v.OrgID(), ID: v.ID(), Token: token, Bytes: 1, Slices: []int16{0}, SliceBytes: []int64{1}, SliceObjects: []int64{0}}
		}, func(d *[]string, p blobdb.ExtendReservationParams) { orgAndID(d, p.OrgID, p.ID) },
			viaQ((*blobdb.Queries).ExtendReservation)),
		rowsCall("MarkComposed", func(v call.Values) blobdb.MarkComposedParams {
			return blobdb.MarkComposedParams{OrgID: v.OrgID(), ID: v.ID(), Now: &at}
		}, func(d *[]string, p blobdb.MarkComposedParams) { orgAndID(d, p.OrgID, p.ID) },
			viaQ((*blobdb.Queries).MarkComposed)),
		rowsCall("SetGrowingGeneration", func(v call.Values) blobdb.SetGrowingGenerationParams {
			return blobdb.SetGrowingGenerationParams{OrgID: v.OrgID(), ID: v.ID(), Generation: 2, Was: 1}
		}, func(d *[]string, p blobdb.SetGrowingGenerationParams) { orgAndID(d, p.OrgID, p.ID) },
			viaQ((*blobdb.Queries).SetGrowingGeneration)),
		rowsCall("SetSessionDigest", func(v call.Values) blobdb.SetSessionDigestParams {
			return blobdb.SetSessionDigestParams{OrgID: v.OrgID(), ID: v.ID(), ContentDigestSealed: crypttest.Envelope(), ContentCheck: "verified"}
		}, func(d *[]string, p blobdb.SetSessionDigestParams) { orgAndID(d, p.OrgID, p.ID) },
			viaQ((*blobdb.Queries).SetSessionDigest)),
		listCall("RenewLease", func(v call.Values) blobdb.RenewLeaseParams {
			return blobdb.RenewLeaseParams{OrgID: v.OrgID(), ID: v.ID(), Token: token, LeaseUntil: at}
		}, func(d *[]string, p blobdb.RenewLeaseParams) { orgAndID(d, p.OrgID, p.ID) },
			viaQ((*blobdb.Queries).RenewLease), func(*[]string, int64) {}),
		rowsCall("QuarantineGrowing", func(v call.Values) blobdb.QuarantineGrowingParams {
			return blobdb.QuarantineGrowingParams{OrgID: v.OrgID(), ID: v.ID(), Now: &at}
		}, func(d *[]string, p blobdb.QuarantineGrowingParams) { orgAndID(d, p.OrgID, p.ID) },
			viaQ((*blobdb.Queries).QuarantineGrowing)),
		oneCall("TakeLease", func(v call.Values) blobdb.TakeLeaseParams {
			return blobdb.TakeLeaseParams{OrgID: v.OrgID(), ID: v.ID(), LeaseUntil: at, Now: at}
		}, func(d *[]string, p blobdb.TakeLeaseParams) { orgAndID(d, p.OrgID, p.ID) },
			viaQ((*blobdb.Queries).TakeLease)),
	}
}

func growReads() []call.Call[blobdb.Queries] {
	at := callTime()
	return []call.Call[blobdb.Queries]{
		oneCall("GetGrowing", func(v call.Values) blobdb.GetGrowingParams {
			return blobdb.GetGrowingParams{OrgID: v.OrgID(), ID: v.ID()}
		}, func(d *[]string, p blobdb.GetGrowingParams) { orgAndID(d, p.OrgID, p.ID) },
			viaQ((*blobdb.Queries).GetGrowing)),
		oneCall("GetSegmentAt", func(v call.Values) blobdb.GetSegmentAtParams {
			return blobdb.GetSegmentAtParams{OrgID: v.OrgID(), ObjectID: v.ID()}
		}, func(d *[]string, p blobdb.GetSegmentAtParams) { orgAndID(d, p.OrgID, p.ObjectID) },
			viaQ((*blobdb.Queries).GetSegmentAt)),
		listCall("SegmentsFrom", func(v call.Values) blobdb.SegmentsFromParams {
			return blobdb.SegmentsFromParams{OrgID: v.OrgID(), ObjectID: v.ID(), UntilOffset: 1 << 40, Batch: 10}
		}, func(d *[]string, p blobdb.SegmentsFromParams) { orgAndID(d, p.OrgID, p.ObjectID) },
			viaQ((*blobdb.Queries).SegmentsFrom), func(d *[]string, r blobdb.SegmentsFromRow) { call.ID(d, r.ID) }),
		listCall("NextCommittedGrowing", func(v call.Values) blobdb.NextCommittedGrowingParams {
			return blobdb.NextCommittedGrowingParams{OrgID: v.OrgID(), Before: &at, Batch: 10}
		}, func(d *[]string, p blobdb.NextCommittedGrowingParams) { call.ID(d, p.OrgID) },
			viaQ((*blobdb.Queries).NextCommittedGrowing), eachID),
		listCall("NextEndedGrowing", func(v call.Values) blobdb.NextEndedGrowingParams {
			return blobdb.NextEndedGrowingParams{OrgID: v.OrgID(), Before: &at, Batch: 10}
		}, func(d *[]string, p blobdb.NextEndedGrowingParams) { call.ID(d, p.OrgID) },
			viaQ((*blobdb.Queries).NextEndedGrowing), eachID),
		listCall("NextGrowing", func(v call.Values) blobdb.NextGrowingParams {
			return blobdb.NextGrowingParams{OrgID: v.OrgID(), Batch: 10}
		}, func(d *[]string, p blobdb.NextGrowingParams) { call.ID(d, p.OrgID) },
			viaQ((*blobdb.Queries).NextGrowing), eachID),
		listCall("NextIdleGrowing", func(v call.Values) blobdb.NextIdleGrowingParams {
			return blobdb.NextIdleGrowingParams{OrgID: v.OrgID(), IdleBefore: at, Batch: 10}
		}, func(d *[]string, p blobdb.NextIdleGrowingParams) { call.ID(d, p.OrgID) },
			viaQ((*blobdb.Queries).NextIdleGrowing), eachID),
		listCall("NextQuarantinedGrowing", func(v call.Values) blobdb.NextQuarantinedGrowingParams {
			return blobdb.NextQuarantinedGrowingParams{OrgID: v.OrgID(), Batch: 10}
		}, func(d *[]string, p blobdb.NextQuarantinedGrowingParams) { call.ID(d, p.OrgID) },
			viaQ((*blobdb.Queries).NextQuarantinedGrowing), func(d *[]string, r blobdb.NextQuarantinedGrowingRow) { call.ID(d, r.ID) }),
	}
}
