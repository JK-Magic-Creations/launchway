// The call table of the wall suite for the queries of the blob part: tools/walltable writes such a table next to a queries
// package, and the same text is kept here, in a test file, because a kernel package may not import the test helpers from code that
// ships. TestTheCallTableNamesEveryQuery fails when a query is added to the package and not to the table. The queries whose
// arguments hold a time, a list or a pointer are made by hand below (the tool leaves them to a Tune function).

package blob_test

import (
	"context"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
)

// blobCalls is every query of the blob part's generated package.
func blobCalls() call.Table[blobdb.Queries] {
	return call.Table[blobdb.Queries]{
		Names: append([]string{"AnyActiveHold", "NamedKeys", "ClaimPart", "LockOpenUploads", "CountOpenGrowing", "EraseObject", "HasCacheDependents", "MarkErasing", "NextObjects", "NextSessions", "NextTombstones", "AddToSliceNumbered", "ReserveOneSlice", "SetContentDigest", "SetPartETag", "StoreHoldsOpenSessions", "ApplyTotals", "ClaimRemoval", "ClaimSession", "CommitSession", "CountActiveHolds", "AddToSlice", "DebitSlices", "DeleteHoldsOfObject", "DeleteObject", "DeleteRef", "DeleteRefsOfObject", "DeleteSession", "DeleteSessionParts", "FinishSession", "GetObject", "GetPart", "GetPlacement", "GetSession", "HasRef", "InsertCandidate", "InsertChange", "InsertHold", "InsertObject", "InsertPlacement", "InsertPlacementIfNone", "InsertRef", "InsertSession", "InsertSlice", "InsertTotals", "ListObjects", "ListParts", "ListPlacements", "LockObject", "LockObjectShared", "PendingChanges", "QuotaIsSet", "QuotaState", "ReleaseHold", "ReserveQuota", "SetUploadHandle", "StoreHoldsLiveObjects", "TakeCandidates", "TakeChanges", "TombstoneObject", "UpdatePlacement", "ErasureDue", "IsSuspended", "EraseSession", "NextAsserted", "NextExpired", "FindByContent", "VerifyObject", "QuarantineObject", "RestoreObject", "SetExpiry", "TouchObjects", "TouchTotalsForSync", "NeighbourKeys", "NextQuarantinedObjects", "ReleaseObject", "ReleaseGrowing", "DeferGrowing"}, growNames...),
		Calls: append(moreCalls(), []call.Call[blobdb.Queries]{
			{Name: "ApplyTotals", Run: runApplyTotals},
			{Name: "ClaimRemoval", Run: runClaimRemoval},
			{Name: "ClaimSession", Run: runClaimSession},
			{Name: "CommitSession", Run: runCommitSession},
			{Name: "CountActiveHolds", Run: runCountActiveHolds},
			{Name: "CountOpenGrowing", Run: runCountOpenGrowing},
			{Name: "AddToSlice", Run: runAddToSlice},
			{Name: "DebitSlices", Run: runDebitSlices},
			{Name: "DeleteHoldsOfObject", Run: runDeleteHoldsOfObject},
			{Name: "DeleteObject", Run: runDeleteObject},
			{Name: "DeleteRef", Run: runDeleteRef},
			{Name: "DeleteRefsOfObject", Run: runDeleteRefsOfObject},
			{Name: "DeleteSession", Run: runDeleteSession},
			{Name: "DeleteSessionParts", Run: runDeleteSessionParts},
			{Name: "FinishSession", Run: runFinishSession},
			{Name: "GetObject", Run: runGetObject},
			{Name: "GetPart", Run: runGetPart},
			{Name: "GetPlacement", Run: runGetPlacement},
			{Name: "GetSession", Run: runGetSession},
			{Name: "HasRef", Run: runHasRef},
			{Name: "InsertCandidate", Run: runInsertCandidate},
			{Name: "InsertChange", Run: runInsertChange},
			{Name: "InsertHold", Run: runInsertHold},
			{Name: "InsertObject", Run: runInsertObject},
			{Name: "InsertPlacement", Run: runInsertPlacement},
			{Name: "InsertPlacementIfNone", Run: runInsertPlacementIfNone},
			{Name: "InsertRef", Run: runInsertRef},
			{Name: "InsertSession", Run: runInsertSession},
			{Name: "InsertSlice", Run: runInsertSlice},
			{Name: "InsertTotals", Run: runInsertTotals},
			{Name: "ListObjects", Run: runListObjects},
			{Name: "ListParts", Run: runListParts},
			{Name: "ListPlacements", Run: runListPlacements},
			{Name: "LockObject", Run: runLockObject},
			{Name: "LockObjectShared", Run: runLockObjectShared},
			{Name: "LockOpenUploads", Run: runLockOpenUploads},
			{Name: "PendingChanges", Run: runPendingChanges},
			{Name: "QuotaIsSet", Run: runQuotaIsSet},
			{Name: "QuotaState", Run: runQuotaState},
			{Name: "ReleaseHold", Run: runReleaseHold},
			{Name: "ReserveQuota", Run: runReserveQuota},
			{Name: "SetUploadHandle", Run: runSetUploadHandle},
			{Name: "StoreHoldsLiveObjects", Run: runStoreHoldsLiveObjects},
			{Name: "TakeCandidates", Run: runTakeCandidates},
			{Name: "TakeChanges", Run: runTakeChanges},
			{Name: "TombstoneObject", Run: runTombstoneObject},
			{Name: "UpdatePlacement", Run: runUpdatePlacement},
		}...),
	}
}

