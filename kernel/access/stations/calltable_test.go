package stations_test

// The call table of the wall suite for the queue of station items, kept by hand in a test file as tools/walltable writes it for a module's
// queries: the queries are in a package internal to this part, so a generated table package would sit beside them in code that
// ships. TestTheCallTableNamesEveryQuery fails when a query is added and not to the table.

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations/internal/itemdb"
)

// itemCalls is every query of github.com/jk-magic-creations/launchway-kernel/kernel/access/stations/internal/itemdb.
func itemCalls() call.Table[itemdb.Queries] {
	return call.Table[itemdb.Queries]{
		Names: []string{"BeginItem", "CancelItem", "ClaimItems", "DeleteObjectsOfItems", "EnqueueItem", "FinishItem", "GetHolds", "GetItem", "GetItemRead", "GetObject", "InsertObject", "LastFenceWritten", "ListObjectsOfFence", "ListObjectsOfItem", "NotifyLost", "ReleaseItem", "ReleaseStationItems", "RenewLease", "StopItem", "SweepFinished", "TouchSeen"},
		Calls: []call.Call[itemdb.Queries]{
			{Name: "BeginItem", Run: runBeginItem},
			{Name: "CancelItem", Run: runCancelItem},
			{Name: "ClaimItems", Run: runClaimItems},
			{Name: "DeleteObjectsOfItems", Run: runDeleteObjectsOfItems},
			{Name: "EnqueueItem", Run: runEnqueueItem},
			{Name: "FinishItem", Run: runFinishItem},
			{Name: "GetHolds", Run: runGetHolds},
			{Name: "GetItem", Run: runGetItem},
			{Name: "GetObject", Run: runGetObject},
			{Name: "InsertObject", Run: runInsertObject},
			{Name: "ListObjectsOfFence", Run: runListObjectsOfFence},
			{Name: "LastFenceWritten", Run: runLastFenceWritten},
			{Name: "ListObjectsOfItem", Run: runListObjectsOfItem},
			{Name: "GetItemRead", Run: runGetItemRead},
			{Name: "NotifyLost", Run: runNotifyLost},
			{Name: "ReleaseItem", Run: runReleaseItem},
			{Name: "ReleaseStationItems", Run: runReleaseStationItems},
			{Name: "RenewLease", Run: runRenewLease},
			{Name: "StopItem", Run: runStopItem},
			{Name: "SweepFinished", Run: runSweepFinished},
			{Name: "TouchSeen", Run: runTouchSeen},
		},
	}
}

