package operate

// The call table of the wall suite for the queries of the walled job table: tools/walltable writes such a table next to a
// queries package, and the same text is kept here, in a test file, because a kernel package may not import the test helpers
// from code that ships. TestTheCallTableNamesEveryQuery fails when a query is added to the package and not to the table.
// Two things differ from the tool's output: the queries whose arguments hold a time are filled in below (the tool leaves
// them empty), and the one query that returns only a time ignores it.

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
)

// jobsCalls is every query of github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb.
func jobsCalls() call.Table[jobsdb.Queries] {
	return call.Table[jobsdb.Queries]{
		Names: []string{"ApplyCounts", "ApplyNeeds", "ApplyWake", "CancelJob", "CancelScheduled", "CheckFence", "ClaimJobs", "ClearHold", "CompleteJob", "CountRunning", "DatabaseNow", "DeferJob", "DeleteChanges", "DeleteWakes", "DropEmptyCounts", "DropIdleOrganization", "EnsureCounts", "ExpireJob", "ExtendLease", "FailJob", "FindPending", "HoldJob", "InsertJob", "InsertJobs", "InsertWake", "ListExpiredLeases", "ListExpiredLeasesAt", "ListParkedOfKinds", "ListStuck", "LockCountsRow", "LockOrganization", "NeedJob", "OldestPending", "OrganizationNeeds", "OrganizationRowExists", "OrganizationStats", "ParkJob", "PromoteScheduled", "PromoteScheduledAt", "ReleaseJob", "RetryJob", "SettleOrganization", "SumChanges", "TakeWakes"},
		Calls: []call.Call[jobsdb.Queries]{
			{Name: "ApplyCounts", Run: runApplyCounts, Unsupported: []string{"jobsdb.ApplyCountsParams"}},
			{Name: "ApplyNeeds", Run: runApplyNeeds, Unsupported: []string{"jobsdb.ApplyNeedsParams"}},
			{Name: "NeedJob", Run: runNeedJob, Unsupported: []string{"jobsdb.NeedJobParams"}},
			{Name: "ApplyWake", Run: runApplyWake, Unsupported: []string{"jobsdb.ApplyWakeParams"}},
			{Name: "CancelJob", Run: runCancelJob},
			{Name: "CancelScheduled", Run: runCancelScheduled},
			{Name: "CheckFence", Run: runCheckFence, Unsupported: []string{"jobsdb.CheckFenceParams"}},
			{Name: "ClaimJobs", Run: runClaimJobs, Unsupported: []string{"jobsdb.ClaimJobsParams"}},
			{Name: "CompleteJob", Run: runCompleteJob},
			{Name: "CountRunning", Run: runCountRunning},
			{Name: "DatabaseNow", Run: runDatabaseNow},
			{Name: "DeferJob", Run: runDeferJob, Unsupported: []string{"jobsdb.DeferJobParams"}},
			{Name: "DeleteChanges", Run: runDeleteChanges},
			{Name: "DeleteWakes", Run: runDeleteWakes, Unsupported: []string{"jobsdb.DeleteWakesParams"}},
			{Name: "DropEmptyCounts", Run: runDropEmptyCounts},
			{Name: "DropIdleOrganization", Run: runDropIdleOrganization},
			{Name: "EnsureCounts", Run: runEnsureCounts},
			{Name: "ExpireJob", Run: runExpireJob, Unsupported: []string{"jobsdb.ExpireJobParams"}},
			{Name: "ExtendLease", Run: runExtendLease, Unsupported: []string{"jobsdb.ExtendLeaseParams"}},
			{Name: "FailJob", Run: runFailJob, Unsupported: []string{"jobsdb.FailJobParams"}},
			{Name: "FindPending", Run: runFindPending},
			{Name: "ClearHold", Run: runClearHold},
			{Name: "HoldJob", Run: runHoldJob, Unsupported: []string{"jobsdb.HoldJobParams"}},
			{Name: "InsertJob", Run: runInsertJob, Unsupported: []string{"jobsdb.InsertJobParams"}},
			{Name: "InsertJobs", Run: runInsertJobs, Unsupported: []string{"jobsdb.InsertJobsParams"}},
			{Name: "InsertWake", Run: runInsertWake, Unsupported: []string{"jobsdb.InsertWakeParams"}},
			{Name: "ListExpiredLeases", Run: runListExpiredLeases},
			{Name: "ListExpiredLeasesAt", Run: runListExpiredLeasesAt},
			{Name: "ListStuck", Run: runListStuck},
			{Name: "ListParkedOfKinds", Run: runListParkedOfKinds},
			{Name: "LockCountsRow", Run: runLockCountsRow},
			{Name: "LockOrganization", Run: runLockOrganization},
			{Name: "OldestPending", Run: runOldestPending},
			{Name: "OrganizationNeeds", Run: runOrganizationNeeds},
			{Name: "OrganizationRowExists", Run: runOrganizationRowExists},
			{Name: "OrganizationStats", Run: runOrganizationStats, Unsupported: []string{"jobsdb.OrganizationStatsParams"}},
			{Name: "ParkJob", Run: runParkJob, Unsupported: []string{"jobsdb.ParkJobParams"}},
			{Name: "PromoteScheduled", Run: runPromoteScheduled},
			{Name: "PromoteScheduledAt", Run: runPromoteScheduledAt},
			{Name: "ReleaseJob", Run: runReleaseJob, Unsupported: []string{"jobsdb.ReleaseJobParams"}},
			{Name: "RetryJob", Run: runRetryJob, Unsupported: []string{"jobsdb.RetryJobParams"}},
			{Name: "SettleOrganization", Run: runSettleOrganization, Unsupported: []string{"jobsdb.SettleOrganizationParams"}},
			{Name: "SumChanges", Run: runSumChanges},
			{Name: "TakeWakes", Run: runTakeWakes, Unsupported: []string{"jobsdb.TakeWakesParams"}},
		},
	}
}

