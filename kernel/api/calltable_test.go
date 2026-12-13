package api_test

// The call table of the wall suite for the queries of the idempotency keys: tools/walltable writes such a table next to a module's
// queries package, and the same text is kept here, in a test file, because the API part is not a module and a kernel package may not
// import the test helpers from code that ships. TestTheCallTableNamesEveryQuery fails when a query is added and not to the table.

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/apidb"
)

// apiCalls is every query of github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/apidb.
func apiCalls() call.Table[apidb.Queries] {
	return call.Table[apidb.Queries]{
		Names: []string{"ClaimKey", "CompleteKey", "GetKey", "PurgeExpiredKeys"},
		Calls: []call.Call[apidb.Queries]{
			{Name: "ClaimKey", Run: runClaimKey},
			{Name: "CompleteKey", Run: runCompleteKey, Unsupported: []string{"apidb.CompleteKeyParams"}},
			{Name: "GetKey", Run: runGetKey},
			{Name: "PurgeExpiredKeys", Run: runPurgeExpiredKeys},
		},
	}
}

func runClaimKey(ctx context.Context, qr *apidb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeapidbClaimKeyParams(v)
	call.Tune(tune, "ClaimKey", &a1)
	collectapidbClaimKeyParams(&out.Given, a1)
	r0, err := qr.ClaimKey(ctx, a1)
	out.Err = err
	call.ID(&out.Returned, r0)
	return out
}

func runCompleteKey(ctx context.Context, qr *apidb.Queries, _ call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	var a1 apidb.CompleteKeyParams
	call.Tune(tune, "CompleteKey", &a1)
	collectapidbCompleteKeyParams(&out.Given, a1)
	out.Err = qr.CompleteKey(ctx, a1)
	return out
}

func runGetKey(ctx context.Context, qr *apidb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeapidbGetKeyParams(v)
	call.Tune(tune, "GetKey", &a1)
	collectapidbGetKeyParams(&out.Given, a1)
	r0, err := qr.GetKey(ctx, a1)
	out.Err = err
	collectapidbGetKeyRow(&out.Returned, r0)
	return out
}

func runPurgeExpiredKeys(ctx context.Context, qr *apidb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := makeapidbPurgeExpiredKeysParams(v)
	call.Tune(tune, "PurgeExpiredKeys", &a1)
	collectapidbPurgeExpiredKeysParams(&out.Given, a1)
	r0, err := qr.PurgeExpiredKeys(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func makeapidbClaimKeyParams(v call.Values) apidb.ClaimKeyParams {
	var out apidb.ClaimKeyParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.PrincipalRef = v.ID()
	out.IdemKey = v.Text()
	out.Operation = v.Text()
	return out
}

func collectapidbClaimKeyParams(dst *[]string, v apidb.ClaimKeyParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.ID(dst, v.PrincipalRef)
	call.Text(dst, v.IdemKey)
	call.Text(dst, v.Operation)
}

func collectapidbCompleteKeyParams(dst *[]string, v apidb.CompleteKeyParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func makeapidbGetKeyParams(v call.Values) apidb.GetKeyParams {
	var out apidb.GetKeyParams
	out.OrgID = v.OrgID()
	out.PrincipalRef = v.ID()
	out.IdemKey = v.Text()
	return out
}

func collectapidbGetKeyParams(dst *[]string, v apidb.GetKeyParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.PrincipalRef)
	call.Text(dst, v.IdemKey)
}

func collectapidbGetKeyRow(dst *[]string, v apidb.GetKeyRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.Operation)
}

func makeapidbPurgeExpiredKeysParams(v call.Values) apidb.PurgeExpiredKeysParams {
	var out apidb.PurgeExpiredKeysParams
	out.OrgID = v.OrgID()
	out.Batch = int32(100)
	return out
}

func collectapidbPurgeExpiredKeysParams(dst *[]string, v apidb.PurgeExpiredKeysParams) {
	call.ID(dst, v.OrgID)
}
