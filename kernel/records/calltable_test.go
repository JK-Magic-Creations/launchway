package records_test

// The call table of the wall suite for the queries of the ledger: tools/walltable writes such a table next to a queries package,
// and the same text is kept here, in a test file, because a kernel package may not import the test helpers from code that ships.
// TestTheCallTableNamesEveryQuery fails when a query is added to the package and not to the table. The rows of the entry
// statements have the same fields, so each is collected as the row of ListEntries.

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
)

// recordsCalls is every query of github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb.
func recordsCalls() call.Table[recordsdb.Queries] {
	return call.Table[recordsdb.Queries]{
		Names: []string{"ChangeEdgesBegunHere", "ChangeNodesBegunHere", "DeleteEdgesBegunHere", "DeleteNodesBegunHere", "EdgesNotAsGiven", "EdgeAtTheCap", "EndChangedEdges", "EndChangedNodes", "EndEdges", "EndNodes", "GetEntry", "GetPrivate", "GraphEdgesBegun", "GraphEdgesEnded", "GraphFrontierIn", "GraphFrontierOut", "GraphInEndedAfter", "GraphInHolding", "GraphProjectsHolding", "GraphNodeAt", "GraphNodeHolding", "GraphNodesBegun", "GraphNodesEnded", "GraphNodesHolding", "GraphOutEndedAfter", "GraphOutHolding", "InsertEdges", "InsertEntry", "InsertNodes", "ListEntries", "ListEntriesOfActor", "ListEntriesOfKind", "ListEntriesOfRequest", "ListEntriesOfTarget", "LiveEdgeIDs", "LiveEdgesFrom", "LiveEdgesTo", "LockNodes", "MissingNodes", "MonthsEnd", "NodesNotAsGiven", "RecreatedNodes", "ReopenEdges", "ValidIndexes", "OpenScope", "LockScope", "ReadScope", "SaveScope", "ListScopesOfSource", "ListEvidenceRange", "InsertEvidence", "UpdateEvidence", "DeleteEvidence", "LockSubjects", "AddSubjects", "ScopeSaysNodes", "DropSubjects", "NodesStillSaidAbout", "GraphFrontierInAmong", "GraphFrontierOutAmong", "GraphInEndedAfterAmong", "GraphInHoldingAmong", "GraphOutEndedAfterAmong", "GraphOutHoldingAmong", "UnfilledEdges", "FillEdgeFarIDs", "ReopenEdgesAtTheCap", "CountScopes", "ForgetClosedScopes"},
		Calls: append(amongCalls(), []call.Call[recordsdb.Queries]{
			{Name: "OpenScope", Run: runOpenScope},
			{Name: "LockScope", Run: runLockScope},
			{Name: "ReadScope", Run: runReadScope},
			{Name: "SaveScope", Run: runSaveScope},
			{Name: "ListScopesOfSource", Run: runListScopesOfSource},
			{Name: "ListEvidenceRange", Run: runListEvidenceRange},
			{Name: "InsertEvidence", Run: runInsertEvidence},
			{Name: "UpdateEvidence", Run: runUpdateEvidence},
			{Name: "DeleteEvidence", Run: runDeleteEvidence},
			{Name: "LockSubjects", Run: runLockSubjects},
			{Name: "AddSubjects", Run: runAddSubjects},
			{Name: "ScopeSaysNodes", Run: runScopeSaysNodes},
			{Name: "DropSubjects", Run: runDropSubjects},
			{Name: "NodesStillSaidAbout", Run: runNodesStillSaidAbout},
			{Name: "ReopenEdgesAtTheCap", Run: runReopenEdgesAtTheCap},
			{Name: "CountScopes", Run: runCountScopes},
			{Name: "ForgetClosedScopes", Run: runForgetClosedScopes},
			{Name: "UnfilledEdges", Run: runUnfilledEdges},
			{Name: "FillEdgeFarIDs", Run: runFillEdgeFarIDs},
			{Name: "ChangeEdgesBegunHere", Run: runChangeEdgesBegunHere},
			{Name: "ChangeNodesBegunHere", Run: runChangeNodesBegunHere},
			{Name: "DeleteEdgesBegunHere", Run: runDeleteEdgesBegunHere},
			{Name: "DeleteNodesBegunHere", Run: runDeleteNodesBegunHere},
			{Name: "EdgesNotAsGiven", Run: runEdgesNotAsGiven},
			{Name: "EdgeAtTheCap", Run: runEdgeAtTheCap},
			{Name: "EndChangedEdges", Run: runEndChangedEdges},
			{Name: "EndChangedNodes", Run: runEndChangedNodes},
			{Name: "EndEdges", Run: runEndEdges},
			{Name: "EndNodes", Run: runEndNodes},
			{Name: "GetEntry", Run: runGetEntry},
			{Name: "GetPrivate", Run: runGetPrivate},
			{Name: "GraphEdgesBegun", Run: runGraphEdgesBegun},
			{Name: "GraphEdgesEnded", Run: runGraphEdgesEnded},
			{Name: "GraphFrontierIn", Run: runGraphFrontierIn},
			{Name: "GraphFrontierOut", Run: runGraphFrontierOut},
			{Name: "GraphInEndedAfter", Run: runGraphInEndedAfter},
			{Name: "GraphInHolding", Run: runGraphInHolding},
			{Name: "GraphProjectsHolding", Run: runGraphProjectsHolding},
			{Name: "GraphNodeAt", Run: runGraphNodeAt},
			{Name: "GraphNodeHolding", Run: runGraphNodeHolding},
			{Name: "GraphNodesBegun", Run: runGraphNodesBegun},
			{Name: "GraphNodesEnded", Run: runGraphNodesEnded},
			{Name: "GraphNodesHolding", Run: runGraphNodesHolding},
			{Name: "GraphOutEndedAfter", Run: runGraphOutEndedAfter},
			{Name: "GraphOutHolding", Run: runGraphOutHolding},
			{Name: "InsertEdges", Run: runInsertEdges},
			{Name: "InsertEntry", Run: runInsertEntry},
			{Name: "InsertNodes", Run: runInsertNodes},
			{Name: "ListEntries", Run: runListEntries},
			{Name: "ListEntriesOfActor", Run: runListEntriesOfActor},
			{Name: "ListEntriesOfKind", Run: runListEntriesOfKind},
			{Name: "ListEntriesOfRequest", Run: runListEntriesOfRequest},
			{Name: "ListEntriesOfTarget", Run: runListEntriesOfTarget},
			{Name: "LiveEdgeIDs", Run: runLiveEdgeIDs},
			{Name: "LiveEdgesFrom", Run: runLiveEdgesFrom},
			{Name: "LiveEdgesTo", Run: runLiveEdgesTo},
			{Name: "LockNodes", Run: runLockNodes},
			{Name: "MissingNodes", Run: runMissingNodes},
			{Name: "MonthsEnd", Run: runMonthsEnd},
			{Name: "NodesNotAsGiven", Run: runNodesNotAsGiven},
			{Name: "RecreatedNodes", Run: runRecreatedNodes},
			{Name: "ReopenEdges", Run: runReopenEdges},
			{Name: "ValidIndexes", Run: runValidIndexes},
		}...),
	}
}