func runCancelJob(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbCancelJobParams(v)
	call.Tune(tune, "CancelJob", &a1)
	collectjobsdbCancelJobParams(&out.Given, a1)
	r0, err := qr.CancelJob(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runCancelScheduled(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbCancelScheduledParams(v)
	call.Tune(tune, "CancelScheduled", &a1)
	collectjobsdbCancelScheduledParams(&out.Given, a1)
	r0, err := qr.CancelScheduled(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runCheckFence(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbCheckFenceParams(v)
	call.Tune(tune, "CheckFence", &a1)
	collectjobsdbCheckFenceParams(&out.Given, a1)
	r0, err := qr.CheckFence(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runCompleteJob(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbCompleteJobParams(v)
	call.Tune(tune, "CompleteJob", &a1)
	collectjobsdbCompleteJobParams(&out.Given, a1)
	r0, err := qr.CompleteJob(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runCountRunning(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbCountRunningParams(v)
	call.Tune(tune, "CountRunning", &a1)
	collectjobsdbCountRunningParams(&out.Given, a1)
	r0, err := qr.CountRunning(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = int64(r0), true
	return out
}

func runDatabaseNow(ctx context.Context, qr *jobsdb.Queries, _ call.Values, _ call.TuneFunc) call.Outcome {
	var out call.Outcome
	_, err := qr.DatabaseNow(ctx)
	out.Err = err
	return out
}

func runDeferJob(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbDeferJobParams(v)
	call.Tune(tune, "DeferJob", &a1)
	collectjobsdbDeferJobParams(&out.Given, a1)
	r0, err := qr.DeferJob(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runDropIdleOrganization(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.ID()
	call.Tune(tune, "DropIdleOrganization", &a1)
	call.ID(&out.Given, a1)
	out.Err = qr.DropIdleOrganization(ctx, a1)
	return out
}

func runExpireJob(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbExpireJobParams(v)
	call.Tune(tune, "ExpireJob", &a1)
	collectjobsdbExpireJobParams(&out.Given, a1)
	_, err := qr.ExpireJob(ctx, a1)
	out.Err = err
	return out
}

func runClearHold(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbClearHoldParams(v)
	call.Tune(tune, "ClearHold", &a1)
	collectjobsdbClearHoldParams(&out.Given, a1)
	r0, err := qr.ClearHold(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runHoldJob(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbHoldJobParams(v)
	call.Tune(tune, "HoldJob", &a1)
	collectjobsdbHoldJobParams(&out.Given, a1)
	r0, err := qr.HoldJob(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runExtendLease(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbExtendLeaseParams(v)
	call.Tune(tune, "ExtendLease", &a1)
	collectjobsdbExtendLeaseParams(&out.Given, a1)
	r0, err := qr.ExtendLease(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runFailJob(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbFailJobParams(v)
	call.Tune(tune, "FailJob", &a1)
	collectjobsdbFailJobParams(&out.Given, a1)
	r0, err := qr.FailJob(ctx, a1)
	out.Err = err
	collectjobsdbFailJobRow(&out.Returned, r0)
	return out
}

func runFindPending(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbFindPendingParams(v)
	call.Tune(tune, "FindPending", &a1)
	collectjobsdbFindPendingParams(&out.Given, a1)
	r0, err := qr.FindPending(ctx, a1)
	out.Err = err
	call.ID(&out.Returned, r0)
	return out
}

func runInsertJob(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbInsertJobParams(v)
	call.Tune(tune, "InsertJob", &a1)
	collectjobsdbInsertJobParams(&out.Given, a1)
	r0, err := qr.InsertJob(ctx, a1)
	out.Err = err
	collectjobsdbInsertJobRow(&out.Returned, r0)
	return out
}

func runInsertJobs(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbInsertJobsParams(v)
	call.Tune(tune, "InsertJobs", &a1)
	collectjobsdbInsertJobsParams(&out.Given, a1)
	r0, err := qr.InsertJobs(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runListExpiredLeases(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbListExpiredLeasesParams(v)
	call.Tune(tune, "ListExpiredLeases", &a1)
	collectjobsdbListExpiredLeasesParams(&out.Given, a1)
	r0, err := qr.ListExpiredLeases(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectjobsdbListExpiredLeasesRow)
	return out
}

func runListExpiredLeasesAt(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbListExpiredLeasesAtParams(v)
	call.Tune(tune, "ListExpiredLeasesAt", &a1)
	collectjobsdbListExpiredLeasesAtParams(&out.Given, a1)
	r0, err := qr.ListExpiredLeasesAt(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectjobsdbListExpiredLeasesAtRow)
	return out
}

func runListStuck(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbListStuckParams(v)
	call.Tune(tune, "ListStuck", &a1)
	collectjobsdbListStuckParams(&out.Given, a1)
	r0, err := qr.ListStuck(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectjobsdbListStuckRow)
	return out
}

func runLockOrganization(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.ID()
	call.Tune(tune, "LockOrganization", &a1)
	call.ID(&out.Given, a1)
	r0, err := qr.LockOrganization(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = int64(r0), true
	return out
}

func runOrganizationNeeds(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.ID()
	call.Tune(tune, "OrganizationNeeds", &a1)
	call.ID(&out.Given, a1)
	r0, err := qr.OrganizationNeeds(ctx, a1)
	out.Err = err
	collectjobsdbOrganizationNeedsRow(&out.Returned, r0)
	return out
}

func runOrganizationStats(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbOrganizationStatsParams(v)
	call.Tune(tune, "OrganizationStats", &a1)
	collectjobsdbOrganizationStatsParams(&out.Given, a1)
	r0, err := qr.OrganizationStats(ctx, a1)
	out.Err = err
	collectjobsdbOrganizationStatsRow(&out.Returned, r0)
	return out
}

func runParkJob(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbParkJobParams(v)
	call.Tune(tune, "ParkJob", &a1)
	collectjobsdbParkJobParams(&out.Given, a1)
	r0, err := qr.ParkJob(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runPromoteScheduled(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbPromoteScheduledParams(v)
	call.Tune(tune, "PromoteScheduled", &a1)
	collectjobsdbPromoteScheduledParams(&out.Given, a1)
	r0, err := qr.PromoteScheduled(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runPromoteScheduledAt(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbPromoteScheduledAtParams(v)
	call.Tune(tune, "PromoteScheduledAt", &a1)
	collectjobsdbPromoteScheduledAtParams(&out.Given, a1)
	r0, err := qr.PromoteScheduledAt(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runReleaseJob(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbReleaseJobParams(v)
	call.Tune(tune, "ReleaseJob", &a1)
	collectjobsdbReleaseJobParams(&out.Given, a1)
	r0, err := qr.ReleaseJob(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runRetryJob(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbRetryJobParams(v)
	call.Tune(tune, "RetryJob", &a1)
	collectjobsdbRetryJobParams(&out.Given, a1)
	r0, err := qr.RetryJob(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runSettleOrganization(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbSettleOrganizationParams(v)
	call.Tune(tune, "SettleOrganization", &a1)
	collectjobsdbSettleOrganizationParams(&out.Given, a1)
	r0, err := qr.SettleOrganization(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func makejobsdbCancelJobParams(v call.Values) jobsdb.CancelJobParams {
	var out jobsdb.CancelJobParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectjobsdbCancelJobParams(dst *[]string, v jobsdb.CancelJobParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makejobsdbCancelScheduledParams(v call.Values) jobsdb.CancelScheduledParams {
	var out jobsdb.CancelScheduledParams
	out.OrgID = v.OrgID()
	out.Topic = v.Text()
	out.DedupKey = call.Ptr(v.Text())
	return out
}

func collectjobsdbCancelScheduledParams(dst *[]string, v jobsdb.CancelScheduledParams) {
	call.ID(dst, v.OrgID)
	call.Text(dst, v.Topic)
	call.TextPtr(dst, v.DedupKey)
}

func collectjobsdbCheckFenceParams(dst *[]string, v jobsdb.CheckFenceParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makejobsdbCompleteJobParams(v call.Values) jobsdb.CompleteJobParams {
	var out jobsdb.CompleteJobParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.Fence = int64(100)
	return out
}

func collectjobsdbCompleteJobParams(dst *[]string, v jobsdb.CompleteJobParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makejobsdbCountRunningParams(v call.Values) jobsdb.CountRunningParams {
	var out jobsdb.CountRunningParams
	out.OrgID = v.OrgID()
	out.Cap = int32(100)
	return out
}

func collectjobsdbCountRunningParams(dst *[]string, v jobsdb.CountRunningParams) {
	call.ID(dst, v.OrgID)
}

func collectjobsdbExpireJobParams(dst *[]string, v jobsdb.ExpireJobParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectjobsdbClearHoldParams(dst *[]string, v jobsdb.ClearHoldParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectjobsdbHoldJobParams(dst *[]string, v jobsdb.HoldJobParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectjobsdbExtendLeaseParams(dst *[]string, v jobsdb.ExtendLeaseParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectjobsdbFailJobParams(dst *[]string, v jobsdb.FailJobParams) {
	call.Bytes(dst, v.LastErrorSealed.Bytes())
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectjobsdbFailJobRow(dst *[]string, v jobsdb.FailJobRow) {
	call.Text(dst, v.State)
}

func makejobsdbFindPendingParams(v call.Values) jobsdb.FindPendingParams {
	var out jobsdb.FindPendingParams
	out.OrgID = v.OrgID()
	out.Topic = v.Text()
	out.DedupKey = call.Ptr(v.Text())
	return out
}

func collectjobsdbFindPendingParams(dst *[]string, v jobsdb.FindPendingParams) {
	call.ID(dst, v.OrgID)
	call.Text(dst, v.Topic)
	call.TextPtr(dst, v.DedupKey)
}

func collectjobsdbInsertJobParams(dst *[]string, v jobsdb.InsertJobParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.Topic)
	call.Bytes(dst, v.PayloadSealed.Bytes())
	call.TextPtr(dst, v.DedupKey)
}

func collectjobsdbInsertJobRow(dst *[]string, v jobsdb.InsertJobRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.State)
}

func collectjobsdbInsertJobsParams(dst *[]string, v jobsdb.InsertJobsParams) {
	call.ID(dst, v.OrgID)
	call.IDs(dst, v.Ids)
	call.Text(dst, v.Topic)
}

func makejobsdbListExpiredLeasesParams(v call.Values) jobsdb.ListExpiredLeasesParams {
	var out jobsdb.ListExpiredLeasesParams
	out.OrgID = v.OrgID()
	out.BatchSize = int32(100)
	return out
}

func collectjobsdbListExpiredLeasesParams(dst *[]string, v jobsdb.ListExpiredLeasesParams) {
	call.ID(dst, v.OrgID)
}

func collectjobsdbListExpiredLeasesRow(dst *[]string, v jobsdb.ListExpiredLeasesRow) {
	call.ID(dst, v.ID)
}

func makejobsdbListExpiredLeasesAtParams(v call.Values) jobsdb.ListExpiredLeasesAtParams {
	var out jobsdb.ListExpiredLeasesAtParams
	out.OrgID = v.OrgID()
	out.BatchSize = int32(100)
	return out
}

func collectjobsdbListExpiredLeasesAtParams(dst *[]string, v jobsdb.ListExpiredLeasesAtParams) {
	call.ID(dst, v.OrgID)
}

func collectjobsdbListExpiredLeasesAtRow(dst *[]string, v jobsdb.ListExpiredLeasesAtRow) {
	call.ID(dst, v.ID)
}

func makejobsdbListStuckParams(v call.Values) jobsdb.ListStuckParams {
	var out jobsdb.ListStuckParams
	out.OrgID = v.OrgID()
	out.AfterID = v.ID()
	out.PageSize = int32(100)
	return out
}

func collectjobsdbListStuckParams(dst *[]string, v jobsdb.ListStuckParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.AfterID)
}

func collectjobsdbListStuckRow(dst *[]string, v jobsdb.ListStuckRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.Topic)
	call.Text(dst, v.State)
	call.Bytes(dst, v.LastErrorSealed.Bytes())
	call.TextPtr(dst, v.ParkReason)
}

func collectjobsdbOrganizationNeedsRow(_ *[]string, _ jobsdb.OrganizationNeedsRow) {
}

func collectjobsdbOrganizationStatsParams(dst *[]string, v jobsdb.OrganizationStatsParams) {
	call.ID(dst, v.OrgID)
}

func collectjobsdbOrganizationStatsRow(_ *[]string, _ jobsdb.OrganizationStatsRow) {
}

func collectjobsdbParkJobParams(dst *[]string, v jobsdb.ParkJobParams) {
	call.Text(dst, v.ParkReason)
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makejobsdbPromoteScheduledParams(v call.Values) jobsdb.PromoteScheduledParams {
	var out jobsdb.PromoteScheduledParams
	out.OrgID = v.OrgID()
	out.BatchSize = int32(100)
	return out
}

func collectjobsdbPromoteScheduledParams(dst *[]string, v jobsdb.PromoteScheduledParams) {
	call.ID(dst, v.OrgID)
}

func makejobsdbPromoteScheduledAtParams(v call.Values) jobsdb.PromoteScheduledAtParams {
	var out jobsdb.PromoteScheduledAtParams
	out.OrgID = v.OrgID()
	out.BatchSize = int32(100)
	return out
}

func collectjobsdbPromoteScheduledAtParams(dst *[]string, v jobsdb.PromoteScheduledAtParams) {
	call.ID(dst, v.OrgID)
}

func collectjobsdbDeferJobParams(dst *[]string, v jobsdb.DeferJobParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectjobsdbReleaseJobParams(dst *[]string, v jobsdb.ReleaseJobParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectjobsdbRetryJobParams(dst *[]string, v jobsdb.RetryJobParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectjobsdbSettleOrganizationParams(dst *[]string, v jobsdb.SettleOrganizationParams) {
	call.ID(dst, v.OrgID)
}

func makejobsdbCheckFenceParams(v call.Values) jobsdb.CheckFenceParams {
	var out jobsdb.CheckFenceParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func makejobsdbExpireJobParams(v call.Values) jobsdb.ExpireJobParams {
	var out jobsdb.ExpireJobParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func makejobsdbClearHoldParams(v call.Values) jobsdb.ClearHoldParams {
	var out jobsdb.ClearHoldParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func makejobsdbHoldJobParams(v call.Values) jobsdb.HoldJobParams {
	var out jobsdb.HoldJobParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func makejobsdbExtendLeaseParams(v call.Values) jobsdb.ExtendLeaseParams {
	var out jobsdb.ExtendLeaseParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func makejobsdbFailJobParams(v call.Values) jobsdb.FailJobParams {
	var out jobsdb.FailJobParams
	out.LastErrorSealed = crypttest.Envelope()
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func makejobsdbInsertJobParams(v call.Values) jobsdb.InsertJobParams {
	var out jobsdb.InsertJobParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.Topic = v.Text()
	out.PayloadSealed = crypttest.Envelope()
	out.DedupKey = call.Ptr(v.Text())
	return out
}

func makejobsdbInsertJobsParams(v call.Values) jobsdb.InsertJobsParams {
	var out jobsdb.InsertJobsParams
	out.OrgID = v.OrgID()
	out.Ids = v.IDs()
	out.Topic = v.Text()
	out.PayloadsSealed = crypt.SealedBytes([]crypt.Sealed{crypttest.Envelope()})
	return out
}

func makejobsdbOrganizationStatsParams(v call.Values) jobsdb.OrganizationStatsParams {
	var out jobsdb.OrganizationStatsParams
	out.OrgID = v.OrgID()
	return out
}

func makejobsdbParkJobParams(v call.Values) jobsdb.ParkJobParams {
	var out jobsdb.ParkJobParams
	out.ParkReason = v.Text()
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func makejobsdbDeferJobParams(v call.Values) jobsdb.DeferJobParams {
	var out jobsdb.DeferJobParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func makejobsdbReleaseJobParams(v call.Values) jobsdb.ReleaseJobParams {
	var out jobsdb.ReleaseJobParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func makejobsdbRetryJobParams(v call.Values) jobsdb.RetryJobParams {
	var out jobsdb.RetryJobParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func makejobsdbSettleOrganizationParams(v call.Values) jobsdb.SettleOrganizationParams {
	var out jobsdb.SettleOrganizationParams
	out.OrgID = v.OrgID()
	return out
}

func runApplyCounts(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbApplyCountsParams(v)
	call.Tune(tune, "ApplyCounts", &a1)
	call.ID(&out.Given, a1.OrgID)
	out.Err = qr.ApplyCounts(ctx, a1)
	return out
}

func runClaimJobs(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbClaimJobsParams(v)
	call.Tune(tune, "ClaimJobs", &a1)
	call.Text(&out.Given, a1.LeasedBy)
	call.ID(&out.Given, a1.OrgID)
	r0, err := qr.ClaimJobs(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectjobsdbClaimJobsRow)
	return out
}

func runDeleteChanges(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.OrgID()
	call.Tune(tune, "DeleteChanges", &a1)
	call.ID(&out.Given, a1)
	out.Err = qr.DeleteChanges(ctx, a1)
	return out
}

func runDropEmptyCounts(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.OrgID()
	call.Tune(tune, "DropEmptyCounts", &a1)
	call.ID(&out.Given, a1)
	out.Err = qr.DropEmptyCounts(ctx, a1)
	return out
}

func runEnsureCounts(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.OrgID()
	call.Tune(tune, "EnsureCounts", &a1)
	call.ID(&out.Given, a1)
	out.Err = qr.EnsureCounts(ctx, a1)
	return out
}

func runLockCountsRow(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.OrgID()
	call.Tune(tune, "LockCountsRow", &a1)
	call.ID(&out.Given, a1)
	_, err := qr.LockCountsRow(ctx, a1)
	out.Err = err
	return out
}

func runOldestPending(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.OrgID()
	call.Tune(tune, "OldestPending", &a1)
	call.ID(&out.Given, a1)
	_, err := qr.OldestPending(ctx, a1)
	out.Err = err
	return out
}

func runSumChanges(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.OrgID()
	call.Tune(tune, "SumChanges", &a1)
	call.ID(&out.Given, a1)
	_, err := qr.SumChanges(ctx, a1)
	out.Err = err
	return out
}

func makejobsdbApplyCountsParams(v call.Values) jobsdb.ApplyCountsParams {
	return jobsdb.ApplyCountsParams{OrgID: v.OrgID()}
}

func makejobsdbClaimJobsParams(v call.Values) jobsdb.ClaimJobsParams {
	var out jobsdb.ClaimJobsParams
	out.LeasedBy = v.Text()
	out.OrgID = v.OrgID()
	out.Batch = int32(1)
	return out
}

func collectjobsdbClaimJobsRow(dst *[]string, v jobsdb.ClaimJobsRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.Topic)
	call.Bytes(dst, v.PayloadSealed.Bytes())
	call.TextPtr(dst, v.DedupKey)
}

func runOrganizationRowExists(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.OrgID()
	call.Tune(tune, "OrganizationRowExists", &a1)
	call.ID(&out.Given, a1)
	_, err := qr.OrganizationRowExists(ctx, a1)
	out.Err = err
	return out
}

func runApplyWake(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makejobsdbApplyWakeParams(v)
	call.Tune(tune, "ApplyWake", &a1)
	call.ID(&out.Given, a1.OrgID)
	_, err := qr.ApplyWake(ctx, a1)
	out.Err = err
	return out
}

func makejobsdbApplyWakeParams(v call.Values) jobsdb.ApplyWakeParams {
	var out jobsdb.ApplyWakeParams
	out.OrgID = v.OrgID()
	out.Ready = true
	return out
}

func runDeleteWakes(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := jobsdb.DeleteWakesParams{OrgID: v.OrgID(), Ids: v.IDs()}
	call.Tune(tune, "DeleteWakes", &a1)
	call.ID(&out.Given, a1.OrgID)
	out.Err = qr.DeleteWakes(ctx, a1)
	return out
}

func runInsertWake(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := jobsdb.InsertWakeParams{ID: v.ID(), OrgID: v.OrgID(), Ready: true}
	call.Tune(tune, "InsertWake", &a1)
	call.ID(&out.Given, a1.OrgID)
	out.Err = qr.InsertWake(ctx, a1)
	return out
}

func runTakeWakes(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := jobsdb.TakeWakesParams{OrgID: v.OrgID(), Batch: 10}
	call.Tune(tune, "TakeWakes", &a1)
	call.ID(&out.Given, a1.OrgID)
	r0, err := qr.TakeWakes(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectjobsdbTakeWakesRow)
	return out
}

func collectjobsdbTakeWakesRow(dst *[]string, v jobsdb.TakeWakesRow) {
	call.ID(dst, v.ID)
}

func runListParkedOfKinds(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := jobsdb.ListParkedOfKindsParams{OrgID: v.OrgID(), Topics: v.Texts(), RowLimit: 100}
	call.Tune(tune, "ListParkedOfKinds", &a1)
	call.ID(&out.Given, a1.OrgID)
	rows, err := qr.ListParkedOfKinds(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, rows, call.ID)
	return out
}

func runApplyNeeds(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := jobsdb.ApplyNeedsParams{OrgID: v.OrgID(), Needs: []int32{1}, LookMs: 1000}
	call.Tune(tune, "ApplyNeeds", &a1)
	call.ID(&out.Given, a1.OrgID)
	_, err := qr.ApplyNeeds(ctx, a1)
	out.Err = err
	return out
}

func runNeedJob(ctx context.Context, qr *jobsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := jobsdb.NeedJobParams{OrgID: v.OrgID(), ID: v.ID(), Fence: 1, Needs: 1}
	call.Tune(tune, "NeedJob", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.NeedJob(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}
