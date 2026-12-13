package records_test

// The call table of the wall suite for the queries of the ledger: tools/walltable writes such a table next to a queries package,
// and the same text is kept here, in a test file, because a kernel package may not import the test helpers from code that ships.
// TestTheCallTableNamesEveryQuery fails when a query is added to the package and not to the table.

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
)

// recordsCalls is every query of github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb.
func recordsCalls() call.Table[recordsdb.Queries] {
	return call.Table[recordsdb.Queries]{
		Names: []string{"GetEntry", "GetPrivate", "InsertEntry", "ListEntries", "ListEntriesOfActor", "ListEntriesOfKind", "ListEntriesOfRequest", "ListEntriesOfTarget", "MonthsEnd", "PlanByIndex", "PlanFreely", "ScanEdge", "ScanEdgeOfActor", "ScanEdgeOfKind", "ScanEdgeOfTarget"},
		Calls: []call.Call[recordsdb.Queries]{
			{Name: "GetEntry", Run: runGetEntry},
			{Name: "GetPrivate", Run: runGetPrivate},
			{Name: "InsertEntry", Run: runInsertEntry},
			{Name: "ListEntries", Run: runListEntries},
			{Name: "ListEntriesOfActor", Run: runListEntriesOfActor},
			{Name: "ListEntriesOfKind", Run: runListEntriesOfKind},
			{Name: "ListEntriesOfRequest", Run: runListEntriesOfRequest},
			{Name: "ListEntriesOfTarget", Run: runListEntriesOfTarget},
			{Name: "MonthsEnd", Run: runMonthsEnd},
			{Name: "PlanByIndex", Run: runPlanSetting(func(ctx context.Context, qr *recordsdb.Queries) error { return qr.PlanByIndex(ctx) })},
			{Name: "PlanFreely", Run: runPlanSetting(func(ctx context.Context, qr *recordsdb.Queries) error { return qr.PlanFreely(ctx) })},
			{Name: "ScanEdge", Run: runScanEdge},
			{Name: "ScanEdgeOfActor", Run: runScanEdgeOfActor},
			{Name: "ScanEdgeOfKind", Run: runScanEdgeOfKind},
			{Name: "ScanEdgeOfTarget", Run: runScanEdgeOfTarget},
		},
	}
}

func runInsertEntry(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbInsertEntryParams(v)
	call.Tune(tune, "InsertEntry", &a1)
	collectrecordsdbInsertEntryParams(&out.Given, a1)
	out.Err = qr.InsertEntry(ctx, a1)
	return out
}

func runListEntries(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbListEntriesParams(v)
	call.Tune(tune, "ListEntries", &a1)
	collectrecordsdbListEntriesParams(&out.Given, a1)
	r0, err := qr.ListEntries(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbListEntriesRow)
	return out
}

func runListEntriesOfActor(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbListEntriesOfActorParams(v)
	call.Tune(tune, "ListEntriesOfActor", &a1)
	collectrecordsdbListEntriesOfActorParams(&out.Given, a1)
	r0, err := qr.ListEntriesOfActor(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbListEntriesOfActorRow)
	return out
}

func runListEntriesOfKind(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbListEntriesOfKindParams(v)
	call.Tune(tune, "ListEntriesOfKind", &a1)
	collectrecordsdbListEntriesOfKindParams(&out.Given, a1)
	r0, err := qr.ListEntriesOfKind(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbListEntriesOfKindRow)
	return out
}

func runListEntriesOfTarget(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbListEntriesOfTargetParams(v)
	call.Tune(tune, "ListEntriesOfTarget", &a1)
	collectrecordsdbListEntriesOfTargetParams(&out.Given, a1)
	r0, err := qr.ListEntriesOfTarget(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbListEntriesOfTargetRow)
	return out
}

func makerecordsdbInsertEntryParams(v call.Values) recordsdb.InsertEntryParams {
	var out recordsdb.InsertEntryParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.Topic = v.Text()
	out.Outcome = v.Text()
	out.ActorKind = v.Text()
	out.ActorRef = call.Ptr(v.ID())
	out.OnBehalfRef = call.Ptr(v.ID())
	out.Via = v.Text()
	out.TokenRef = call.Ptr(v.ID())
	out.Operation = call.Ptr(v.Text())
	out.Request = call.Ptr(v.Text())
	out.TargetTopic = v.Text()
	out.TargetID = v.ID()
	out.Facts = []byte(nil)
	out.EntrySum = []byte(nil)
	return out
}

