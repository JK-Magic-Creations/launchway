package stations_test

// The call table of the wall suite for the API tokens of the identity part, kept by hand in a test file as tools/walltable writes it for a
// module's queries: the queries are in a package internal to this part, so a generated table package would sit beside them in code
// that ships. TestTheCallTableNamesEveryQuery fails when a query is added and not to the table.

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
)

// tokenCalls is every query of github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb.
func tokenCalls() call.Table[tokendb.Queries] {
	return call.Table[tokendb.Queries]{
		Names: []string{"DisableServiceAccount", "EndHolderAuths", "GetServiceAccount", "GetAuth", "GetAuthUse", "InsertServiceAccount", "InsertAuth", "RevokeAuth", "SetAuthUseAddress", "UpsertAuthUse"},
		Calls: []call.Call[tokendb.Queries]{
			{Name: "DisableServiceAccount", Run: runDisableServiceAccount},
			{Name: "EndHolderAuths", Run: runEndHolderTokens},
			{Name: "GetAuth", Run: runGetToken},
			{Name: "GetAuthUse", Run: runGetAuthUse},
			{Name: "GetServiceAccount", Run: runGetServiceAccount},
			{Name: "InsertAuth", Run: runInsertAuth, Unsupported: []string{"tokendb.InsertAuthParams"}},
			{Name: "InsertServiceAccount", Run: runInsertServiceAccount},
			{Name: "RevokeAuth", Run: runRevokeToken},
			{Name: "SetAuthUseAddress", Run: runSetAuthUseAddress, Unsupported: []string{"tokendb.SetAuthUseAddressParams"}},
			{Name: "UpsertAuthUse", Run: runUpsertAuthUse, Unsupported: []string{"tokendb.UpsertAuthUseParams"}},
		},
	}
}

func runDisableServiceAccount(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.DisableServiceAccountParams{OrgID: v.OrgID(), ID: v.ID()}
	call.Tune(tune, "DisableServiceAccount", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.DisableServiceAccount(ctx, a1)
	out.Err = err
	call.ID(&out.Returned, r0)
	return out
}

func runGetAuthUse(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.GetAuthUseParams{OrgID: v.OrgID(), ID: v.ID()}
	call.Tune(tune, "GetAuthUse", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.GetAuthUse(ctx, a1)
	out.Err = err
	call.Text(&out.Returned, r0.UsedAt.UTC().Format(time.RFC3339Nano))
	call.Text(&out.Returned, r0.HourAt.UTC().Format(time.RFC3339Nano))
	return out
}

// runWithAddress is the call of a query that takes an Organization, a token and a sealed address, which the test's Tune gives: the
// suite cannot make one.
func runWithAddress[P any](name string, v call.Values, tune call.TuneFunc, build func() *P, ids func(*P) (uuid.UUID, uuid.UUID), run func(P) error) call.Outcome {
	var out call.Outcome
	p := build()
	call.Tune(tune, name, p)
	org, id := ids(p)
	call.ID(&out.Given, org)
	call.ID(&out.Given, id)
	out.Err = run(*p)
	return out
}

func runSetAuthUseAddress(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	return runWithAddress("SetAuthUseAddress", v, tune,
		func() *tokendb.SetAuthUseAddressParams {
			return &tokendb.SetAuthUseAddressParams{OrgID: v.OrgID(), ID: v.ID()}
		},
		func(p *tokendb.SetAuthUseAddressParams) (uuid.UUID, uuid.UUID) { return p.OrgID, p.ID },
		func(p tokendb.SetAuthUseAddressParams) error { return qr.SetAuthUseAddress(ctx, p) })
}

func runUpsertAuthUse(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	return runWithAddress("UpsertAuthUse", v, tune,
		func() *tokendb.UpsertAuthUseParams { return &tokendb.UpsertAuthUseParams{OrgID: v.OrgID(), ID: v.ID()} },
		func(p *tokendb.UpsertAuthUseParams) (uuid.UUID, uuid.UUID) { return p.OrgID, p.ID },
		func(p tokendb.UpsertAuthUseParams) error { return qr.UpsertAuthUse(ctx, p) })
}

func runEndHolderTokens(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := maketokendbEndHolderAuthsParams(v)
	call.Tune(tune, "EndHolderAuths", &a1)
	collecttokendbEndHolderAuthsParams(&out.Given, a1)
	r0, err := qr.EndHolderAuths(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, collecttokendbEndHolderAuthsRow)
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
	a1 := maketokendbGetAuthParams(v)
	call.Tune(tune, "GetAuth", &a1)
	collecttokendbGetAuthParams(&out.Given, a1)
	r0, err := qr.GetAuth(ctx, a1)
	out.Err = err
	collecttokendbGetAuthRow(&out.Returned, r0)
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

func runInsertAuth(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	// The sealed verifier is the one field the suite cannot make; the test's Tune gives it, and every other field is made here.
	a1 := tokendb.InsertAuthParams{OrgID: v.OrgID(), ID: v.ID(), HolderKind: v.Text(), HolderID: v.ID(), Scheme: v.Text(), Name: v.Text(), Role: v.Text(), CreatedByKind: v.Text()}
	call.Tune(tune, "InsertAuth", &a1)
	collecttokendbInsertAuthParams(&out.Given, a1)
	out.Err = qr.InsertAuth(ctx, a1)
	return out
}

func runRevokeToken(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := maketokendbRevokeAuthParams(v)
	call.Tune(tune, "RevokeAuth", &a1)
	collecttokendbRevokeAuthParams(&out.Given, a1)
	r0, err := qr.RevokeAuth(ctx, a1)
	out.Err = err
	collecttokendbRevokeAuthRow(&out.Returned, r0)
	return out
}

func maketokendbEndHolderAuthsParams(v call.Values) tokendb.EndHolderAuthsParams {
	var out tokendb.EndHolderAuthsParams
	out.Reason = v.Text()
	out.OrgID = v.OrgID()
	out.HolderKind = v.Text()
	out.HolderID = v.ID()
	return out
}

func collecttokendbEndHolderAuthsParams(dst *[]string, v tokendb.EndHolderAuthsParams) {
	call.Text(dst, v.Reason)
	call.ID(dst, v.OrgID)
	call.Text(dst, v.HolderKind)
	call.ID(dst, v.HolderID)
}

func collecttokendbEndHolderAuthsRow(dst *[]string, v tokendb.EndHolderAuthsRow) {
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

func maketokendbGetAuthParams(v call.Values) tokendb.GetAuthParams {
	var out tokendb.GetAuthParams
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collecttokendbGetAuthParams(dst *[]string, v tokendb.GetAuthParams) {
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collecttokendbGetAuthRow(dst *[]string, v tokendb.GetAuthRow) {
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

func collecttokendbInsertAuthParams(dst *[]string, v tokendb.InsertAuthParams) {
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

func maketokendbRevokeAuthParams(v call.Values) tokendb.RevokeAuthParams {
	var out tokendb.RevokeAuthParams
	out.Reason = v.Text()
	out.OrgID = v.OrgID()
	out.ID = v.ID()
	return out
}

func collecttokendbRevokeAuthParams(dst *[]string, v tokendb.RevokeAuthParams) {
	call.Text(dst, v.Reason)
	call.ID(dst, v.OrgID)
	call.ID(dst, v.ID)
}

func collecttokendbRevokeAuthRow(dst *[]string, v tokendb.RevokeAuthRow) {
	call.Text(dst, v.HolderKind)
	call.ID(dst, v.HolderID)
	call.Text(dst, v.Scheme)
}