func runChangeEdgesBegunHere(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.ChangeEdgesBegunHereParams{OrgID: v.OrgID()} // the arrays are the Tune function's
	call.Tune(tune, "ChangeEdgesBegunHere", &a1)
	collectrecordsdbChangeEdgesBegunHereParams(&out.Given, a1)
	r0, err := qr.ChangeEdgesBegunHere(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runChangeNodesBegunHere(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.ChangeNodesBegunHereParams{OrgID: v.OrgID()} // the arrays are the Tune function's
	call.Tune(tune, "ChangeNodesBegunHere", &a1)
	collectrecordsdbChangeNodesBegunHereParams(&out.Given, a1)
	r0, err := qr.ChangeNodesBegunHere(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runDeleteEdgesBegunHere(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbDeleteEdgesBegunHereParams(v)
	call.Tune(tune, "DeleteEdgesBegunHere", &a1)
	collectrecordsdbDeleteEdgesBegunHereParams(&out.Given, a1)
	r0, err := qr.DeleteEdgesBegunHere(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runDeleteNodesBegunHere(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbDeleteNodesBegunHereParams(v)
	call.Tune(tune, "DeleteNodesBegunHere", &a1)
	collectrecordsdbDeleteNodesBegunHereParams(&out.Given, a1)
	r0, err := qr.DeleteNodesBegunHere(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runEndChangedEdges(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.EndChangedEdgesParams{OrgID: v.OrgID()} // the arrays are the Tune function's
	call.Tune(tune, "EndChangedEdges", &a1)
	collectrecordsdbEndChangedEdgesParams(&out.Given, a1)
	r0, err := qr.EndChangedEdges(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runEndChangedNodes(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.EndChangedNodesParams{OrgID: v.OrgID()} // the arrays are the Tune function's
	call.Tune(tune, "EndChangedNodes", &a1)
	collectrecordsdbEndChangedNodesParams(&out.Given, a1)
	r0, err := qr.EndChangedNodes(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runEndEdges(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbEndEdgesParams(v)
	call.Tune(tune, "EndEdges", &a1)
	collectrecordsdbEndEdgesParams(&out.Given, a1)
	r0, err := qr.EndEdges(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runEndNodes(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbEndNodesParams(v)
	call.Tune(tune, "EndNodes", &a1)
	collectrecordsdbEndNodesParams(&out.Given, a1)
	r0, err := qr.EndNodes(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runGetEntry(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbGetEntryParams(v)
	call.Tune(tune, "GetEntry", &a1)
	collectrecordsdbGetEntryParams(&out.Given, a1)
	r0, err := qr.GetEntry(ctx, a1)
	out.Err = err
	collectrecordsdbGetEntryRow(&out.Returned, r0)
	return out
}

func runGetPrivate(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbGetPrivateParams(v)
	call.Tune(tune, "GetPrivate", &a1)
	collectrecordsdbGetPrivateParams(&out.Given, a1)
	r0, err := qr.GetPrivate(ctx, a1)
	out.Err = err
	collectrecordsdbGetPrivateRow(&out.Returned, r0)
	return out
}

func runGraphEdgesBegun(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbGraphEdgesBegunParams(v)
	call.Tune(tune, "GraphEdgesBegun", &a1)
	collectrecordsdbGraphEdgesBegunParams(&out.Given, a1)
	r0, err := qr.GraphEdgesBegun(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbGraphEdgesBegunRow)
	return out
}

func runGraphEdgesEnded(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbGraphEdgesEndedParams(v)
	call.Tune(tune, "GraphEdgesEnded", &a1)
	collectrecordsdbGraphEdgesEndedParams(&out.Given, a1)
	r0, err := qr.GraphEdgesEnded(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbGraphEdgesEndedRow)
	return out
}

func runGraphFrontierIn(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbGraphFrontierInParams(v)
	call.Tune(tune, "GraphFrontierIn", &a1)
	collectrecordsdbGraphFrontierInParams(&out.Given, a1)
	r0, err := qr.GraphFrontierIn(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbGraphFrontierInRow)
	return out
}

func runGraphFrontierOut(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbGraphFrontierOutParams(v)
	call.Tune(tune, "GraphFrontierOut", &a1)
	collectrecordsdbGraphFrontierOutParams(&out.Given, a1)
	r0, err := qr.GraphFrontierOut(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbGraphFrontierOutRow)
	return out
}

func runGraphInEndedAfter(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbGraphInEndedAfterParams(v)
	call.Tune(tune, "GraphInEndedAfter", &a1)
	collectrecordsdbGraphInEndedAfterParams(&out.Given, a1)
	r0, err := qr.GraphInEndedAfter(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbGraphInEndedAfterRow)
	return out
}

func runGraphInHolding(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbGraphInHoldingParams(v)
	call.Tune(tune, "GraphInHolding", &a1)
	collectrecordsdbGraphInHoldingParams(&out.Given, a1)
	r0, err := qr.GraphInHolding(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbGraphInHoldingRow)
	return out
}

func runGraphNodeAt(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbGraphNodeAtParams(v)
	call.Tune(tune, "GraphNodeAt", &a1)
	collectrecordsdbGraphNodeAtParams(&out.Given, a1)
	r0, err := qr.GraphNodeAt(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbGraphNodeAtRow)
	return out
}

func runGraphNodeHolding(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbGraphNodeHoldingParams(v)
	call.Tune(tune, "GraphNodeHolding", &a1)
	collectrecordsdbGraphNodeHoldingParams(&out.Given, a1)
	r0, err := qr.GraphNodeHolding(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbGraphNodeHoldingRow)
	return out
}

func runGraphNodesBegun(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbGraphNodesBegunParams(v)
	call.Tune(tune, "GraphNodesBegun", &a1)
	collectrecordsdbGraphNodesBegunParams(&out.Given, a1)
	r0, err := qr.GraphNodesBegun(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbGraphNodesBegunRow)
	return out
}

func runGraphNodesEnded(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbGraphNodesEndedParams(v)
	call.Tune(tune, "GraphNodesEnded", &a1)
	collectrecordsdbGraphNodesEndedParams(&out.Given, a1)
	r0, err := qr.GraphNodesEnded(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbGraphNodesEndedRow)
	return out
}

func runGraphOutEndedAfter(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbGraphOutEndedAfterParams(v)
	call.Tune(tune, "GraphOutEndedAfter", &a1)
	collectrecordsdbGraphOutEndedAfterParams(&out.Given, a1)
	r0, err := qr.GraphOutEndedAfter(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbGraphOutEndedAfterRow)
	return out
}

func runGraphOutHolding(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbGraphOutHoldingParams(v)
	call.Tune(tune, "GraphOutHolding", &a1)
	collectrecordsdbGraphOutHoldingParams(&out.Given, a1)
	r0, err := qr.GraphOutHolding(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbGraphOutHoldingRow)
	return out
}

func runInsertEdges(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.InsertEdgesParams{OrgID: v.OrgID()} // the arrays are the Tune function's
	call.Tune(tune, "InsertEdges", &a1)
	collectrecordsdbInsertEdgesParams(&out.Given, a1)
	r0, err := qr.InsertEdges(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runInsertEntry(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbInsertEntryParams(v)
	call.Tune(tune, "InsertEntry", &a1)
	collectrecordsdbInsertEntryParams(&out.Given, a1)
	out.Err = qr.InsertEntry(ctx, a1)
	return out
}

func runInsertNodes(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.InsertNodesParams{OrgID: v.OrgID()} // the arrays are the Tune function's
	call.Tune(tune, "InsertNodes", &a1)
	collectrecordsdbInsertNodesParams(&out.Given, a1)
	r0, err := qr.InsertNodes(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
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

func runListEntriesOfRequest(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbListEntriesOfRequestParams(v)
	call.Tune(tune, "ListEntriesOfRequest", &a1)
	collectrecordsdbListEntriesOfRequestParams(&out.Given, a1)
	r0, err := qr.ListEntriesOfRequest(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbListEntriesOfRequestRow)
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

func runLiveEdgeIDs(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbLiveEdgeIDsParams(v)
	call.Tune(tune, "LiveEdgeIDs", &a1)
	collectrecordsdbLiveEdgeIDsParams(&out.Given, a1)
	r0, err := qr.LiveEdgeIDs(ctx, a1)
	out.Err = err
	call.IDs(&out.Returned, r0)
	return out
}

func runLiveEdgesFrom(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbLiveEdgesFromParams(v)
	call.Tune(tune, "LiveEdgesFrom", &a1)
	collectrecordsdbLiveEdgesFromParams(&out.Given, a1)
	r0, err := qr.LiveEdgesFrom(ctx, a1)
	out.Err = err
	call.IDs(&out.Returned, r0)
	return out
}

func runLiveEdgesTo(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbLiveEdgesToParams(v)
	call.Tune(tune, "LiveEdgesTo", &a1)
	collectrecordsdbLiveEdgesToParams(&out.Given, a1)
	r0, err := qr.LiveEdgesTo(ctx, a1)
	out.Err = err
	call.IDs(&out.Returned, r0)
	return out
}

func runMissingNodes(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makerecordsdbMissingNodesParams(v)
	call.Tune(tune, "MissingNodes", &a1)
	collectrecordsdbMissingNodesParams(&out.Given, a1)
	r0, err := qr.MissingNodes(ctx, a1)
	out.Err = err
	call.IDs(&out.Returned, r0)
	return out
}

func runMonthsEnd(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.Texts()
	call.Tune(tune, "MonthsEnd", &a1)
	call.Texts(&out.Given, a1)
	r0, err := qr.MonthsEnd(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collectrecordsdbMonthsEndRow)
	return out
}

func runValidIndexes(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := v.Texts()
	call.Tune(tune, "ValidIndexes", &a1)
	call.Texts(&out.Given, a1)
	r0, err := qr.ValidIndexes(ctx, a1)
	out.Err = err
	call.Texts(&out.Returned, r0)
	return out
}

func collectrecordsdbChangeEdgesBegunHereParams(dst *[]string, v recordsdb.ChangeEdgesBegunHereParams) {
	call.ID(dst, v.OrgID)
	call.Text(dst, v.Writer)
	call.Text(dst, v.Request)
	call.IDs(dst, v.FromIds)
	call.Texts(dst, v.Kinds)
	call.IDs(dst, v.ToIds)
	call.Texts(dst, v.Hows)
}

func collectrecordsdbChangeNodesBegunHereParams(dst *[]string, v recordsdb.ChangeNodesBegunHereParams) {
	call.ID(dst, v.OrgID)
	call.Text(dst, v.Writer)
	call.Text(dst, v.Request)
	call.IDs(dst, v.NodeIds)
	call.Texts(dst, v.Hows)
}

func makerecordsdbDeleteEdgesBegunHereParams(v call.Values) recordsdb.DeleteEdgesBegunHereParams {
	var out recordsdb.DeleteEdgesBegunHereParams
	out.OrgID = v.OrgID()
	out.Ids = v.IDs()
	out.Writer = v.Text()
	out.Request = v.Text()
	return out
}

func collectrecordsdbDeleteEdgesBegunHereParams(dst *[]string, v recordsdb.DeleteEdgesBegunHereParams) {
	call.ID(dst, v.OrgID)
	call.IDs(dst, v.Ids)
	call.Text(dst, v.Writer)
	call.Text(dst, v.Request)
}

func makerecordsdbDeleteNodesBegunHereParams(v call.Values) recordsdb.DeleteNodesBegunHereParams {
	var out recordsdb.DeleteNodesBegunHereParams
	out.OrgID = v.OrgID()
	out.NodeIds = v.IDs()
	out.Writer = v.Text()
	out.Request = v.Text()
	return out
}

func collectrecordsdbDeleteNodesBegunHereParams(dst *[]string, v recordsdb.DeleteNodesBegunHereParams) {
	call.ID(dst, v.OrgID)
	call.IDs(dst, v.NodeIds)
	call.Text(dst, v.Writer)
	call.Text(dst, v.Request)
}

func collectrecordsdbEndChangedEdgesParams(dst *[]string, v recordsdb.EndChangedEdgesParams) {
	call.Text(dst, v.Request)
	call.ID(dst, v.OrgID)
	call.IDs(dst, v.FromIds)
	call.Texts(dst, v.Kinds)
	call.IDs(dst, v.ToIds)
	call.Texts(dst, v.Hows)
	call.Text(dst, v.Writer)
}

func collectrecordsdbEndChangedNodesParams(dst *[]string, v recordsdb.EndChangedNodesParams) {
	call.Text(dst, v.Request)
	call.ID(dst, v.OrgID)
	call.IDs(dst, v.NodeIds)
	call.Texts(dst, v.Hows)
	call.Text(dst, v.Writer)
}

func makerecordsdbEndEdgesParams(v call.Values) recordsdb.EndEdgesParams {
	var out recordsdb.EndEdgesParams
	out.Request = v.Text()
	out.OrgID = v.OrgID()
	out.Ids = v.IDs()
	return out
}

func collectrecordsdbEndEdgesParams(dst *[]string, v recordsdb.EndEdgesParams) {
	call.Text(dst, v.Request)
	call.ID(dst, v.OrgID)
	call.IDs(dst, v.Ids)
}

func makerecordsdbEndNodesParams(v call.Values) recordsdb.EndNodesParams {
	var out recordsdb.EndNodesParams
	out.Request = v.Text()
	out.OrgID = v.OrgID()
	out.NodeIds = v.IDs()
	return out
}

func collectrecordsdbEndNodesParams(dst *[]string, v recordsdb.EndNodesParams) {
	call.Text(dst, v.Request)
	call.ID(dst, v.OrgID)
	call.IDs(dst, v.NodeIds)
}

func makerecordsdbGetEntryParams(v call.Values) recordsdb.GetEntryParams {
	var out recordsdb.GetEntryParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectrecordsdbGetEntryParams(dst *[]string, v recordsdb.GetEntryParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectrecordsdbGetEntryRow(dst *[]string, v recordsdb.GetEntryRow) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.Topic)
	call.Text(dst, v.Outcome)
	call.Text(dst, v.ActorKind)
	call.IDPtr(dst, v.ActorRef)
	call.IDPtr(dst, v.OnBehalfRef)
	call.Text(dst, v.Via)
	call.IDPtr(dst, v.TokenRef)
	call.TextPtr(dst, v.Operation)
	call.TextPtr(dst, v.Request)
	call.Text(dst, v.TargetTopic)
	call.ID(dst, v.TargetID)
	call.Text(dst, v.Facts)
	call.Bytes(dst, v.PrivateCommit)
	call.Bytes(dst, v.EntrySum)
}

func makerecordsdbGetPrivateParams(v call.Values) recordsdb.GetPrivateParams {
	var out recordsdb.GetPrivateParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collectrecordsdbGetPrivateParams(dst *[]string, v recordsdb.GetPrivateParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collectrecordsdbGetPrivateRow(dst *[]string, v recordsdb.GetPrivateRow) {
	call.IDPtr(dst, v.SubjectRef)
}

func makerecordsdbGraphEdgesBegunParams(v call.Values) recordsdb.GraphEdgesBegunParams {
	var out recordsdb.GraphEdgesBegunParams
	out.OrgID = v.OrgID()
	out.AfterID = v.ID()
	out.PageSize = int32(100)
	return out
}

func collectrecordsdbGraphEdgesBegunParams(dst *[]string, v recordsdb.GraphEdgesBegunParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.AfterID)
}

func collectrecordsdbGraphEdgesBegunRow(dst *[]string, v recordsdb.GraphEdgesBegunRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
	call.ID(dst, v.FromID)
	call.ID(dst, v.ToID)
	call.Text(dst, v.Props)
	call.Text(dst, v.How)
	call.Text(dst, v.Writer)
	call.Text(dst, v.Operation)
	call.Text(dst, v.Request)
	call.TextPtr(dst, v.EndedRequest)
}

func makerecordsdbGraphEdgesEndedParams(v call.Values) recordsdb.GraphEdgesEndedParams {
	return recordsdb.GraphEdgesEndedParams(makerecordsdbGraphEdgesBegunParams(v))
}

func collectrecordsdbGraphEdgesEndedParams(dst *[]string, v recordsdb.GraphEdgesEndedParams) {
	collectrecordsdbGraphEdgesBegunParams(dst, recordsdb.GraphEdgesBegunParams(v))
}

func collectrecordsdbGraphEdgesEndedRow(dst *[]string, v recordsdb.GraphEdgesEndedRow) {
	collectrecordsdbGraphEdgesBegunRow(dst, recordsdb.GraphEdgesBegunRow(v))
}

func makerecordsdbGraphFrontierInParams(v call.Values) recordsdb.GraphFrontierInParams {
	var out recordsdb.GraphFrontierInParams
	out.NodeIds = v.IDs()
	out.Kinds = v.Texts()
	out.OrgID = v.OrgID()
	out.Most = int32(100)
	return out
}

func collectrecordsdbGraphFrontierInParams(dst *[]string, v recordsdb.GraphFrontierInParams) {
	call.IDs(dst, v.NodeIds)
	call.Texts(dst, v.Kinds)
	call.ID(dst, v.OrgID)
}

func collectrecordsdbGraphFrontierInRow(dst *[]string, v recordsdb.GraphFrontierInRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.KindName)
	call.ID(dst, v.FromID)
	call.ID(dst, v.ToID)
	call.Text(dst, v.Props)
	call.Text(dst, v.How)
	call.Text(dst, v.Writer)
	call.Text(dst, v.Operation)
	call.Text(dst, v.Request)
	call.TextPtr(dst, v.EndedRequest)
	call.Text(dst, v.EndKind)
	call.Text(dst, v.EndKey)
}

func makerecordsdbGraphFrontierOutParams(v call.Values) recordsdb.GraphFrontierOutParams {
	return recordsdb.GraphFrontierOutParams(makerecordsdbGraphFrontierInParams(v))
}

func collectrecordsdbGraphFrontierOutParams(dst *[]string, v recordsdb.GraphFrontierOutParams) {
	collectrecordsdbGraphFrontierInParams(dst, recordsdb.GraphFrontierInParams(v))
}

func collectrecordsdbGraphFrontierOutRow(dst *[]string, v recordsdb.GraphFrontierOutRow) {
	collectrecordsdbGraphFrontierInRow(dst, recordsdb.GraphFrontierInRow(v))
}

func makerecordsdbGraphInEndedAfterParams(v call.Values) recordsdb.GraphInEndedAfterParams {
	var out recordsdb.GraphInEndedAfterParams
	out.OrgID = v.OrgID()
	out.NodeID = v.ID()
	out.Kind = v.Text()
	out.AfterID = v.ID()
	out.PageSize = int32(100)
	return out
}

func collectrecordsdbGraphInEndedAfterParams(dst *[]string, v recordsdb.GraphInEndedAfterParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.NodeID)
	call.Text(dst, v.Kind)
	call.ID(dst, v.AfterID)
}

func collectrecordsdbGraphInEndedAfterRow(dst *[]string, v recordsdb.GraphInEndedAfterRow) {
	collectrecordsdbGraphFrontierInRow(dst, recordsdb.GraphFrontierInRow(v))
}

func makerecordsdbGraphInHoldingParams(v call.Values) recordsdb.GraphInHoldingParams {
	var out recordsdb.GraphInHoldingParams
	out.OrgID = v.OrgID()
	out.NodeID = v.ID()
	out.Kind = v.Text()
	out.AfterID = v.ID()
	out.PageSize = int32(100)
	return out
}

func collectrecordsdbGraphInHoldingParams(dst *[]string, v recordsdb.GraphInHoldingParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.NodeID)
	call.Text(dst, v.Kind)
	call.ID(dst, v.AfterID)
}

func collectrecordsdbGraphInHoldingRow(dst *[]string, v recordsdb.GraphInHoldingRow) {
	collectrecordsdbGraphFrontierInRow(dst, recordsdb.GraphFrontierInRow(v))
}

func makerecordsdbGraphNodeAtParams(v call.Values) recordsdb.GraphNodeAtParams {
	var out recordsdb.GraphNodeAtParams
	out.OrgID = v.OrgID()
	out.NodeID = v.ID()
	return out
}

func collectrecordsdbGraphNodeAtParams(dst *[]string, v recordsdb.GraphNodeAtParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.NodeID)
}

func collectrecordsdbGraphNodeAtRow(dst *[]string, v recordsdb.GraphNodeAtRow) {
	call.ID(dst, v.NodeID)
	call.Text(dst, v.KindName)
	call.Text(dst, v.Key)
	call.Text(dst, v.Props)
	call.Text(dst, v.How)
	call.Text(dst, v.Writer)
	call.Text(dst, v.Operation)
	call.Text(dst, v.Request)
	call.TextPtr(dst, v.EndedRequest)
}

func makerecordsdbGraphNodeHoldingParams(v call.Values) recordsdb.GraphNodeHoldingParams {
	var out recordsdb.GraphNodeHoldingParams
	out.OrgID = v.OrgID()
	out.NodeID = v.ID()
	return out
}

func collectrecordsdbGraphNodeHoldingParams(dst *[]string, v recordsdb.GraphNodeHoldingParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.NodeID)
}

func collectrecordsdbGraphNodeHoldingRow(dst *[]string, v recordsdb.GraphNodeHoldingRow) {
	collectrecordsdbGraphNodeAtRow(dst, recordsdb.GraphNodeAtRow(v))
}

func makerecordsdbGraphNodesBegunParams(v call.Values) recordsdb.GraphNodesBegunParams {
	return recordsdb.GraphNodesBegunParams(makerecordsdbGraphEdgesBegunParams(v))
}

func collectrecordsdbGraphNodesBegunParams(dst *[]string, v recordsdb.GraphNodesBegunParams) {
	collectrecordsdbGraphEdgesBegunParams(dst, recordsdb.GraphEdgesBegunParams(v))
}

func collectrecordsdbGraphNodesBegunRow(dst *[]string, v recordsdb.GraphNodesBegunRow) {
	call.ID(dst, v.ID)
	call.ID(dst, v.NodeID)
	for _, text := range []string{v.KindName, v.Key, v.Props, v.How, v.Writer, v.Operation, v.Request} {
		call.Text(dst, text)
	}
	call.TextPtr(dst, v.EndedRequest)
}

func makerecordsdbGraphNodesEndedParams(v call.Values) recordsdb.GraphNodesEndedParams {
	return recordsdb.GraphNodesEndedParams(makerecordsdbGraphEdgesBegunParams(v))
}

func collectrecordsdbGraphNodesEndedParams(dst *[]string, v recordsdb.GraphNodesEndedParams) {
	collectrecordsdbGraphEdgesBegunParams(dst, recordsdb.GraphEdgesBegunParams(v))
}

func collectrecordsdbGraphNodesEndedRow(dst *[]string, v recordsdb.GraphNodesEndedRow) {
	collectrecordsdbGraphNodesBegunRow(dst, recordsdb.GraphNodesBegunRow(v))
}

func makerecordsdbGraphOutEndedAfterParams(v call.Values) recordsdb.GraphOutEndedAfterParams {
	return recordsdb.GraphOutEndedAfterParams(makerecordsdbGraphInEndedAfterParams(v))
}

func collectrecordsdbGraphOutEndedAfterParams(dst *[]string, v recordsdb.GraphOutEndedAfterParams) {
	collectrecordsdbGraphInEndedAfterParams(dst, recordsdb.GraphInEndedAfterParams(v))
}

func collectrecordsdbGraphOutEndedAfterRow(dst *[]string, v recordsdb.GraphOutEndedAfterRow) {
	collectrecordsdbGraphFrontierInRow(dst, recordsdb.GraphFrontierInRow(v))
}

func makerecordsdbGraphOutHoldingParams(v call.Values) recordsdb.GraphOutHoldingParams {
	return recordsdb.GraphOutHoldingParams(makerecordsdbGraphInHoldingParams(v))
}

func collectrecordsdbGraphOutHoldingParams(dst *[]string, v recordsdb.GraphOutHoldingParams) {
	collectrecordsdbGraphInHoldingParams(dst, recordsdb.GraphInHoldingParams(v))
}

func collectrecordsdbGraphOutHoldingRow(dst *[]string, v recordsdb.GraphOutHoldingRow) {
	collectrecordsdbGraphFrontierInRow(dst, recordsdb.GraphFrontierInRow(v))
}

func collectrecordsdbInsertEdgesParams(dst *[]string, v recordsdb.InsertEdgesParams) {
	call.ID(dst, v.OrgID)
	call.Text(dst, v.Writer)
	call.Text(dst, v.Operation)
	call.Text(dst, v.Request)
	call.IDs(dst, v.Ids)
	call.IDs(dst, v.FromIds)
	call.Texts(dst, v.Kinds)
	call.IDs(dst, v.ToIds)
	call.Texts(dst, v.Hows)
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
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.Topic)
	call.Text(dst, v.Outcome)
	call.Text(dst, v.ActorKind)
	call.IDPtr(dst, v.ActorRef)
	call.IDPtr(dst, v.OnBehalfRef)
	call.Text(dst, v.Via)
	call.IDPtr(dst, v.TokenRef)
	call.TextPtr(dst, v.Operation)
	call.TextPtr(dst, v.Request)
	call.Text(dst, v.TargetTopic)
	call.ID(dst, v.TargetID)
	call.Bytes(dst, v.Facts)
	call.Bytes(dst, v.EntrySum)
}

func collectrecordsdbInsertNodesParams(dst *[]string, v recordsdb.InsertNodesParams) {
	call.ID(dst, v.OrgID)
	call.Text(dst, v.Writer)
	call.Text(dst, v.Operation)
	call.Text(dst, v.Request)
	call.IDs(dst, v.Ids)
	call.IDs(dst, v.NodeIds)
	call.Texts(dst, v.Kinds)
	call.Texts(dst, v.Keys)
	call.Texts(dst, v.Hows)
}

func makerecordsdbListEntriesParams(v call.Values) recordsdb.ListEntriesParams {
	var out recordsdb.ListEntriesParams
	out.OrgID = v.OrgID()
	out.CursorID = v.ID()
	out.PageSize = int32(100)
	return out
}

func collectrecordsdbListEntriesParams(dst *[]string, v recordsdb.ListEntriesParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.CursorID)
}

func collectrecordsdbListEntriesRow(dst *[]string, v recordsdb.ListEntriesRow) {
	collectrecordsdbGetEntryRow(dst, recordsdb.GetEntryRow(v))
}

func makerecordsdbListEntriesOfActorParams(v call.Values) recordsdb.ListEntriesOfActorParams {
	var out recordsdb.ListEntriesOfActorParams
	out.OrgID = v.OrgID()
	out.ActorRef = v.ID()
	out.CursorID = v.ID()
	out.PageSize = int32(100)
	return out
}

func collectrecordsdbListEntriesOfActorParams(dst *[]string, v recordsdb.ListEntriesOfActorParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ActorRef)
	call.ID(dst, v.CursorID)
}

func collectrecordsdbListEntriesOfActorRow(dst *[]string, v recordsdb.ListEntriesOfActorRow) {
	collectrecordsdbGetEntryRow(dst, recordsdb.GetEntryRow(v))
}

func makerecordsdbListEntriesOfKindParams(v call.Values) recordsdb.ListEntriesOfKindParams {
	var out recordsdb.ListEntriesOfKindParams
	out.OrgID = v.OrgID()
	out.Topic = v.Text()
	out.CursorID = v.ID()
	out.PageSize = int32(100)
	return out
}

func collectrecordsdbListEntriesOfKindParams(dst *[]string, v recordsdb.ListEntriesOfKindParams) {
	call.ID(dst, v.OrgID)
	call.Text(dst, v.Topic)
	call.ID(dst, v.CursorID)
}

func collectrecordsdbListEntriesOfKindRow(dst *[]string, v recordsdb.ListEntriesOfKindRow) {
	collectrecordsdbGetEntryRow(dst, recordsdb.GetEntryRow(v))
}

func makerecordsdbListEntriesOfRequestParams(v call.Values) recordsdb.ListEntriesOfRequestParams {
	var out recordsdb.ListEntriesOfRequestParams
	out.OrgID = v.OrgID()
	out.Request = v.Text()
	out.CursorID = v.ID()
	out.PageSize = int32(100)
	return out
}

func collectrecordsdbListEntriesOfRequestParams(dst *[]string, v recordsdb.ListEntriesOfRequestParams) {
	call.ID(dst, v.OrgID)
	call.Text(dst, v.Request)
	call.ID(dst, v.CursorID)
}

func collectrecordsdbListEntriesOfRequestRow(dst *[]string, v recordsdb.ListEntriesOfRequestRow) {
	collectrecordsdbGetEntryRow(dst, recordsdb.GetEntryRow(v))
}

func makerecordsdbListEntriesOfTargetParams(v call.Values) recordsdb.ListEntriesOfTargetParams {
	var out recordsdb.ListEntriesOfTargetParams
	out.OrgID = v.OrgID()
	out.TargetID = v.ID()
	out.CursorID = v.ID()
	out.PageSize = int32(100)
	return out
}

func collectrecordsdbListEntriesOfTargetParams(dst *[]string, v recordsdb.ListEntriesOfTargetParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.TargetID)
	call.ID(dst, v.CursorID)
}

func collectrecordsdbListEntriesOfTargetRow(dst *[]string, v recordsdb.ListEntriesOfTargetRow) {
	collectrecordsdbGetEntryRow(dst, recordsdb.GetEntryRow(v))
}

func makerecordsdbLiveEdgeIDsParams(v call.Values) recordsdb.LiveEdgeIDsParams {
	var out recordsdb.LiveEdgeIDsParams
	out.FromIds = v.IDs()
	out.Kinds = v.Texts()
	out.ToIds = v.IDs()
	out.OrgID = v.OrgID()
	return out
}

func collectrecordsdbLiveEdgeIDsParams(dst *[]string, v recordsdb.LiveEdgeIDsParams) {
	call.IDs(dst, v.FromIds)
	call.Texts(dst, v.Kinds)
	call.IDs(dst, v.ToIds)
	call.ID(dst, v.OrgID)
}

func makerecordsdbLiveEdgesFromParams(v call.Values) recordsdb.LiveEdgesFromParams {
	var out recordsdb.LiveEdgesFromParams
	out.NodeIds = v.IDs()
	out.Kinds = v.Texts()
	out.OrgID = v.OrgID()
	out.Most = int32(100)
	return out
}

func collectrecordsdbLiveEdgesFromParams(dst *[]string, v recordsdb.LiveEdgesFromParams) {
	call.IDs(dst, v.NodeIds)
	call.Texts(dst, v.Kinds)
	call.ID(dst, v.OrgID)
}

func makerecordsdbLiveEdgesToParams(v call.Values) recordsdb.LiveEdgesToParams {
	return recordsdb.LiveEdgesToParams(makerecordsdbLiveEdgesFromParams(v))
}

func collectrecordsdbLiveEdgesToParams(dst *[]string, v recordsdb.LiveEdgesToParams) {
	collectrecordsdbLiveEdgesFromParams(dst, recordsdb.LiveEdgesFromParams(v))
}

func makerecordsdbMissingNodesParams(v call.Values) recordsdb.MissingNodesParams {
	var out recordsdb.MissingNodesParams
	out.NodeIds = v.IDs()
	out.OrgID = v.OrgID()
	return out
}

func collectrecordsdbMissingNodesParams(dst *[]string, v recordsdb.MissingNodesParams) {
	call.IDs(dst, v.NodeIds)
	call.ID(dst, v.OrgID)
}

func collectrecordsdbMonthsEndRow(dst *[]string, v recordsdb.MonthsEndRow) {
	call.Text(dst, v.TableName)
}

func runEdgeAtTheCap(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.EdgeAtTheCapParams{OrgID: v.OrgID(), Most: 1000} // the arrays are the Tune function's
	call.Tune(tune, "EdgeAtTheCap", &a1)
	call.IDs(&out.Given, a1.FromIds)
	call.Texts(&out.Given, a1.Kinds)
	call.IDs(&out.Given, a1.ToIds)
	r0, err := qr.EdgeAtTheCap(ctx, a1)
	out.Err = err
	call.Texts(&out.Returned, r0)
	return out
}

func runGraphNodesHolding(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.GraphNodesHoldingParams{OrgID: v.OrgID()} // the ids are the Tune function's
	call.Tune(tune, "GraphNodesHolding", &a1)
	call.IDs(&out.Given, a1.NodeIds)
	r0, err := qr.GraphNodesHolding(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r recordsdb.GraphNodesHoldingRow) {
		call.ID(dst, r.NodeID)
		call.Text(dst, r.KindName)
		call.Text(dst, r.Key)
		call.Text(dst, r.Props)
	})
	return out
}

func runRecreatedNodes(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.RecreatedNodesParams{OrgID: v.OrgID()} // the ids are the Tune function's
	call.Tune(tune, "RecreatedNodes", &a1)
	call.IDs(&out.Given, a1.NodeIds)
	r0, err := qr.RecreatedNodes(ctx, a1)
	out.Err = err
	call.IDs(&out.Returned, r0)
	return out
}

func runReopenEdges(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.ReopenEdgesParams{OrgID: v.OrgID(), GapSeconds: 60} // the arrays are the Tune function's
	call.Tune(tune, "ReopenEdges", &a1)
	call.IDs(&out.Given, a1.FromIds)
	call.Texts(&out.Given, a1.Kinds)
	call.IDs(&out.Given, a1.ToIds)
	call.Texts(&out.Given, a1.Hows)
	r0, err := qr.ReopenEdges(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runLockNodes(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.LockNodesParams{OrgID: v.OrgID()} // the ids are the Tune function's
	call.Tune(tune, "LockNodes", &a1)
	call.IDs(&out.Given, a1.NodeIds)
	r0, err := qr.LockNodes(ctx, a1)
	out.Err = err
	call.IDs(&out.Returned, r0)
	return out
}

func runNodesNotAsGiven(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.NodesNotAsGivenParams{OrgID: v.OrgID()} // the arrays are the Tune function's
	call.Tune(tune, "NodesNotAsGiven", &a1)
	call.IDs(&out.Given, a1.NodeIds)
	call.Texts(&out.Given, a1.Hows)
	r0, err := qr.NodesNotAsGiven(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r recordsdb.NodesNotAsGivenRow) {
		call.IDs(dst, []uuid.UUID{r.NodeID})
	})
	return out
}

func runEdgesNotAsGiven(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.EdgesNotAsGivenParams{OrgID: v.OrgID()} // the arrays are the Tune function's
	call.Tune(tune, "EdgesNotAsGiven", &a1)
	call.IDs(&out.Given, a1.FromIds)
	call.Texts(&out.Given, a1.Kinds)
	call.IDs(&out.Given, a1.ToIds)
	call.Texts(&out.Given, a1.Hows)
	r0, err := qr.EdgesNotAsGiven(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = int64(len(r0)), true
	return out
}

func runGraphProjectsHolding(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.GraphProjectsHoldingParams{OrgID: v.OrgID(), AfterID: uuid.Nil, PageSize: 100}
	call.Tune(tune, "GraphProjectsHolding", &a1)
	r0, err := qr.GraphProjectsHolding(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r recordsdb.GraphProjectsHoldingRow) {
		call.IDs(dst, []uuid.UUID{r.NodeID})
		call.Texts(dst, []string{r.Key})
	})
	return out
}

func runOpenScope(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.OpenScopeParams{OrgID: v.OrgID()} // the rest is the Tune function's
	call.Tune(tune, "OpenScope", &a1)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.OpenScope(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runLockScope(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.LockScopeParams{OrgID: v.OrgID()}
	call.Tune(tune, "LockScope", &a1)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.LockScope(ctx, a1)
	if out.Err = err; err == nil {
		call.Texts(&out.Returned, []string{r0.RunCommit, r0.Failure})
	}
	return out
}

func runReadScope(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.ReadScopeParams{OrgID: v.OrgID()}
	call.Tune(tune, "ReadScope", &a1)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.ReadScope(ctx, a1)
	out.Err = err
	if err == nil {
		call.Text(&out.Returned, r0.DoneCommit)
	}
	return out
}

func runSaveScope(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.SaveScopeParams{OrgID: v.OrgID()}
	call.Tune(tune, "SaveScope", &a1)
	call.ID(&out.Given, a1.ID)
	call.Text(&out.Given, a1.RunCommit)
	out.Err = qr.SaveScope(ctx, a1)
	return out
}

func runListScopesOfSource(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.ListScopesOfSourceParams{OrgID: v.OrgID()}
	call.Tune(tune, "ListScopesOfSource", &a1)
	r0, err := qr.ListScopesOfSource(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r recordsdb.ListScopesOfSourceRow) {
		call.IDs(dst, []uuid.UUID{r.ID})
		call.Texts(dst, []string{r.AboutKey})
	})
	return out
}

func runListEvidenceRange(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.ListEvidenceRangeParams{OrgID: v.OrgID()}
	call.Tune(tune, "ListEvidenceRange", &a1)
	call.ID(&out.Given, a1.ScopeID)
	r0, err := qr.ListEvidenceRange(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r recordsdb.ListEvidenceRangeRow) {
		call.IDs(dst, []uuid.UUID{r.ID, r.SubjectID})
		call.Texts(dst, []string{r.File, r.Key, r.Props})
	})
	return out
}

func runInsertEvidence(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.InsertEvidenceParams{OrgID: v.OrgID()}
	call.Tune(tune, "InsertEvidence", &a1)
	call.ID(&out.Given, a1.ScopeID)
	call.IDs(&out.Given, a1.Ids)
	call.Texts(&out.Given, a1.Keys)
	r0, err := qr.InsertEvidence(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

// byIDs runs a statement that takes ids and answers how many rows it touched.
func byIDs(ids []uuid.UUID, run func() (int64, error)) call.Outcome {
	var out call.Outcome
	call.IDs(&out.Given, ids)
	out.Number, out.Err = run()
	out.HasNumber = true
	return out
}

func runUpdateEvidence(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	a1 := recordsdb.UpdateEvidenceParams{OrgID: v.OrgID()}
	call.Tune(tune, "UpdateEvidence", &a1)
	return byIDs(a1.Ids, func() (int64, error) { return qr.UpdateEvidence(ctx, a1) })
}

func runDeleteEvidence(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	a1 := recordsdb.DeleteEvidenceParams{OrgID: v.OrgID()}
	call.Tune(tune, "DeleteEvidence", &a1)
	return byIDs(a1.Ids, func() (int64, error) { return qr.DeleteEvidence(ctx, a1) })
}

func runLockSubjects(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	a1 := recordsdb.LockSubjectsParams{OrgID: v.OrgID()}
	call.Tune(tune, "LockSubjects", &a1)
	return byIDs(a1.SubjectIds, func() (int64, error) { return qr.LockSubjects(ctx, a1) })
}

func runDropSubjects(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	a1 := recordsdb.DropSubjectsParams{OrgID: v.OrgID()}
	call.Tune(tune, "DropSubjects", &a1)
	return byIDs(a1.SubjectIds, func() (int64, error) { return qr.DropSubjects(ctx, a1) })
}

func runAddSubjects(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.AddSubjectsParams{OrgID: v.OrgID()}
	call.Tune(tune, "AddSubjects", &a1)
	call.IDs(&out.Given, a1.SubjectIds)
	r0, err := qr.AddSubjects(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r recordsdb.AddSubjectsRow) { call.IDs(dst, []uuid.UUID{r.SubjectID}) })
	return out
}

func runScopeSaysNodes(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.ScopeSaysNodesParams{OrgID: v.OrgID()}
	call.Tune(tune, "ScopeSaysNodes", &a1)
	call.ID(&out.Given, a1.ScopeID)
	call.IDs(&out.Given, a1.SubjectIds)
	r0, err := qr.ScopeSaysNodes(ctx, a1)
	out.Err = err
	call.IDs(&out.Returned, r0)
	return out
}

func runNodesStillSaidAbout(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.NodesStillSaidAboutParams{OrgID: v.OrgID()}
	call.Tune(tune, "NodesStillSaidAbout", &a1)
	call.IDs(&out.Given, a1.NodeIds)
	r0, err := qr.NodesStillSaidAbout(ctx, a1)
	out.Err = err
	call.IDs(&out.Returned, r0)
	return out
}

func runReopenEdgesAtTheCap(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.ReopenEdgesAtTheCapParams{OrgID: v.OrgID()}
	call.Tune(tune, "ReopenEdgesAtTheCap", &a1)
	call.ID(&out.Given, a1.OrgID)
	r0, err := qr.ReopenEdgesAtTheCap(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runForgetClosedScopes(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.ForgetClosedScopesParams{OrgID: v.OrgID(), Most: 10}
	call.Tune(tune, "ForgetClosedScopes", &a1)
	call.ID(&out.Given, a1.OrgID)
	out.Err = qr.ForgetClosedScopes(ctx, a1)
	return out
}

func runCountScopes(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.CountScopesParams{OrgID: v.OrgID(), Bound: 100}
	call.Tune(tune, "CountScopes", &a1)
	call.ID(&out.Given, a1.OrgID)
	r0, err := qr.CountScopes(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

// answeredAmong is the outcome of one of the reads of some kinds of node, which all answer edges with the key at their far end.
func answeredAmong[R any](org uuid.UUID, rows []R, err error, of func(R) ([]uuid.UUID, string)) call.Outcome {
	out := call.Outcome{Err: err}
	call.ID(&out.Given, org)
	call.Each(&out.Returned, rows, func(dst *[]string, r R) {
		ids, key := of(r)
		call.IDs(dst, ids)
		call.Text(dst, key)
	})
	return out
}

// amongCalls are the reads of some kinds of node.
func amongCalls() []call.Call[recordsdb.Queries] {
	return []call.Call[recordsdb.Queries]{
		{Name: "GraphFrontierInAmong", Run: runGraphFrontierInAmong},
		{Name: "GraphFrontierOutAmong", Run: runGraphFrontierOutAmong},
		{Name: "GraphInEndedAfterAmong", Run: runGraphInEndedAfterAmong},
		{Name: "GraphInHoldingAmong", Run: runGraphInHoldingAmong},
		{Name: "GraphOutEndedAfterAmong", Run: runGraphOutEndedAfterAmong},
		{Name: "GraphOutHoldingAmong", Run: runGraphOutHoldingAmong},
	}
}

func runGraphFrontierInAmong(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	a := recordsdb.GraphFrontierInAmongParams{OrgID: v.OrgID()}
	call.Tune(tune, "GraphFrontierInAmong", &a)
	rows, err := qr.GraphFrontierInAmong(ctx, a)
	return answeredAmong(a.OrgID, rows, err, func(r recordsdb.GraphFrontierInAmongRow) ([]uuid.UUID, string) {
		return []uuid.UUID{r.ID, r.FromID, r.ToID}, r.EndKey
	})
}

func runGraphFrontierOutAmong(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	a := recordsdb.GraphFrontierOutAmongParams{OrgID: v.OrgID()}
	call.Tune(tune, "GraphFrontierOutAmong", &a)
	rows, err := qr.GraphFrontierOutAmong(ctx, a)
	return answeredAmong(a.OrgID, rows, err, func(r recordsdb.GraphFrontierOutAmongRow) ([]uuid.UUID, string) {
		return []uuid.UUID{r.ID, r.FromID, r.ToID}, r.EndKey
	})
}

func runGraphInEndedAfterAmong(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	a := recordsdb.GraphInEndedAfterAmongParams{OrgID: v.OrgID()}
	call.Tune(tune, "GraphInEndedAfterAmong", &a)
	rows, err := qr.GraphInEndedAfterAmong(ctx, a)
	return answeredAmong(a.OrgID, rows, err, func(r recordsdb.GraphInEndedAfterAmongRow) ([]uuid.UUID, string) {
		return []uuid.UUID{r.ID, r.FromID, r.ToID}, r.EndKey
	})
}

func runGraphInHoldingAmong(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	a := recordsdb.GraphInHoldingAmongParams{OrgID: v.OrgID()}
	call.Tune(tune, "GraphInHoldingAmong", &a)
	rows, err := qr.GraphInHoldingAmong(ctx, a)
	return answeredAmong(a.OrgID, rows, err, func(r recordsdb.GraphInHoldingAmongRow) ([]uuid.UUID, string) {
		return []uuid.UUID{r.ID, r.FromID, r.ToID}, r.EndKey
	})
}

func runGraphOutEndedAfterAmong(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	a := recordsdb.GraphOutEndedAfterAmongParams{OrgID: v.OrgID()}
	call.Tune(tune, "GraphOutEndedAfterAmong", &a)
	rows, err := qr.GraphOutEndedAfterAmong(ctx, a)
	return answeredAmong(a.OrgID, rows, err, func(r recordsdb.GraphOutEndedAfterAmongRow) ([]uuid.UUID, string) {
		return []uuid.UUID{r.ID, r.FromID, r.ToID}, r.EndKey
	})
}

func runGraphOutHoldingAmong(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	a := recordsdb.GraphOutHoldingAmongParams{OrgID: v.OrgID()}
	call.Tune(tune, "GraphOutHoldingAmong", &a)
	rows, err := qr.GraphOutHoldingAmong(ctx, a)
	return answeredAmong(a.OrgID, rows, err, func(r recordsdb.GraphOutHoldingAmongRow) ([]uuid.UUID, string) {
		return []uuid.UUID{r.ID, r.FromID, r.ToID}, r.EndKey
	})
}

func runUnfilledEdges(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.UnfilledEdgesParams{OrgID: v.OrgID(), Most: 100}
	call.Tune(tune, "UnfilledEdges", &a1)
	call.ID(&out.Given, a1.OrgID)
	r0, err := qr.UnfilledEdges(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r recordsdb.UnfilledEdgesRow) { call.ID(dst, r.ID) })
	return out
}

func runFillEdgeFarIDs(ctx context.Context, qr *recordsdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := recordsdb.FillEdgeFarIDsParams{OrgID: v.OrgID()}
	call.Tune(tune, "FillEdgeFarIDs", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.IDs(&out.Given, a1.Ids)
	r0, err := qr.FillEdgeFarIDs(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}
