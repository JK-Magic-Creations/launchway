package stations_test

// The call table of the wall suite for the API tokens of the identity part, kept by hand in a test file as tools/walltable writes it for a
// module's queries: the queries are in a package internal to this part, so a generated table package would sit beside them in code
// that ships. TestTheCallTableNamesEveryQuery fails when a query is added and not to the table.

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
)

// tokenCalls is every query of github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb.
func tokenCalls() call.Table[tokendb.Queries] {
	return call.Table[tokendb.Queries]{
		Names: []string{"EndHolderTokens", "GetServiceAccount", "GetToken", "InsertServiceAccount", "InsertToken", "RevokeToken"},
		Calls: []call.Call[tokendb.Queries]{
			{Name: "EndHolderTokens", Run: runEndHolderTokens},
			{Name: "GetServiceAccount", Run: runGetServiceAccount},
			{Name: "GetToken", Run: runGetToken},
			{Name: "InsertServiceAccount", Run: runInsertServiceAccount},
			{Name: "InsertToken", Run: runInsertToken, Unsupported: []string{"tokendb.InsertTokenParams"}},
			{Name: "RevokeToken", Run: runRevokeToken},
		},
	}
}

func runEndHolderTokens(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := maketokendbEndHolderTokensParams(v)
	call.Tune(tune, "EndHolderTokens", &a1)
	collecttokendbEndHolderTokensParams(&out.Given, a1)
	r0, err := qr.EndHolderTokens(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collecttokendbEndHolderTokensRow)
	return out
}

func runGetServiceAccount(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := maketokendbGetServiceAccountParams(v)
	call.Tune(tune, "GetServiceAccount", &a1)
	collecttokendbGetServiceAccountParams(&out.Given, a1)
	r0, err := qr.GetServiceAccount(ctx, a1)
	out.Err = err
	collecttokendbGetServiceAccountRow(&out.Returned, r0)
	return out
}

func runGetToken(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := maketokendbGetTokenParams(v)
	call.Tune(tune, "GetToken", &a1)
	collecttokendbGetTokenParams(&out.Given, a1)
	r0, err := qr.GetToken(ctx, a1)
	out.Err = err
	collecttokendbGetTokenRow(&out.Returned, r0)
	return out
}

func runInsertServiceAccount(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := maketokendbInsertServiceAccountParams(v)
	call.Tune(tune, "InsertServiceAccount", &a1)
	collecttokendbInsertServiceAccountParams(&out.Given, a1)
	out.Err = qr.InsertServiceAccount(ctx, a1)
	return out
}

func runInsertToken(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	// The sealed verifier is the one field the suite cannot make; the test's Tune gives it, and every other field is made here.
	a1 := tokendb.InsertTokenParams{OrgID: v.OrgID(), ID: v.ID(), HolderKind: v.Text(), HolderID: v.ID(), Scheme: v.Text(), Name: v.Text(), Role: v.Text(), CreatedByKind: v.Text()}
	call.Tune(tune, "InsertToken", &a1)
	collecttokendbInsertTokenParams(&out.Given, a1)
	out.Err = qr.InsertToken(ctx, a1)
	return out
}

func runRevokeToken(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := maketokendbRevokeTokenParams(v)
	call.Tune(tune, "RevokeToken", &a1)
	collecttokendbRevokeTokenParams(&out.Given, a1)
	r0, err := qr.RevokeToken(ctx, a1)
	out.Err = err
	collecttokendbRevokeTokenRow(&out.Returned, r0)
	return out
}

func maketokendbEndHolderTokensParams(v call.Values) tokendb.EndHolderTokensParams {
	var out tokendb.EndHolderTokensParams
	out.Reason = v.Text()
	out.OrgID = v.OrgID()
	out.HolderKind = v.Text()
	out.HolderID = v.ID()
	return out
}

func collecttokendbEndHolderTokensParams(dst *[]string, v tokendb.EndHolderTokensParams) {
	call.Text(dst, v.Reason)
	call.ID(dst, v.OrgID)
	call.Text(dst, v.HolderKind)
	call.ID(dst, v.HolderID)
}

func collecttokendbEndHolderTokensRow(dst *[]string, v tokendb.EndHolderTokensRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.Scheme)
}

func maketokendbGetServiceAccountParams(v call.Values) tokendb.GetServiceAccountParams {
	var out tokendb.GetServiceAccountParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collecttokendbGetServiceAccountParams(dst *[]string, v tokendb.GetServiceAccountParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collecttokendbGetServiceAccountRow(dst *[]string, v tokendb.GetServiceAccountRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.Kind)
	call.Text(dst, v.Name)
	call.Text(dst, v.Role)
	call.Text(dst, v.State)
}

func maketokendbGetTokenParams(v call.Values) tokendb.GetTokenParams {
	var out tokendb.GetTokenParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collecttokendbGetTokenParams(dst *[]string, v tokendb.GetTokenParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collecttokendbGetTokenRow(dst *[]string, v tokendb.GetTokenRow) {
	call.ID(dst, v.ID)
	call.Text(dst, v.HolderKind)
	call.ID(dst, v.HolderID)
	call.Text(dst, v.Scheme)
	call.Text(dst, v.Role)
}

func maketokendbInsertServiceAccountParams(v call.Values) tokendb.InsertServiceAccountParams {
	var out tokendb.InsertServiceAccountParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	out.Kind = v.Text()
	out.Name = v.Text()
	out.Role = v.Text()
	return out
}

func collecttokendbInsertServiceAccountParams(dst *[]string, v tokendb.InsertServiceAccountParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.Kind)
	call.Text(dst, v.Name)
	call.Text(dst, v.Role)
}

func collecttokendbInsertTokenParams(dst *[]string, v tokendb.InsertTokenParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
	call.Text(dst, v.HolderKind)
	call.ID(dst, v.HolderID)
	call.Text(dst, v.Scheme)
	call.Text(dst, v.Name)
	call.Text(dst, v.Role)
	call.Text(dst, v.CreatedByKind)
	call.IDPtr(dst, v.CreatedBy)
}

func maketokendbRevokeTokenParams(v call.Values) tokendb.RevokeTokenParams {
	var out tokendb.RevokeTokenParams
	out.Reason = v.Text()
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collecttokendbRevokeTokenParams(dst *[]string, v tokendb.RevokeTokenParams) {
	call.Text(dst, v.Reason)
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collecttokendbRevokeTokenRow(dst *[]string, v tokendb.RevokeTokenRow) {
	call.Text(dst, v.HolderKind)
	call.ID(dst, v.HolderID)
	call.Text(dst, v.Scheme)
}
