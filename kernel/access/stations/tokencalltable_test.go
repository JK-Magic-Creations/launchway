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
		Names: []string{"AnyServiceAccountWithoutMaker", "CountActiveServiceAccounts", "CountLiveHolderAuths", "CountLiveHolderAuthsOfRole", "DisableServiceAccount", "EndConnectionAuths", "EndHolderAuths", "EndMakerConnectionAuths", "GetHolderAuth", "GetServiceAccount", "GetAuth", "GetAuthUse", "HoldServiceAccount", "InsertServiceAccount", "InsertServiceAccountOnce", "InsertAuth", "ListBranchAuths", "ListBranchServiceAccounts", "ListHolderAuths", "ListServiceAccounts", "ListServiceAccountsMadeBy", "ListServiceAuthsMadeBy", "LockServiceAccount", "RevokeAuth", "SetAuthUseAddress", "UpsertAuthUse", "EndDelegations", "EndLiveDelegation", "GetDelegation", "GetLiveDelegation", "HoldLiveDelegation", "InsertDelegation", "InsertDelegationUse", "ListDelegations"},
		Calls: []call.Call[tokendb.Queries]{
			{Name: "AnyServiceAccountWithoutMaker", Run: runAnyServiceAccountWithoutMaker},
			{Name: "CountActiveServiceAccounts", Run: runCountActiveServiceAccounts},
			{Name: "CountLiveHolderAuths", Run: runCountLiveHolderAuths},
			{Name: "CountLiveHolderAuthsOfRole", Run: runCountLiveHolderAuthsOfRole},
			{Name: "DisableServiceAccount", Run: runDisableServiceAccount},
			{Name: "EndConnectionAuths", Run: runEndConnectionAuths},
			{Name: "EndHolderAuths", Run: runEndHolderTokens},
			{Name: "EndMakerConnectionAuths", Run: runEndMakerConnectionAuths},
			{Name: "GetAuth", Run: runGetToken},
			{Name: "GetAuthUse", Run: runGetAuthUse},
			{Name: "GetHolderAuth", Run: runGetHolderAuth},
			{Name: "InsertServiceAccountOnce", Run: runInsertServiceAccountOnce},
			{Name: "ListBranchAuths", Run: runListBranchAuths},
			{Name: "ListBranchServiceAccounts", Run: runListBranchServiceAccounts},
			{Name: "ListHolderAuths", Run: runListHolderAuths},
			{Name: "ListServiceAccounts", Run: runListServiceAccounts},
			{Name: "ListServiceAccountsMadeBy", Run: runListServiceAccountsMadeBy},
			{Name: "ListServiceAuthsMadeBy", Run: runListServiceAuthsMadeBy},
			{Name: "HoldServiceAccount", Run: runHoldServiceAccount},
			{Name: "LockServiceAccount", Run: runLockServiceAccount},
			{Name: "GetServiceAccount", Run: runGetServiceAccount},
			{Name: "InsertAuth", Run: runInsertAuth, Unsupported: []string{"tokendb.InsertAuthParams"}},
			{Name: "InsertServiceAccount", Run: runInsertServiceAccount},
			{Name: "RevokeAuth", Run: runRevokeToken},
			{Name: "SetAuthUseAddress", Run: runSetAuthUseAddress, Unsupported: []string{"tokendb.SetAuthUseAddressParams"}},
			{Name: "UpsertAuthUse", Run: runUpsertAuthUse, Unsupported: []string{"tokendb.UpsertAuthUseParams"}},
			{Name: "EndDelegations", Run: runEndDelegations},
			{Name: "EndLiveDelegation", Run: runEndLiveDelegation},
			{Name: "GetDelegation", Run: runGetDelegation},
			{Name: "GetLiveDelegation", Run: runGetLiveDelegation},
			{Name: "HoldLiveDelegation", Run: runHoldLiveDelegation},
			{Name: "InsertDelegation", Run: runInsertDelegation},
			{Name: "InsertDelegationUse", Run: runInsertDelegationUse},
			{Name: "ListDelegations", Run: runListDelegations},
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

// givenIDs is the outcome of a call that was given the Organization and the token: the two queries that take a sealed address, which
// the test's Tune gives since the suite cannot make one.
func givenIDs(org, id uuid.UUID) call.Outcome {
	var out call.Outcome
	call.ID(&out.Given, org)
	call.ID(&out.Given, id)
	return out
}

func runSetAuthUseAddress(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	p := tokendb.SetAuthUseAddressParams{OrgID: v.OrgID(), ID: v.ID()}
	call.Tune(tune, "SetAuthUseAddress", &p)
	out := givenIDs(p.OrgID, p.ID)
	out.Err = qr.SetAuthUseAddress(ctx, p)
	return out
}

func runUpsertAuthUse(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	p := tokendb.UpsertAuthUseParams{OrgID: v.OrgID(), ID: v.ID()}
	call.Tune(tune, "UpsertAuthUse", &p)
	out := givenIDs(p.OrgID, p.ID)
	out.Err = qr.UpsertAuthUse(ctx, p)
	return out
}

func runEndConnectionAuths(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	p := tokendb.EndConnectionAuthsParams{OrgID: v.OrgID(), ConnectionID: v.ID()}
	call.Tune(tune, "EndConnectionAuths", &p)
	out := givenIDs(p.OrgID, p.ConnectionID)
	_, out.Err = qr.EndConnectionAuths(ctx, p)
	return out
}

func runEndMakerConnectionAuths(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	p := tokendb.EndMakerConnectionAuthsParams{OrgID: v.OrgID(), ConnectionID: v.ID(), CreatedBy: v.ID()}
	call.Tune(tune, "EndMakerConnectionAuths", &p)
	out := givenIDs(p.OrgID, p.ConnectionID)
	call.ID(&out.Given, p.CreatedBy)
	rows, err := qr.EndMakerConnectionAuths(ctx, p)
	out.Err = err
	call.Each(&out.Returned, rows, func(dst *[]string, r tokendb.EndMakerConnectionAuthsRow) {
		call.ID(dst, r.ID)
		call.Text(dst, r.HolderKind)
		call.ID(dst, r.HolderID)
	})
	return out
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

func runGetHolderAuth(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.GetHolderAuthParams{OrgID: v.OrgID(), ID: v.ID(), HolderKind: v.Text(), HolderID: v.ID()}
	call.Tune(tune, "GetHolderAuth", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	call.Text(&out.Given, a1.HolderKind)
	call.ID(&out.Given, a1.HolderID)
	r0, err := qr.GetHolderAuth(ctx, a1)
	out.Err = err
	call.ID(&out.Returned, r0.ID)
	call.Text(&out.Returned, r0.HolderKind)
	call.ID(&out.Returned, r0.HolderID)
	call.Text(&out.Returned, r0.Name)
	return out
}

func runInsertServiceAccountOnce(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.InsertServiceAccountOnceParams{OrgID: v.OrgID(), ID: v.ID(), Kind: v.Text(), Name: v.Text(), Role: v.Text()}
	call.Tune(tune, "InsertServiceAccountOnce", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	call.Text(&out.Given, a1.Kind)
	call.Text(&out.Given, a1.Name)
	call.Text(&out.Given, a1.Role)
	r0, err := qr.InsertServiceAccountOnce(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runListBranchAuths(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.ListBranchAuthsParams{OrgID: v.OrgID(), After: v.ID(), Now: time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC), PageSize: 100}
	call.Tune(tune, "ListBranchAuths", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.After)
	r0, err := qr.ListBranchAuths(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r tokendb.ListBranchAuthsRow) { call.ID(dst, r.ID) })
	return out
}

func runListBranchServiceAccounts(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.ListBranchServiceAccountsParams{OrgID: v.OrgID(), After: v.ID(), PageSize: 100}
	call.Tune(tune, "ListBranchServiceAccounts", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.After)
	r0, err := qr.ListBranchServiceAccounts(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r tokendb.ListBranchServiceAccountsRow) { call.ID(dst, r.ID) })
	return out
}

func runListHolderAuths(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.ListHolderAuthsParams{OrgID: v.OrgID(), HolderKind: v.Text(), HolderID: v.ID(), After: v.ID(), RowLimit: 100}
	call.Tune(tune, "ListHolderAuths", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.Text(&out.Given, a1.HolderKind)
	call.ID(&out.Given, a1.HolderID)
	call.ID(&out.Given, a1.After)
	r0, err := qr.ListHolderAuths(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r tokendb.ListHolderAuthsRow) {
		call.ID(dst, r.ID)
		call.Text(dst, r.Name)
	})
	return out
}

func runListServiceAccounts(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.ListServiceAccountsParams{OrgID: v.OrgID(), After: v.ID(), RowLimit: 100}
	call.Tune(tune, "ListServiceAccounts", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.After)
	r0, err := qr.ListServiceAccounts(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r tokendb.ListServiceAccountsRow) {
		call.ID(dst, r.ID)
		call.Text(dst, r.Name)
	})
	return out
}

func runLockServiceAccount(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.LockServiceAccountParams{OrgID: v.OrgID(), ID: v.ID()}
	call.Tune(tune, "LockServiceAccount", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.LockServiceAccount(ctx, a1)
	out.Err = err
	call.ID(&out.Returned, r0.ID)
	call.Text(&out.Returned, r0.Name)
	return out
}

func runCountActiveServiceAccounts(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.CountActiveServiceAccountsParams{OrgID: v.OrgID(), RowLimit: 100}
	call.Tune(tune, "CountActiveServiceAccounts", &a1)
	call.ID(&out.Given, a1.OrgID)
	r0, err := qr.CountActiveServiceAccounts(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runCountLiveHolderAuths(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.CountLiveHolderAuthsParams{OrgID: v.OrgID(), HolderKind: v.Text(), HolderID: v.ID(), RowLimit: 100}
	call.Tune(tune, "CountLiveHolderAuths", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.Text(&out.Given, a1.HolderKind)
	call.ID(&out.Given, a1.HolderID)
	r0, err := qr.CountLiveHolderAuths(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runCountLiveHolderAuthsOfRole(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.CountLiveHolderAuthsOfRoleParams{OrgID: v.OrgID(), HolderKind: v.Text(), HolderID: v.ID(), Role: v.Text(), RowLimit: 100}
	call.Tune(tune, "CountLiveHolderAuthsOfRole", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.Text(&out.Given, a1.HolderKind)
	call.ID(&out.Given, a1.HolderID)
	call.Text(&out.Given, a1.Role)
	r0, err := qr.CountLiveHolderAuthsOfRole(ctx, a1)
	out.Err = err
	out.Number, out.HasNumber = r0, true
	return out
}

func runAnyServiceAccountWithoutMaker(ctx context.Context, qr *tokendb.Queries, v call.Values, _ call.TuneFunc) call.Outcome {
	var out call.Outcome
	org := v.OrgID()
	call.ID(&out.Given, org)
	_, out.Err = qr.AnyServiceAccountWithoutMaker(ctx, org)
	return out
}

func runListServiceAccountsMadeBy(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	a1 := tokendb.ListServiceAccountsMadeByParams{OrgID: v.OrgID(), CreatedBy: v.ID(), RowLimit: 100}
	call.Tune(tune, "ListServiceAccountsMadeBy", &a1)
	rows, err := qr.ListServiceAccountsMadeBy(ctx, a1)
	return listed(rows, err, a1.OrgID, a1.CreatedBy)
}

func runListServiceAuthsMadeBy(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	a1 := tokendb.ListServiceAuthsMadeByParams{OrgID: v.OrgID(), CreatedBy: v.ID(), RowLimit: 100}
	call.Tune(tune, "ListServiceAuthsMadeBy", &a1)
	rows, err := qr.ListServiceAuthsMadeBy(ctx, a1)
	return listed(rows, err, a1.OrgID, a1.CreatedBy)
}

func runHoldServiceAccount(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.HoldServiceAccountParams{OrgID: v.OrgID(), ID: v.ID()}
	call.Tune(tune, "HoldServiceAccount", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.HoldServiceAccount(ctx, a1)
	out.Err = err
	call.Text(&out.Returned, r0.Role)
	return out
}