func collectrecordsdbInsertEntryParams(dst *[]string, v recordsdb.InsertEntryParams) {
	collectrecordsdbListEntriesRow(dst, recordsdb.ListEntriesRow{
		OrgID: v.OrgID, ID: v.ID, Topic: v.Topic, Outcome: v.Outcome, ActorKind: v.ActorKind, ActorRef: v.ActorRef, OnBehalfRef: v.OnBehalfRef,
		Via: v.Via, TokenRef: v.TokenRef, Operation: v.Operation, Request: v.Request, TargetTopic: v.TargetTopic, TargetID: v.TargetID,
		Facts: string(v.Facts), EntrySum: v.EntrySum,
	})
}

// collectWho and collectWhat are the parts of an entry that the insert and the reads have in common.
func collectWho(dst *[]string, kind, via string, ref, behalf, token *uuid.UUID) {
	call.Text(dst, kind)
	call.IDPtr(dst, ref)
	call.IDPtr(dst, behalf)
	call.Text(dst, via)
	call.IDPtr(dst, token)
}

func collectWhat(dst *[]string, operation, request *string, topic string, id uuid.UUID) {
	call.TextPtr(dst, operation)
	call.TextPtr(dst, request)
	call.Text(dst, topic)
	call.ID(dst, id)
}

func makerecordsdbListEntriesParams(v call.Values) recordsdb.ListEntriesParams {
	var out recordsdb.ListEntriesParams
	out.OrgID = v.OrgID()
	out.BeforeID = v.ID()
	out.PageSize = int32(100)
	return out
}

func collectrecordsdbListEntriesParams(dst *[]string, v recordsdb.ListEntriesParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.BeforeID)
}

func collectrecordsdbListEntriesRow(dst *[]string, v recordsdb.ListEntriesRow) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.Topic)
	call.Text(dst, v.Outcome)
	collectWho(dst, v.ActorKind, v.Via, v.ActorRef, v.OnBehalfRef, v.TokenRef)
	collectWhat(dst, v.Operation, v.Request, v.TargetTopic, v.TargetID)
	call.Text(dst, v.Facts)
	call.Bytes(dst, v.EntrySum)
}

func makerecordsdbListEntriesOfActorParams(v call.Values) recordsdb.ListEntriesOfActorParams {
	var out recordsdb.ListEntriesOfActorParams
	out.OrgID = v.OrgID()
	out.ActorRef = v.ID()
	out.BeforeID = v.ID()
	out.PageSize = int32(100)
	return out
}

func collectrecordsdbListEntriesOfActorParams(dst *[]string, v recordsdb.ListEntriesOfActorParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ActorRef)
	call.ID(dst, v.BeforeID)
}

// The rows of the four reads have the same columns, so one function reads them all.
func collectrecordsdbListEntriesOfActorRow(dst *[]string, v recordsdb.ListEntriesOfActorRow) {
	collectrecordsdbListEntriesRow(dst, recordsdb.ListEntriesRow(v))
}

func makerecordsdbListEntriesOfKindParams(v call.Values) recordsdb.ListEntriesOfKindParams {
	var out recordsdb.ListEntriesOfKindParams
	out.OrgID = v.OrgID()
	out.Topic = v.Text()
	out.BeforeID = v.ID()
	out.PageSize = int32(100)
	return out
}

func collectrecordsdbListEntriesOfKindParams(dst *[]string, v recordsdb.ListEntriesOfKindParams) {
	call.ID(dst, v.OrgID)
	call.Text(dst, v.Topic)
	call.ID(dst, v.BeforeID)
}

// The rows of the four reads have the same columns, so one function reads them all.
func collectrecordsdbListEntriesOfKindRow(dst *[]string, v recordsdb.ListEntriesOfKindRow) {
	collectrecordsdbListEntriesRow(dst, recordsdb.ListEntriesRow(v))
}

func makerecordsdbListEntriesOfTargetParams(v call.Values) recordsdb.ListEntriesOfTargetParams {
	var out recordsdb.ListEntriesOfTargetParams
	out.OrgID = v.OrgID()
	out.TargetID = v.ID()
	out.BeforeID = v.ID()
	out.PageSize = int32(100)
	return out
}

func collectrecordsdbListEntriesOfTargetParams(dst *[]string, v recordsdb.ListEntriesOfTargetParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.TargetID)
	call.ID(dst, v.BeforeID)
}

// The rows of the four reads have the same columns, so one function reads them all.
func collectrecordsdbListEntriesOfTargetRow(dst *[]string, v recordsdb.ListEntriesOfTargetRow) {
	collectrecordsdbListEntriesRow(dst, recordsdb.ListEntriesRow(v))
}

