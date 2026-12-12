package records_test

// The call table of the wall suite for the queries of the ledger: tools/walltable writes such a table next to a queries package,
// and the same text is kept here, in a test file, because a kernel package may not import the test helpers from code that ships.
// TestTheCallTableNamesEveryQuery fails when a query is added to the package and not to the table.

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
)

// recordsCalls is every query of github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb.
func recordsCalls() call.Table[recordsdb.Queries] {
	return call.Table[recordsdb.Queries]{
		Names: []string{"InsertEntry", "ListEntries", "ListEntriesOfActor", "ListEntriesOfKind", "ListEntriesOfTarget"},
		Calls: []call.Call[recordsdb.Queries]{
			{Name: "InsertEntry", Run: runInsertEntry},
			{Name: "ListEntries", Run: runListEntries},
			{Name: "ListEntriesOfActor", Run: runListEntriesOfActor},
			{Name: "ListEntriesOfKind", Run: runListEntriesOfKind},
			{Name: "ListEntriesOfTarget", Run: runListEntriesOfTarget},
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
	call.Bytes(dst, v.EntrySum)
}

func makerecordsdbListEntriesOfActorParams(v call.Values) recordsdb.ListEntriesOfActorParams {
	var out recordsdb.ListEntriesOfActorParams
	out.OrgID = v.OrgID()
	out.ActorRef = call.Ptr(v.ID())
	out.BeforeID = v.ID()
	out.PageSize = int32(100)
	return out
}

func collectrecordsdbListEntriesOfActorParams(dst *[]string, v recordsdb.ListEntriesOfActorParams) {
	call.ID(dst, v.OrgID)
	call.IDPtr(dst, v.ActorRef)
	call.ID(dst, v.BeforeID)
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
	call.Bytes(dst, v.EntrySum)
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
	call.Bytes(dst, v.EntrySum)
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
	call.Bytes(dst, v.EntrySum)
}