func runBeginItem(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeitemdbBeginItemParams(v)
	call.Tune(tune, "BeginItem", &a1)
	collectitemdbBeginItemParams(&out.Given, a1)
	r0, err := qr.BeginItem(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runGetHolds(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := itemdb.GetHoldsParams{OrgID: v.OrgID(), Ids: v.IDs(), Topics: v.Texts()}
	call.Tune(tune, "GetHolds", &a1)
	call.ID(&out.Given, a1.OrgID)
	for _, id := range a1.Ids {
		call.ID(&out.Given, id)
	}
	r0, err := qr.GetHolds(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, row itemdb.GetHoldsRow) { call.ID(dst, row.ID) })
	return out
}

func runStopItem(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := itemdb.StopItemParams{OrgID: v.OrgID(), ID: v.ID()}
	call.Tune(tune, "StopItem", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.StopItem(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runCancelItem(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeitemdbCancelItemParams(v)
	call.Tune(tune, "CancelItem", &a1)
	collectitemdbCancelItemParams(&out.Given, a1)
	r0, err := qr.CancelItem(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runClaimItems(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeitemdbClaimItemsParams(v)
	call.Tune(tune, "ClaimItems", &a1)
	collectitemdbClaimItemsParams(&out.Given, a1)
	r0, err := qr.ClaimItems(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectitemdbClaimItemsRow)
	return out
}

func runEnqueueItem(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeitemdbEnqueueItemParams(v)
	call.Tune(tune, "EnqueueItem", &a1)
	collectitemdbEnqueueItemParams(&out.Given, a1)
	out.Err = qr.EnqueueItem(ctx, a1)
	return out
}

func runFinishItem(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeitemdbFinishItemParams(v)
	call.Tune(tune, "FinishItem", &a1)
	collectitemdbFinishItemParams(&out.Given, a1)
	r0, err := qr.FinishItem(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runGetItemRead(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeitemdbGetItemReadParams(v)
	call.Tune(tune, "GetItemRead", &a1)
	collectitemdbGetItemReadParams(&out.Given, a1)
	r0, err := qr.GetItemRead(ctx, a1)
	out.Err = err
	collectitemdbGetItemReadRow(&out.Returned, r0)
	return out
}
func makeitemdbGetItemReadParams(v call.Values) itemdb.GetItemReadParams {
	var out itemdb.GetItemReadParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}
func collectitemdbGetItemReadParams(dst *[]string, v itemdb.GetItemReadParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}
func collectitemdbGetItemReadRow(dst *[]string, v itemdb.GetItemReadRow) {
	call.Text(dst, v.Topic)
	call.Text(dst, v.State)
	call.IDPtr(dst, v.StationID)
}

func runGetItem(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeitemdbGetItemParams(v)
	call.Tune(tune, "GetItem", &a1)
	collectitemdbGetItemParams(&out.Given, a1)
	r0, err := qr.GetItem(ctx, a1)
	out.Err = err
	collectitemdbGetItemRow(&out.Returned, r0)
	return out
}

func runNotifyLost(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeitemdbNotifyLostParams(v)
	call.Tune(tune, "NotifyLost", &a1)
	collectitemdbNotifyLostParams(&out.Given, a1)
	r0, err := qr.NotifyLost(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectitemdbNotifyLostRow)
	return out
}

func runReleaseItem(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeitemdbReleaseItemParams(v)
	call.Tune(tune, "ReleaseItem", &a1)
	collectitemdbReleaseItemParams(&out.Given, a1)
	r0, err := qr.ReleaseItem(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runReleaseStationItems(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeitemdbReleaseStationItemsParams(v)
	call.Tune(tune, "ReleaseStationItems", &a1)
	collectitemdbReleaseStationItemsParams(&out.Given, a1)
	r0, err := qr.ReleaseStationItems(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, v string) { call.Text(dst, v) })
	return out
}

func runRenewLease(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeitemdbRenewLeaseParams(v)
	call.Tune(tune, "RenewLease", &a1)
	collectitemdbRenewLeaseParams(&out.Given, a1)
	_, err := qr.RenewLease(ctx, a1) // a time holds nothing of another Organization
	out.Err = err
	return out
}

func runSweepFinished(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	// The time is the one field the suite cannot make; the test's Tune gives it, and the Organization is made here.
	a1 := itemdb.SweepFinishedParams{OrgID: v.OrgID()}
	call.Tune(tune, "SweepFinished", &a1)
	collectitemdbSweepFinishedParams(&out.Given, a1)
	r0, err := qr.SweepFinished(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = int64(len(r0)), true
	return out
}

func runTouchSeen(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeitemdbTouchSeenParams(v)
	call.Tune(tune, "TouchSeen", &a1)
	collectitemdbTouchSeenParams(&out.Given, a1)
	out.Err = qr.TouchSeen(ctx, a1)
	return out
}

func makeitemdbClaimItemsParams(v call.Values) itemdb.ClaimItemsParams {
	var out itemdb.ClaimItemsParams
	out.StationID = v.ID()
	out.OrgID = v.OrgID()
	out.Want = int32(100)
	return out
}

func collectitemdbClaimItemsParams(dst *[]string, v itemdb.ClaimItemsParams) {
	call.ID(dst, v.StationID)
	call.ID(dst, v.OrgID)
}

func collectitemdbClaimItemsRow(dst *[]string, v itemdb.ClaimItemsRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.Topic)
	call.ID(dst, v.Subject)
	call.Text(dst, v.State)
}

func makeitemdbEnqueueItemParams(v call.Values) itemdb.EnqueueItemParams {
	var out itemdb.EnqueueItemParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.PoolID = v.ID()
	out.Topic = v.Text()
	out.Subject = v.ID()
	out.Labels = v.Texts()
	out.MaxAttempts = int32(100)
	return out
}

func collectitemdbEnqueueItemParams(dst *[]string, v itemdb.EnqueueItemParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.ID(dst, v.PoolID)
	call.Text(dst, v.Topic)
	call.ID(dst, v.Subject)
	call.Texts(dst, v.Labels)
}

func makeitemdbCancelItemParams(v call.Values) itemdb.CancelItemParams {
	var out itemdb.CancelItemParams
	out.ResultCode = call.Ptr(v.Text())
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectitemdbCancelItemParams(dst *[]string, v itemdb.CancelItemParams) {
	call.TextPtr(dst, v.ResultCode)
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makeitemdbFinishItemParams(v call.Values) itemdb.FinishItemParams {
	var out itemdb.FinishItemParams
	out.Outcome = v.Text()
	out.ResultCode = call.Ptr(v.Text())
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.Fence = int64(100)
	out.StationID = call.Ptr(v.ID())
	return out
}

func collectitemdbFinishItemParams(dst *[]string, v itemdb.FinishItemParams) {
	call.Text(dst, v.Outcome)
	call.TextPtr(dst, v.ResultCode)
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.IDPtr(dst, v.StationID)
}

func makeitemdbNotifyLostParams(v call.Values) itemdb.NotifyLostParams {
	var out itemdb.NotifyLostParams
	out.OrgID = v.OrgID()
	out.Topics = v.Texts()
	out.Batch = int32(100)
	out.Now = wallStart
	return out
}

func collectitemdbNotifyLostParams(dst *[]string, v itemdb.NotifyLostParams) {
	call.ID(dst, v.OrgID)
	call.Texts(dst, v.Topics)
}

func collectitemdbNotifyLostRow(dst *[]string, v itemdb.NotifyLostRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.Topic)
	call.ID(dst, v.Subject)
}

func makeitemdbGetItemParams(v call.Values) itemdb.GetItemParams {
	var out itemdb.GetItemParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectitemdbGetItemParams(dst *[]string, v itemdb.GetItemParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectitemdbGetItemRow(dst *[]string, v itemdb.GetItemRow) {
	call.ID(dst, v.ID)
	call.ID(dst, v.PoolID)
	call.Text(dst, v.Topic)
	call.ID(dst, v.Subject)
	call.Text(dst, v.State)
	call.IDPtr(dst, v.StationID)
	call.TextPtr(dst, v.Outcome)
	call.TextPtr(dst, v.ResultCode)
}

func makeitemdbBeginItemParams(v call.Values) itemdb.BeginItemParams {
	var out itemdb.BeginItemParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.Fence = int64(100)
	out.StationID = call.Ptr(v.ID())
	return out
}

func collectitemdbBeginItemParams(dst *[]string, v itemdb.BeginItemParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.IDPtr(dst, v.StationID)
}

func makeitemdbReleaseItemParams(v call.Values) itemdb.ReleaseItemParams {
	var out itemdb.ReleaseItemParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.Fence = int64(100)
	out.StationID = call.Ptr(v.ID())
	return out
}

func collectitemdbReleaseItemParams(dst *[]string, v itemdb.ReleaseItemParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.IDPtr(dst, v.StationID)
}

func makeitemdbReleaseStationItemsParams(v call.Values) itemdb.ReleaseStationItemsParams {
	var out itemdb.ReleaseStationItemsParams
	out.OrgID = v.OrgID()
	out.StationID = call.Ptr(v.ID())
	return out
}

func collectitemdbReleaseStationItemsParams(dst *[]string, v itemdb.ReleaseStationItemsParams) {
	call.ID(dst, v.OrgID)
	call.IDPtr(dst, v.StationID)
}

func makeitemdbRenewLeaseParams(v call.Values) itemdb.RenewLeaseParams {
	var out itemdb.RenewLeaseParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.Fence = int64(100)
	out.StationID = call.Ptr(v.ID())
	return out
}

func collectitemdbRenewLeaseParams(dst *[]string, v itemdb.RenewLeaseParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.IDPtr(dst, v.StationID)
}

func collectitemdbSweepFinishedParams(dst *[]string, v itemdb.SweepFinishedParams) {
	call.ID(dst, v.OrgID)
}

func makeitemdbTouchSeenParams(v call.Values) itemdb.TouchSeenParams {
	var out itemdb.TouchSeenParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectitemdbTouchSeenParams(dst *[]string, v itemdb.TouchSeenParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func runDeleteObjectsOfItems(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := itemdb.DeleteObjectsOfItemsParams{OrgID: v.OrgID(), ItemIds: []uuid.UUID{uuid.New()}}
	call.Tune(tune, "DeleteObjectsOfItems", &a1)
	call.ID(&out.Given, a1.OrgID)
	r0, err := qr.DeleteObjectsOfItems(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runGetObject(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := itemdb.GetObjectParams{OrgID: v.OrgID(), ItemID: v.ID(), Name: v.Text(), Fence: int64(100)}
	call.Tune(tune, "GetObject", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ItemID)
	call.Text(&out.Given, a1.Name)
	r0, err := qr.GetObject(ctx, a1)
	out.Err = err
	call.ID(&out.Returned, r0.ID)
	return out
}

func runInsertObject(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := itemdb.InsertObjectParams{OrgID: v.OrgID(), ID: v.ID(), ItemID: v.ID(), Name: v.Text(), Fence: int64(100), LeaseToken: int64(1), Now: wallStart}
	call.Tune(tune, "InsertObject", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	call.ID(&out.Given, a1.ItemID)
	call.Text(&out.Given, a1.Name)
	r0, err := qr.InsertObject(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runListObjectsOfFence(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := itemdb.ListObjectsOfFenceParams{OrgID: v.OrgID(), ItemID: v.ID(), Fence: int64(100), RowLimit: int32(100)}
	call.Tune(tune, "ListObjectsOfFence", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ItemID)
	r0, err := qr.ListObjectsOfFence(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, row itemdb.ListObjectsOfFenceRow) {
		call.Text(dst, row.Name)
		call.ID(dst, row.ID)
	})
	return out
}

func runLastFenceWritten(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := itemdb.LastFenceWrittenParams{OrgID: v.OrgID(), ItemID: v.ID()}
	call.Tune(tune, "LastFenceWritten", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ItemID)
	_, out.Err = qr.LastFenceWritten(ctx, a1)
	return out
}

func runListObjectsOfItem(ctx context.Context, qr *itemdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := itemdb.ListObjectsOfItemParams{OrgID: v.OrgID(), ItemID: v.ID(), RowLimit: int32(100)}
	call.Tune(tune, "ListObjectsOfItem", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ItemID)
	r0, err := qr.ListObjectsOfItem(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, row itemdb.ListObjectsOfItemRow) {
		call.Text(dst, row.Name)
		call.ID(dst, row.ID)
	})
	return out
}