// runMonthsEnd reads the catalogue, the same whatever the Organization: the suite holds it to returning nothing of one.
func runMonthsEnd(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := []string{v.Text(), "record_entries"}
	call.Tune(tune, "MonthsEnd", &a1)
	call.Texts(&out.Given, a1)
	r0, err := qr.MonthsEnd(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r recordsdb.MonthsEndRow) {
		call.Text(dst, r.TableName)
		call.Text(dst, r.MonthsEnd.UTC().Format(time.RFC3339))
	})
	return out
}

func runGetEntry(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.GetEntryParams{OrgID: v.OrgID(), ID: v.ID()}
	call.Tune(tune, "GetEntry", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.GetEntry(ctx, a1)
	out.Err = err
	if err == nil {
		collectrecordsdbListEntriesRow(&out.Returned, recordsdb.ListEntriesRow(r0))
	}
	return out
}

func runGetPrivate(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.GetPrivateParams{OrgID: v.OrgID(), ID: v.ID()}
	call.Tune(tune, "GetPrivate", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.GetPrivate(ctx, a1)
	out.Err = err
	if err == nil {
		call.IDPtr(&out.Returned, r0.SubjectRef)
		call.Bytes(&out.Returned, r0.FieldsSealed.Bytes())
	}
	return out
}

func runListEntriesOfRequest(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.ListEntriesOfRequestParams{OrgID: v.OrgID(), BeforeID: v.ID(), Request: v.Text(), PageSize: 100}
	call.Tune(tune, "ListEntriesOfRequest", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.BeforeID)
	call.Text(&out.Given, a1.Request)
	r0, err := qr.ListEntriesOfRequest(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r recordsdb.ListEntriesOfRequestRow) {
		collectrecordsdbListEntriesRow(dst, recordsdb.ListEntriesRow(r))
	})
	return out
}

// runScanEdge returns the lowest id and the count of a stretch of the Organization's trail: both are of the bound Organization's rows only.
func runScanEdge(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.ScanEdgeParams{OrgID: v.OrgID(), BeforeID: v.ID(), ScanSize: 100}
	call.Tune(tune, "ScanEdge", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.BeforeID)
	r0, err := qr.ScanEdge(ctx, a1)
	out.Err = err
	if err == nil && r0.Scanned > 0 {
		call.ID(&out.Returned, r0.EdgeID)
	}
	return out
}

// edgeOutcome is the outcome of a scan of a stretch: its lowest id, when it held any entry.
func edgeOutcome(out *call.Outcome, err error, edge uuid.UUID, scanned int32) {
	out.Err = err
	if err == nil && scanned > 0 {
		call.ID(&out.Returned, edge)
	}
}

// runScanEdgeOfActor returns the lowest id and the count of a stretch of one actor's entries: of the bound Organization's rows only.
func runScanEdgeOfActor(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.ScanEdgeOfActorParams{OrgID: v.OrgID(), ActorRef: v.ID(), BeforeID: v.ID(), ScanSize: 100}
	call.Tune(tune, "ScanEdgeOfActor", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ActorRef)
	r0, err := qr.ScanEdgeOfActor(ctx, a1)
	edgeOutcome(&out, err, r0.EdgeID, r0.Scanned)
	return out
}

// runScanEdgeOfKind returns the lowest id and the count of a stretch of one kind's entries: of the bound Organization's rows only.
func runScanEdgeOfKind(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.ScanEdgeOfKindParams{OrgID: v.OrgID(), Topic: v.Text(), BeforeID: v.ID(), ScanSize: 100}
	call.Tune(tune, "ScanEdgeOfKind", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.Text(&out.Given, a1.Topic)
	r0, err := qr.ScanEdgeOfKind(ctx, a1)
	edgeOutcome(&out, err, r0.EdgeID, r0.Scanned)
	return out
}

// runScanEdgeOfTarget returns the lowest id and the count of a stretch of one thing's entries: of the bound Organization's rows only.
func runScanEdgeOfTarget(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.ScanEdgeOfTargetParams{OrgID: v.OrgID(), TargetID: v.ID(), BeforeID: v.ID(), ScanSize: 100}
	call.Tune(tune, "ScanEdgeOfTarget", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.TargetID)
	r0, err := qr.ScanEdgeOfTarget(ctx, a1)
	edgeOutcome(&out, err, r0.EdgeID, r0.Scanned)
	return out
}

// runPlanSetting runs a statement that sets the planner of the transaction: it reads no table and returns nothing of anyone.
func runPlanSetting(run func(ctx context.Context, qr *recordsdb.Queries) error) func(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	return func(ctx context.Context, qr *recordsdb.Queries, _ call.Values, _ call.TuneFunc) call.Outcome {
		return call.Outcome{Err: run(ctx, qr)}
	}
}
