package records_test

// The call table of the wall suite for the queries of the ledger: tools/walltable writes such a table next to a queries package,
// and the same text is kept here, in a test file, because a kernel package may not import the test helpers from code that ships.
// TestTheCallTableNamesEveryQuery fails when a query is added to the package and not to the table. The rows of the entry
// statements have the same fields, so each is collected as the row of ListEntries.

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
)

// recordsCalls is every query of github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb.
func recordsCalls() call.Table[recordsdb.Queries] {
	return call.Table[recordsdb.Queries]{
		Names: []string{"ChangeEdgesBegunHere", "ChangeNodesBegunHere", "DeleteEdgesBegunHere", "DeleteNodesBegunHere", "EndChangedEdges", "EndChangedNodes", "EndEdges", "EndNodes", "GetEntry", "GetPrivate", "InsertEdges", "InsertEntry", "InsertNodes", "ListEntries", "ListEntriesOfActor", "ListEntriesOfKind", "ListEntriesOfRequest", "ListEntriesOfTarget", "LiveEdgeIDs", "LiveEdgesFrom", "LiveEdgesTo", "MissingNodes", "MonthsEnd", "ValidIndexes"},
		Calls: []call.Call[recordsdb.Queries]{
			{Name: "ChangeEdgesBegunHere", Run: runChangeEdgesBegunHere},
			{Name: "ChangeNodesBegunHere", Run: runChangeNodesBegunHere},
			{Name: "DeleteEdgesBegunHere", Run: runDeleteEdgesBegunHere},
			{Name: "DeleteNodesBegunHere", Run: runDeleteNodesBegunHere},
			{Name: "EndChangedEdges", Run: runEndChangedEdges},
			{Name: "EndChangedNodes", Run: runEndChangedNodes},
			{Name: "EndEdges", Run: runEndEdges},
			{Name: "EndNodes", Run: runEndNodes},
			{Name: "GetEntry", Run: runGetEntry},
			{Name: "GetPrivate", Run: runGetPrivate},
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
			{Name: "MissingNodes", Run: runMissingNodes},
			{Name: "MonthsEnd", Run: runMonthsEnd},
			{Name: "ValidIndexes", Run: runValidIndexes},
		},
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
	out.NodeIds = v.IDs()
	out.OrgID = v.OrgID()
	out.Writer = v.Text()
	out.Request = v.Text()
	return out
}

func collectrecordsdbDeleteNodesBegunHereParams(dst *[]string, v recordsdb.DeleteNodesBegunHereParams) {
	call.IDs(dst, v.NodeIds)
	call.ID(dst, v.OrgID)
	call.Text(dst, v.Writer)
	call.Text(dst, v.Request)
}

func collectrecordsdbEndChangedEdgesParams(dst *[]string, v recordsdb.EndChangedEdgesParams) {
	call.Text(dst, v.Request)
	call.ID(dst, v.OrgID)
	call.Text(dst, v.Writer)
	call.IDs(dst, v.FromIds)
	call.Texts(dst, v.Kinds)
	call.IDs(dst, v.ToIds)
	call.Texts(dst, v.Hows)
}

func collectrecordsdbEndChangedNodesParams(dst *[]string, v recordsdb.EndChangedNodesParams) {
	call.Text(dst, v.Request)
	call.ID(dst, v.OrgID)
	call.Text(dst, v.Writer)
	call.IDs(dst, v.NodeIds)
	call.Texts(dst, v.Hows)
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
	var out recordsdb.LiveEdgesToParams
	out.NodeIds = v.IDs()
	out.Kinds = v.Texts()
	out.OrgID = v.OrgID()
	out.Most = int32(100)
	return out
}

func collectrecordsdbLiveEdgesToParams(dst *[]string, v recordsdb.LiveEdgesToParams) {
	call.IDs(dst, v.NodeIds)
	call.Texts(dst, v.Kinds)
	call.ID(dst, v.OrgID)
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