func runApplyTotals(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbApplyTotalsParams(v)
	call.Tune(tune, "ApplyTotals", &a1)
	collectblobdbApplyTotalsParams(&out.Given, a1)
	out.Err = qr.ApplyTotals(ctx, a1)
	return out
}

func runClaimRemoval(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeClaimRemovalParams(v)
	call.Tune(tune, "ClaimRemoval", &a1)
	collectblobdbClaimRemovalParams(&out.Given, a1)
	r0, err := qr.ClaimRemoval(ctx, a1)
	out.Err = err
	collectblobdbClaimRemovalRow(&out.Returned, r0)
	return out
}

func runClaimSession(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbClaimSessionParams(v)
	call.Tune(tune, "ClaimSession", &a1)
	collectblobdbClaimSessionParams(&out.Given, a1)
	r0, err := qr.ClaimSession(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runCommitSession(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeCommitSessionParams(v)
	call.Tune(tune, "CommitSession", &a1)
	collectblobdbCommitSessionParams(&out.Given, a1)
	r0, err := qr.CommitSession(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runCountActiveHolds(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbCountActiveHoldsParams(v)
	call.Tune(tune, "CountActiveHolds", &a1)
	collectblobdbCountActiveHoldsParams(&out.Given, a1)
	r0, err := qr.CountActiveHolds(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runCountOpenGrowing(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbCountOpenGrowingParams(v)
	call.Tune(tune, "CountOpenGrowing", &a1)
	collectblobdbCountOpenGrowingParams(&out.Given, a1)
	r0, err := qr.CountOpenGrowing(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runAddToSlice(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbAddToSliceParams(v)
	call.Tune(tune, "AddToSlice", &a1)
	collectblobdbAddToSliceParams(&out.Given, a1)
	r0, err := qr.AddToSlice(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runDebitSlices(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbDebitSlicesParams(v)
	call.Tune(tune, "DebitSlices", &a1)
	collectblobdbDebitSlicesParams(&out.Given, a1)
	r0, err := qr.DebitSlices(ctx, a1)
	out.Err = err
	collectblobdbDebitSlicesRow(&out.Returned, r0)
	return out
}

func runDeleteHoldsOfObject(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbDeleteHoldsOfObjectParams(v)
	call.Tune(tune, "DeleteHoldsOfObject", &a1)
	collectblobdbDeleteHoldsOfObjectParams(&out.Given, a1)
	r0, err := qr.DeleteHoldsOfObject(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runDeleteObject(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbDeleteObjectParams(v)
	call.Tune(tune, "DeleteObject", &a1)
	collectblobdbDeleteObjectParams(&out.Given, a1)
	r0, err := qr.DeleteObject(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runDeleteRef(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbDeleteRefParams(v)
	call.Tune(tune, "DeleteRef", &a1)
	collectblobdbDeleteRefParams(&out.Given, a1)
	r0, err := qr.DeleteRef(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runDeleteRefsOfObject(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbDeleteRefsOfObjectParams(v)
	call.Tune(tune, "DeleteRefsOfObject", &a1)
	collectblobdbDeleteRefsOfObjectParams(&out.Given, a1)
	r0, err := qr.DeleteRefsOfObject(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runDeleteSession(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbDeleteSessionParams(v)
	call.Tune(tune, "DeleteSession", &a1)
	collectblobdbDeleteSessionParams(&out.Given, a1)
	r0, err := qr.DeleteSession(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runDeleteSessionParts(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbDeleteSessionPartsParams(v)
	call.Tune(tune, "DeleteSessionParts", &a1)
	collectblobdbDeleteSessionPartsParams(&out.Given, a1)
	r0, err := qr.DeleteSessionParts(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runFinishSession(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeFinishSessionParams(v)
	call.Tune(tune, "FinishSession", &a1)
	collectblobdbFinishSessionParams(&out.Given, a1)
	r0, err := qr.FinishSession(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runGetObject(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbGetObjectParams(v)
	call.Tune(tune, "GetObject", &a1)
	collectblobdbGetObjectParams(&out.Given, a1)
	r0, err := qr.GetObject(ctx, a1)
	out.Err = err
	collectblobdbKernelBlobObject(&out.Returned, r0)
	return out
}

func runGetPart(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbGetPartParams(v)
	call.Tune(tune, "GetPart", &a1)
	collectblobdbGetPartParams(&out.Given, a1)
	r0, err := qr.GetPart(ctx, a1)
	out.Err = err
	collectblobdbGetPartRow(&out.Returned, r0)
	return out
}

func runGetPlacement(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbGetPlacementParams(v)
	call.Tune(tune, "GetPlacement", &a1)
	collectblobdbGetPlacementParams(&out.Given, a1)
	r0, err := qr.GetPlacement(ctx, a1)
	out.Err = err
	collectblobdbGetPlacementRow(&out.Returned, r0)
	return out
}

func runGetSession(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbGetSessionParams(v)
	call.Tune(tune, "GetSession", &a1)
	collectblobdbGetSessionParams(&out.Given, a1)
	r0, err := qr.GetSession(ctx, a1)
	out.Err = err
	collectblobdbKernelBlobSession(&out.Returned, r0)
	return out
}

func runHasRef(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbHasRefParams(v)
	call.Tune(tune, "HasRef", &a1)
	collectblobdbHasRefParams(&out.Given, a1)
	_, err := qr.HasRef(ctx, a1)
	out.Err = err
	return out
}

func runInsertCandidate(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbInsertCandidateParams(v)
	call.Tune(tune, "InsertCandidate", &a1)
	collectblobdbInsertCandidateParams(&out.Given, a1)
	out.Err = qr.InsertCandidate(ctx, a1)
	return out
}

func runInsertChange(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeInsertChangeParams(v)
	call.Tune(tune, "InsertChange", &a1)
	collectblobdbInsertChangeParams(&out.Given, a1)
	out.Err = qr.InsertChange(ctx, a1)
	return out
}

func runInsertHold(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbInsertHoldParams(v)
	call.Tune(tune, "InsertHold", &a1)
	collectblobdbInsertHoldParams(&out.Given, a1)
	out.Err = qr.InsertHold(ctx, a1)
	return out
}

func runInsertObject(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeInsertObjectParams(v)
	call.Tune(tune, "InsertObject", &a1)
	collectblobdbInsertObjectParams(&out.Given, a1)
	out.Err = qr.InsertObject(ctx, a1)
	return out
}

func runInsertPlacement(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbInsertPlacementParams(v)
	call.Tune(tune, "InsertPlacement", &a1)
	collectblobdbInsertPlacementParams(&out.Given, a1)
	out.Err = qr.InsertPlacement(ctx, a1)
	return out
}

func runInsertPlacementIfNone(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbInsertPlacementIfNoneParams(v)
	call.Tune(tune, "InsertPlacementIfNone", &a1)
	collectblobdbInsertPlacementIfNoneParams(&out.Given, a1)
	r0, err := qr.InsertPlacementIfNone(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runInsertRef(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbInsertRefParams(v)
	call.Tune(tune, "InsertRef", &a1)
	collectblobdbInsertRefParams(&out.Given, a1)
	out.Err = qr.InsertRef(ctx, a1)
	return out
}

func runInsertSession(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeInsertSessionParams(v)
	call.Tune(tune, "InsertSession", &a1)
	collectblobdbInsertSessionParams(&out.Given, a1)
	out.Err = qr.InsertSession(ctx, a1)
	return out
}

func runInsertSlice(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeInsertSliceParams(v)
	call.Tune(tune, "InsertSlice", &a1)
	collectblobdbInsertSliceParams(&out.Given, a1)
	out.Err = qr.InsertSlice(ctx, a1)
	return out
}

func runInsertTotals(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbInsertTotalsParams(v)
	call.Tune(tune, "InsertTotals", &a1)
	collectblobdbInsertTotalsParams(&out.Given, a1)
	r0, err := qr.InsertTotals(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runListObjects(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbListObjectsParams(v)
	call.Tune(tune, "ListObjects", &a1)
	collectblobdbListObjectsParams(&out.Given, a1)
	r0, err := qr.ListObjects(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectblobdbListObjectsRow)
	return out
}

func runListParts(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbListPartsParams(v)
	call.Tune(tune, "ListParts", &a1)
	collectblobdbListPartsParams(&out.Given, a1)
	r0, err := qr.ListParts(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectblobdbListPartsRow)
	return out
}

func runListPlacements(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.ID()
	call.Tune(tune, "ListPlacements", &a1)
	call.ID(&out.Given, a1)
	r0, err := qr.ListPlacements(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectblobdbListPlacementsRow)
	return out
}

func runLockObject(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbLockObjectParams(v)
	call.Tune(tune, "LockObject", &a1)
	collectblobdbLockObjectParams(&out.Given, a1)
	r0, err := qr.LockObject(ctx, a1)
	out.Err = err
	collectblobdbLockObjectRow(&out.Returned, r0)
	return out
}

func runLockOpenUploads(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.OrgID()
	call.Tune(tune, "LockOpenUploads", &a1)
	call.ID(&out.Given, a1)
	out.Err = qr.LockOpenUploads(ctx, a1)
	return out
}

func runLockObjectShared(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbLockObjectSharedParams(v)
	call.Tune(tune, "LockObjectShared", &a1)
	collectblobdbLockObjectSharedParams(&out.Given, a1)
	r0, err := qr.LockObjectShared(ctx, a1)
	out.Err = err
	collectblobdbLockObjectSharedRow(&out.Returned, r0)
	return out
}

func runPendingChanges(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.ID()
	call.Tune(tune, "PendingChanges", &a1)
	call.ID(&out.Given, a1)
	r0, err := qr.PendingChanges(ctx, a1)
	out.Err = err
	collectblobdbPendingChangesRow(&out.Returned, r0)
	return out
}

func runQuotaIsSet(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.ID()
	call.Tune(tune, "QuotaIsSet", &a1)
	call.ID(&out.Given, a1)
	r0, err := qr.QuotaIsSet(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runQuotaState(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.ID()
	call.Tune(tune, "QuotaState", &a1)
	call.ID(&out.Given, a1)
	r0, err := qr.QuotaState(ctx, a1)
	out.Err = err
	collectblobdbQuotaStateRow(&out.Returned, r0)
	return out
}

func runReleaseHold(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeReleaseHoldParams(v)
	call.Tune(tune, "ReleaseHold", &a1)
	collectblobdbReleaseHoldParams(&out.Given, a1)
	r0, err := qr.ReleaseHold(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runReserveQuota(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbReserveQuotaParams(v)
	call.Tune(tune, "ReserveQuota", &a1)
	collectblobdbReserveQuotaParams(&out.Given, a1)
	r0, err := qr.ReserveQuota(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectblobdbReserveQuotaRow)
	return out
}

func runSetUploadHandle(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbSetUploadHandleParams(v)
	call.Tune(tune, "SetUploadHandle", &a1)
	collectblobdbSetUploadHandleParams(&out.Given, a1)
	r0, err := qr.SetUploadHandle(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runStoreHoldsLiveObjects(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbStoreHoldsLiveObjectsParams(v)
	call.Tune(tune, "StoreHoldsLiveObjects", &a1)
	collectblobdbStoreHoldsLiveObjectsParams(&out.Given, a1)
	_, err := qr.StoreHoldsLiveObjects(ctx, a1)
	out.Err = err
	return out
}

func runTakeCandidates(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbTakeCandidatesParams(v)
	call.Tune(tune, "TakeCandidates", &a1)
	collectblobdbTakeCandidatesParams(&out.Given, a1)
	r0, err := qr.TakeCandidates(ctx, a1)
	out.Err = err
	call.IDs(&out.Returned, r0)
	return out
}

func runTakeChanges(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbTakeChangesParams(v)
	call.Tune(tune, "TakeChanges", &a1)
	collectblobdbTakeChangesParams(&out.Given, a1)
	r0, err := qr.TakeChanges(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectblobdbTakeChangesRow)
	return out
}

func runTombstoneObject(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeTombstoneObjectParams(v)
	call.Tune(tune, "TombstoneObject", &a1)
	collectblobdbTombstoneObjectParams(&out.Given, a1)
	r0, err := qr.TombstoneObject(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runUpdatePlacement(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeblobdbUpdatePlacementParams(v)
	call.Tune(tune, "UpdatePlacement", &a1)
	collectblobdbUpdatePlacementParams(&out.Given, a1)
	r0, err := qr.UpdatePlacement(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func makeblobdbApplyTotalsParams(v call.Values) blobdb.ApplyTotalsParams {
	var out blobdb.ApplyTotalsParams
	out.DUsedBytes = int64(100)
	out.DUsedObjects = int64(100)
	out.DHeldBytes = int64(100)
	out.DHeldObjects = int64(100)
	out.OrgID = v.OrgID()
	return out
}

func collectblobdbApplyTotalsParams(dst *[]string, v blobdb.ApplyTotalsParams) {
	call.ID(dst, v.OrgID)
}

func collectblobdbClaimRemovalParams(dst *[]string, v blobdb.ClaimRemovalParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectblobdbClaimRemovalRow(dst *[]string, v blobdb.ClaimRemovalRow) {
	call.Text(dst, v.Store)
	call.Text(dst, v.StoreKey)
}

func makeblobdbClaimSessionParams(v call.Values) blobdb.ClaimSessionParams {
	var out blobdb.ClaimSessionParams
	out.Reason = call.Ptr(v.Text())
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.StoreKey = v.Text()
	return out
}

func collectblobdbClaimSessionParams(dst *[]string, v blobdb.ClaimSessionParams) {
	call.TextPtr(dst, v.Reason)
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.StoreKey)
}

func collectblobdbKernelBlobSession(dst *[]string, v blobdb.KernelBlobSession) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
	call.Text(dst, v.State)
	call.Text(dst, v.Store)
	call.Text(dst, v.StoreKey)
	call.TextPtr(dst, v.UploadToken)
	call.Text(dst, v.SealMode)
	call.Bytes(dst, v.ContentDigestSealed.Bytes())
	call.IDPtr(dst, v.ContentScope)
	call.IDPtr(dst, v.SourceObjectID)
	call.Text(dst, v.HolderName)
	call.ID(dst, v.HolderID)
	call.TextPtr(dst, v.ClosedReason)
}

func collectblobdbCommitSessionParams(dst *[]string, v blobdb.CommitSessionParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makeblobdbCountActiveHoldsParams(v call.Values) blobdb.CountActiveHoldsParams {
	var out blobdb.CountActiveHoldsParams
	out.OrgID = v.OrgID()
	out.ObjectID = v.ID()
	return out
}

func collectblobdbCountActiveHoldsParams(dst *[]string, v blobdb.CountActiveHoldsParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ObjectID)
}

func makeblobdbCountOpenGrowingParams(v call.Values) blobdb.CountOpenGrowingParams {
	var out blobdb.CountOpenGrowingParams
	out.OrgID = v.OrgID()
	out.HolderName = "image"
	return out
}

func collectblobdbCountOpenGrowingParams(dst *[]string, v blobdb.CountOpenGrowingParams) {
	call.ID(dst, v.OrgID)
	call.Text(dst, v.HolderName)
}

func makeblobdbAddToSliceParams(v call.Values) blobdb.AddToSliceParams {
	var out blobdb.AddToSliceParams
	out.DFreeBytes = int64(100)
	out.DFreeObjects = int64(100)
	out.OrgID = v.OrgID()
	return out
}

func collectblobdbAddToSliceParams(dst *[]string, v blobdb.AddToSliceParams) {
	call.ID(dst, v.OrgID)
}

func makeblobdbDebitSlicesParams(v call.Values) blobdb.DebitSlicesParams {
	var out blobdb.DebitSlicesParams
	out.OrgID = v.OrgID()
	out.Bytes = int64(100)
	out.Objects = int64(100)
	return out
}

func collectblobdbDebitSlicesParams(dst *[]string, v blobdb.DebitSlicesParams) {
	call.ID(dst, v.OrgID)
}

func collectblobdbDebitSlicesRow(_ *[]string, _ blobdb.DebitSlicesRow) {
}

func makeblobdbDeleteHoldsOfObjectParams(v call.Values) blobdb.DeleteHoldsOfObjectParams {
	var out blobdb.DeleteHoldsOfObjectParams
	out.OrgID = v.OrgID()
	out.ObjectID = v.ID()
	return out
}

func collectblobdbDeleteHoldsOfObjectParams(dst *[]string, v blobdb.DeleteHoldsOfObjectParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ObjectID)
}

func makeblobdbDeleteObjectParams(v call.Values) blobdb.DeleteObjectParams {
	var out blobdb.DeleteObjectParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectblobdbDeleteObjectParams(dst *[]string, v blobdb.DeleteObjectParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makeblobdbDeleteRefParams(v call.Values) blobdb.DeleteRefParams {
	var out blobdb.DeleteRefParams
	out.OrgID = v.OrgID()
	out.ObjectID = v.ID()
	out.HolderName = v.Text()
	out.HolderID = v.ID()
	return out
}

func collectblobdbDeleteRefParams(dst *[]string, v blobdb.DeleteRefParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ObjectID)
	call.Text(dst, v.HolderName)
	call.ID(dst, v.HolderID)
}

func makeblobdbDeleteRefsOfObjectParams(v call.Values) blobdb.DeleteRefsOfObjectParams {
	var out blobdb.DeleteRefsOfObjectParams
	out.OrgID = v.OrgID()
	out.ObjectID = v.ID()
	return out
}

func collectblobdbDeleteRefsOfObjectParams(dst *[]string, v blobdb.DeleteRefsOfObjectParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ObjectID)
}

func makeblobdbDeleteSessionParams(v call.Values) blobdb.DeleteSessionParams {
	var out blobdb.DeleteSessionParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.StoreKey = v.Text()
	return out
}

func collectblobdbDeleteSessionParams(dst *[]string, v blobdb.DeleteSessionParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.StoreKey)
}

func makeblobdbDeleteSessionPartsParams(v call.Values) blobdb.DeleteSessionPartsParams {
	var out blobdb.DeleteSessionPartsParams
	out.OrgID = v.OrgID()
	out.SessionID = v.ID()
	out.StoreKey = v.Text()
	return out
}

func collectblobdbDeleteSessionPartsParams(dst *[]string, v blobdb.DeleteSessionPartsParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.SessionID)
	call.Text(dst, v.StoreKey)
}

func collectblobdbFinishSessionParams(dst *[]string, v blobdb.FinishSessionParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.StoreKey)
}

func makeblobdbGetObjectParams(v call.Values) blobdb.GetObjectParams {
	var out blobdb.GetObjectParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectblobdbGetObjectParams(dst *[]string, v blobdb.GetObjectParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectblobdbKernelBlobObject(dst *[]string, v blobdb.KernelBlobObject) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
	call.Text(dst, v.State)
	call.Text(dst, v.Store)
	call.Text(dst, v.StoreKey)
	call.Bytes(dst, v.Checksum)
	call.Text(dst, v.ChecksumAlg)
	call.Text(dst, v.SealMode)
	call.Bytes(dst, v.ContentDigestSealed.Bytes())
	call.Bytes(dst, v.ContentDigestBidx)
	call.IDPtr(dst, v.ContentScope)
	call.IDPtr(dst, v.SourceObjectID)
}

func collectblobdbListObjectsRow(dst *[]string, v blobdb.ListObjectsRow) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
	call.Text(dst, v.State)
	call.Text(dst, v.Store)
	call.Text(dst, v.StoreKey)
	call.Bytes(dst, v.Checksum)
	call.Text(dst, v.ChecksumAlg)
	call.Text(dst, v.SealMode)
	call.IDPtr(dst, v.ContentScope)
	call.IDPtr(dst, v.SourceObjectID)
}

func makeblobdbGetPartParams(v call.Values) blobdb.GetPartParams {
	var out blobdb.GetPartParams
	out.OrgID = v.OrgID()
	out.SessionID = v.ID()
	out.PartNumber = int32(100)
	return out
}

func collectblobdbGetPartParams(dst *[]string, v blobdb.GetPartParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.SessionID)
}

func collectblobdbGetPartRow(dst *[]string, v blobdb.GetPartRow) {
	call.Bytes(dst, v.Checksum)
	call.Text(dst, v.Etag)
}

func makeblobdbGetPlacementParams(v call.Values) blobdb.GetPlacementParams {
	var out blobdb.GetPlacementParams
	out.OrgID = v.OrgID()
	out.KindName = v.Text()
	return out
}

func collectblobdbGetPlacementParams(dst *[]string, v blobdb.GetPlacementParams) {
	call.ID(dst, v.OrgID)
	call.Text(dst, v.KindName)
}

func collectblobdbGetPlacementRow(dst *[]string, v blobdb.GetPlacementRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
	call.Text(dst, v.Store)
	call.Texts(dst, v.AllowedStores)
	call.Texts(dst, v.AllowedRegions)
	call.Text(dst, v.SealMode)
}

func makeblobdbGetSessionParams(v call.Values) blobdb.GetSessionParams {
	var out blobdb.GetSessionParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectblobdbGetSessionParams(dst *[]string, v blobdb.GetSessionParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makeblobdbHasRefParams(v call.Values) blobdb.HasRefParams {
	var out blobdb.HasRefParams
	out.OrgID = v.OrgID()
	out.ObjectID = v.ID()
	return out
}

func collectblobdbHasRefParams(dst *[]string, v blobdb.HasRefParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ObjectID)
}

func makeblobdbInsertCandidateParams(v call.Values) blobdb.InsertCandidateParams {
	var out blobdb.InsertCandidateParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.ObjectID = v.ID()
	return out
}

func collectblobdbInsertCandidateParams(dst *[]string, v blobdb.InsertCandidateParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.ID(dst, v.ObjectID)
}

func collectblobdbInsertChangeParams(dst *[]string, v blobdb.InsertChangeParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makeblobdbInsertHoldParams(v call.Values) blobdb.InsertHoldParams {
	var out blobdb.InsertHoldParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.ObjectID = v.ID()
	out.HolderName = v.Text()
	out.HolderID = v.ID()
	out.HolderKind = "customer"
	return out
}

func collectblobdbInsertHoldParams(dst *[]string, v blobdb.InsertHoldParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.ID(dst, v.ObjectID)
	call.Text(dst, v.HolderName)
	call.ID(dst, v.HolderID)
}

func collectblobdbInsertObjectParams(dst *[]string, v blobdb.InsertObjectParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
	call.Text(dst, v.Store)
	call.Text(dst, v.StoreKey)
	call.Bytes(dst, v.Checksum)
	call.Text(dst, v.ChecksumAlg)
	call.Text(dst, v.SealMode)
	call.Bytes(dst, v.ContentDigestSealed.Bytes())
	call.Bytes(dst, v.ContentDigestBidx)
	call.IDPtr(dst, v.ContentScope)
	call.IDPtr(dst, v.SourceObjectID)
}

func makeblobdbInsertPlacementParams(v call.Values) blobdb.InsertPlacementParams {
	var out blobdb.InsertPlacementParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.KindName = v.Text()
	out.Store = v.Text()
	out.AllowedStores = v.Texts()
	out.AllowedRegions = v.Texts()
	out.RetentionDays = int32(100)
	out.SealMode = v.Text()
	return out
}

func collectblobdbInsertPlacementParams(dst *[]string, v blobdb.InsertPlacementParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
	call.Text(dst, v.Store)
	call.Texts(dst, v.AllowedStores)
	call.Texts(dst, v.AllowedRegions)
	call.Text(dst, v.SealMode)
}

func makeblobdbInsertPlacementIfNoneParams(v call.Values) blobdb.InsertPlacementIfNoneParams {
	var out blobdb.InsertPlacementIfNoneParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.KindName = v.Text()
	out.Store = v.Text()
	out.AllowedStores = v.Texts()
	out.AllowedRegions = v.Texts()
	out.SealMode = v.Text()
	return out
}

func collectblobdbInsertPlacementIfNoneParams(dst *[]string, v blobdb.InsertPlacementIfNoneParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
	call.Text(dst, v.Store)
	call.Texts(dst, v.AllowedStores)
	call.Texts(dst, v.AllowedRegions)
	call.Text(dst, v.SealMode)
}

func makeblobdbInsertRefParams(v call.Values) blobdb.InsertRefParams {
	var out blobdb.InsertRefParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.ObjectID = v.ID()
	out.HolderName = v.Text()
	out.HolderID = v.ID()
	return out
}

func collectblobdbInsertRefParams(dst *[]string, v blobdb.InsertRefParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.ID(dst, v.ObjectID)
	call.Text(dst, v.HolderName)
	call.ID(dst, v.HolderID)
}

func collectblobdbInsertSessionParams(dst *[]string, v blobdb.InsertSessionParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
	call.Text(dst, v.Store)
	call.Text(dst, v.StoreKey)
	call.TextPtr(dst, v.UploadToken)
	call.Text(dst, v.SealMode)
	call.Bytes(dst, v.ContentDigestSealed.Bytes())
	call.IDPtr(dst, v.ContentScope)
	call.IDPtr(dst, v.SourceObjectID)
	call.Text(dst, v.HolderName)
	call.ID(dst, v.HolderID)
}

func collectblobdbInsertSliceParams(dst *[]string, v blobdb.InsertSliceParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makeblobdbInsertTotalsParams(v call.Values) blobdb.InsertTotalsParams {
	var out blobdb.InsertTotalsParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectblobdbInsertTotalsParams(dst *[]string, v blobdb.InsertTotalsParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makeblobdbListObjectsParams(v call.Values) blobdb.ListObjectsParams {
	var out blobdb.ListObjectsParams
	out.OrgID = v.OrgID()
	out.KindName = v.Text()
	out.After = v.ID()
	out.PageSize = int32(100)
	return out
}

func collectblobdbListObjectsParams(dst *[]string, v blobdb.ListObjectsParams) {
	call.ID(dst, v.OrgID)
	call.Text(dst, v.KindName)
	call.ID(dst, v.After)
}

func makeblobdbListPartsParams(v call.Values) blobdb.ListPartsParams {
	var out blobdb.ListPartsParams
	out.OrgID = v.OrgID()
	out.SessionID = v.ID()
	return out
}

func collectblobdbListPartsParams(dst *[]string, v blobdb.ListPartsParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.SessionID)
}

func collectblobdbListPartsRow(dst *[]string, v blobdb.ListPartsRow) {
	call.Bytes(dst, v.Checksum)
	call.Text(dst, v.Etag)
}

func collectblobdbListPlacementsRow(dst *[]string, v blobdb.ListPlacementsRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
	call.Text(dst, v.Store)
	call.Texts(dst, v.AllowedStores)
	call.Texts(dst, v.AllowedRegions)
	call.Text(dst, v.SealMode)
}

func makeblobdbLockObjectParams(v call.Values) blobdb.LockObjectParams {
	var out blobdb.LockObjectParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectblobdbLockObjectParams(dst *[]string, v blobdb.LockObjectParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectblobdbLockObjectRow(dst *[]string, v blobdb.LockObjectRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.State)
}

func makeblobdbLockObjectSharedParams(v call.Values) blobdb.LockObjectSharedParams {
	var out blobdb.LockObjectSharedParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectblobdbLockObjectSharedParams(dst *[]string, v blobdb.LockObjectSharedParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectblobdbLockObjectSharedRow(dst *[]string, v blobdb.LockObjectSharedRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.State)
}

func collectblobdbPendingChangesRow(_ *[]string, _ blobdb.PendingChangesRow) {
}

func collectblobdbQuotaStateRow(_ *[]string, _ blobdb.QuotaStateRow) {
}

func collectblobdbReleaseHoldParams(dst *[]string, v blobdb.ReleaseHoldParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ObjectID)
	call.Text(dst, v.HolderName)
	call.ID(dst, v.HolderID)
}

func makeblobdbReserveQuotaParams(v call.Values) blobdb.ReserveQuotaParams {
	var out blobdb.ReserveQuotaParams
	out.OrgID = v.OrgID()
	out.Objects = int64(100)
	out.Bytes = int64(100)
	return out
}

func collectblobdbReserveQuotaParams(dst *[]string, v blobdb.ReserveQuotaParams) {
	call.ID(dst, v.OrgID)
}

func collectblobdbReserveQuotaRow(_ *[]string, _ blobdb.ReserveQuotaRow) {
}

func makeblobdbSetUploadHandleParams(v call.Values) blobdb.SetUploadHandleParams {
	var out blobdb.SetUploadHandleParams
	out.UploadToken = call.Ptr(v.Text())
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectblobdbSetUploadHandleParams(dst *[]string, v blobdb.SetUploadHandleParams) {
	call.TextPtr(dst, v.UploadToken)
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makeblobdbStoreHoldsLiveObjectsParams(v call.Values) blobdb.StoreHoldsLiveObjectsParams {
	var out blobdb.StoreHoldsLiveObjectsParams
	out.OrgID = v.OrgID()
	out.KindName = v.Text()
	out.Store = v.Text()
	return out
}

func collectblobdbStoreHoldsLiveObjectsParams(dst *[]string, v blobdb.StoreHoldsLiveObjectsParams) {
	call.ID(dst, v.OrgID)
	call.Text(dst, v.KindName)
	call.Text(dst, v.Store)
}

func makeblobdbTakeCandidatesParams(v call.Values) blobdb.TakeCandidatesParams {
	var out blobdb.TakeCandidatesParams
	out.OrgID = v.OrgID()
	out.Batch = int32(100)
	return out
}

func collectblobdbTakeCandidatesParams(dst *[]string, v blobdb.TakeCandidatesParams) {
	call.ID(dst, v.OrgID)
}

func makeblobdbTakeChangesParams(v call.Values) blobdb.TakeChangesParams {
	var out blobdb.TakeChangesParams
	out.OrgID = v.OrgID()
	out.Batch = int32(100)
	return out
}

func collectblobdbTakeChangesParams(dst *[]string, v blobdb.TakeChangesParams) {
	call.ID(dst, v.OrgID)
}

func collectblobdbTakeChangesRow(_ *[]string, _ blobdb.TakeChangesRow) {
}

func collectblobdbTombstoneObjectParams(dst *[]string, v blobdb.TombstoneObjectParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makeblobdbUpdatePlacementParams(v call.Values) blobdb.UpdatePlacementParams {
	var out blobdb.UpdatePlacementParams
	out.Store = v.Text()
	out.AllowedStores = v.Texts()
	out.AllowedRegions = v.Texts()
	out.RetentionDays = int32(100)
	out.SealMode = v.Text()
	out.OrgID = v.OrgID()
	out.KindName = v.Text()
	out.Generation = int64(100)
	return out
}

func collectblobdbUpdatePlacementParams(dst *[]string, v blobdb.UpdatePlacementParams) {
	call.Text(dst, v.Store)
	call.Texts(dst, v.AllowedStores)
	call.Texts(dst, v.AllowedRegions)
	call.Text(dst, v.SealMode)
	call.ID(dst, v.OrgID)
	call.Text(dst, v.KindName)
}

// callTime is the time the suite gives the queries that take one.
func callTime() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }

func makeClaimRemovalParams(v call.Values) blobdb.ClaimRemovalParams {
	var out blobdb.ClaimRemovalParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.Due = call.Ptr(callTime())
	return out
}

func makeCommitSessionParams(v call.Values) blobdb.CommitSessionParams {
	var out blobdb.CommitSessionParams
	out.Now = call.Ptr(callTime())
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func makeFinishSessionParams(v call.Values) blobdb.FinishSessionParams {
	var out blobdb.FinishSessionParams
	out.Now = call.Ptr(callTime())
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.StoreKey = v.Text()
	return out
}

func makeInsertChangeParams(v call.Values) blobdb.InsertChangeParams {
	var out blobdb.InsertChangeParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.Slice = int16(1)
	out.DFreeBytes = int64(1)
	out.DFreeObjects = int64(1)
	out.DUsedBytes = int64(1)
	out.DUsedObjects = int64(1)
	out.DHeldBytes = int64(1)
	out.DHeldObjects = int64(1)
	out.Now = callTime()
	return out
}

func makeInsertObjectParams(v call.Values) blobdb.InsertObjectParams {
	var out blobdb.InsertObjectParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.KindName = v.Text()
	out.Store = v.Text()
	out.StoreKey = v.Text()
	out.Size = int64(1)
	out.PlainSize = int64(1)
	out.Checksum = []byte(v.Text())
	out.ChecksumAlg = v.Text()
	out.PartSize = int64(1)
	out.PartCount = int32(1)
	out.SealMode = v.Text()
	out.KeyVersion = call.Ptr(int32(1))
	out.ContentDigestSealed = crypttest.Envelope()
	out.ContentDigestBidx = make([]byte, 33)
	out.ContentCheck = "verified"
	out.ContentScope = call.Ptr(v.ID())
	out.IsCache = true
	out.SourceObjectID = call.Ptr(v.ID())
	out.RetentionEndsAt = call.Ptr(callTime())
	out.Now = call.Ptr(callTime())
	return out
}

func makeInsertSessionParams(v call.Values) blobdb.InsertSessionParams {
	var out blobdb.InsertSessionParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.KindName = v.Text()
	out.Store = v.Text()
	out.StoreKey = v.Text()
	out.UploadToken = call.Ptr(v.Text())
	out.IsMultipart = true
	out.Size = int64(1)
	out.PlainSize = int64(1)
	out.PartSize = int64(1)
	out.PartCount = int32(1)
	out.SealMode = v.Text()
	out.KeyVersion = call.Ptr(int32(1))
	out.ContentDigestSealed = crypttest.Envelope()
	out.ContentCheck = "asserted"
	out.ContentScope = call.Ptr(v.ID())
	out.IsCache = true
	out.SourceObjectID = call.Ptr(v.ID())
	out.HolderName = v.Text()
	out.HolderID = v.ID()
	out.RetentionDays = int32(1)
	out.Slices = []int16{0}
	out.SliceBytes = []int64{1}
	out.SliceObjects = []int64{1}
	out.Now = callTime()
	out.ExpiresAt = callTime()
	return out
}

func makeInsertSliceParams(v call.Values) blobdb.InsertSliceParams {
	var out blobdb.InsertSliceParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.Slice = int16(1)
	out.FreeBytes = int64(1)
	out.FreeObjects = int64(1)
	return out
}

func makeReleaseHoldParams(v call.Values) blobdb.ReleaseHoldParams {
	var out blobdb.ReleaseHoldParams
	out.Now = call.Ptr(callTime())
	out.OrgID = v.OrgID()
	out.ObjectID = v.ID()
	out.HolderName = v.Text()
	out.HolderID = v.ID()
	out.HolderKind = "customer"
	return out
}

func makeTombstoneObjectParams(v call.Values) blobdb.TombstoneObjectParams {
	var out blobdb.TombstoneObjectParams
	out.Now = call.Ptr(callTime())
	out.RemoveAt = call.Ptr(callTime())
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}
