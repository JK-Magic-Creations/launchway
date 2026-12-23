package stations_test

// The delegations' queries of the token tables, for the call table in tokencalltable_test.go.

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
)

func runEndDelegations(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	maker := v.ID()
	a1 := tokendb.EndDelegationsParams{OrgID: v.OrgID(), MakerID: &maker, EndedBy: v.ID()}
	call.Tune(tune, "EndDelegations", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, *a1.MakerID)
	call.ID(&out.Given, a1.EndedBy)
	ended, err := qr.EndDelegations(ctx, a1)
	out.Err = err
	for _, e := range ended {
		call.ID(&out.Returned, e.ID)
		call.ID(&out.Returned, e.MakerID)
	}
	return out
}

func runEndLiveDelegation(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.EndLiveDelegationParams{OrgID: v.OrgID(), TokenID: v.ID(), EndedBy: v.ID()}
	call.Tune(tune, "EndLiveDelegation", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.TokenID)
	call.ID(&out.Given, a1.EndedBy)
	ended, err := qr.EndLiveDelegation(ctx, a1)
	out.Err = err
	for _, e := range ended {
		call.ID(&out.Returned, e.ID)
		call.ID(&out.Returned, e.MakerID)
	}
	return out
}

func runGetLiveDelegation(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.GetLiveDelegationParams{OrgID: v.OrgID(), TokenID: v.ID()}
	call.Tune(tune, "GetLiveDelegation", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.TokenID)
	r0, err := qr.GetLiveDelegation(ctx, a1)
	out.Err = err
	collectDelegation(&out.Returned, r0)
	return out
}

func runHoldLiveDelegation(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.HoldLiveDelegationParams{OrgID: v.OrgID(), TokenID: v.ID()}
	call.Tune(tune, "HoldLiveDelegation", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.TokenID)
	r0, err := qr.HoldLiveDelegation(ctx, a1)
	out.Err = err
	collectDelegation(&out.Returned, tokendb.GetLiveDelegationRow(r0))
	return out
}

func collectDelegation(dst *[]string, r tokendb.GetLiveDelegationRow) {
	call.ID(dst, r.ID)
	call.ID(dst, r.MakerID)
	call.Texts(dst, r.Areas)
	call.Bytes(dst, r.Secrets)
	call.Bytes(dst, r.Networks)
}

func runInsertDelegation(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.InsertDelegationParams{OrgID: v.OrgID(), ID: v.ID(), TokenID: v.ID(), MakerID: v.ID(), Areas: v.Texts(), Secrets: []byte("[]"), Networks: []byte("[]")}
	call.Tune(tune, "InsertDelegation", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	call.ID(&out.Given, a1.TokenID)
	call.ID(&out.Given, a1.MakerID)
	call.Texts(&out.Given, a1.Areas)
	out.Err = qr.InsertDelegation(ctx, a1)
	return out
}

func runInsertDelegationUse(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.InsertDelegationUseParams{OrgID: v.OrgID(), ID: v.ID(), DelegationID: v.ID(), Operation: v.Text(), RequestRef: v.Text()}
	call.Tune(tune, "InsertDelegationUse", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	call.ID(&out.Given, a1.DelegationID)
	call.Text(&out.Given, a1.Operation)
	call.Text(&out.Given, a1.RequestRef)
	out.Err = qr.InsertDelegationUse(ctx, a1)
	return out
}

func runListDelegations(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	maker := v.ID()
	a1 := tokendb.ListDelegationsParams{OrgID: v.OrgID(), MakerID: &maker, After: v.ID(), RowLimit: 100}
	call.Tune(tune, "ListDelegations", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, *a1.MakerID)
	call.ID(&out.Given, a1.After)
	r0, err := qr.ListDelegations(ctx, a1)
	out.Err = err
	call.Each(&out.Returned, r0, func(dst *[]string, r tokendb.ListDelegationsRow) {
		call.ID(dst, r.ID)
		call.ID(dst, r.MakerID)
		call.ID(dst, r.TokenID)
		call.Texts(dst, r.Areas)
		call.Bytes(dst, r.Secrets)
		call.Bytes(dst, r.Networks)
	})
	return out
}

func runGetDelegation(ctx context.Context, qr *tokendb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
	var out call.Outcome
	a1 := tokendb.GetDelegationParams{OrgID: v.OrgID(), ID: v.ID()}
	call.Tune(tune, "GetDelegation", &a1)
	call.ID(&out.Given, a1.OrgID)
	call.ID(&out.Given, a1.ID)
	r0, err := qr.GetDelegation(ctx, a1)
	out.Err = err
	for _, id := range []uuid.UUID{r0.TokenID, r0.MakerID} {
		call.ID(&out.Returned, id)
	}
	return out
}
