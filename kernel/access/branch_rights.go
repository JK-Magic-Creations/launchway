package access

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// BranchHolder is a program of an Organization whose right to its branches is another one once the roles of a developer and a maintainer push:
// a token, a service account, an agent or a deploy key that may write.
type BranchHolder struct {
	Kind string // token, service, agent or deploy_key
	ID   uuid.UUID
	Role string // empty for a deploy key
}

// branchHoldersPage is how many rows of a table one read of BranchHolders takes.
const branchHoldersPage = 1000

// BranchHolders lists them all, in the transaction given: first the tokens, then the accounts, then the keys. It reads what is there before
// the upgrade as well as after it, and writes nothing.
func BranchHolders(ctx context.Context, tx tenancy.Tx, org uuid.UUID, now time.Time) ([]BranchHolder, error) {
	return branchHolders(ctx, tx, org, now, branchHoldersPage)
}

func branchHolders(ctx context.Context, tx tenancy.Tx, org uuid.UUID, now time.Time, page int32) ([]BranchHolder, error) {
	q := tokendb.New(tx)
	var out []BranchHolder
	for after := uuid.Nil; ; {
		rows, err := q.ListBranchAuths(ctx, tokendb.ListBranchAuthsParams{OrgID: org, After: after, Now: now, PageSize: page})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out, after = append(out, BranchHolder{Kind: "token", ID: r.ID, Role: r.Role}), r.ID
		}
		if len(rows) < int(page) {
			break
		}
	}
	for after := uuid.Nil; ; {
		rows, err := q.ListBranchServiceAccounts(ctx, tokendb.ListBranchServiceAccountsParams{OrgID: org, After: after, PageSize: page})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out, after = append(out, BranchHolder{Kind: r.Kind, ID: r.ID, Role: r.Role}), r.ID
		}
		if len(rows) < int(page) {
			break
		}
	}
	for after := uuid.Nil; ; {
		ids, err := accessdb.New(tx).ListDeployKeysThatPush(ctx, accessdb.ListDeployKeysThatPushParams{OrganizationID: org, After: after, Now: now, PageSize: page})
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			out, after = append(out, BranchHolder{Kind: "deploy_key", ID: id}), id
		}
		if len(ids) < int(page) {
			return out, nil
		}
	}
}
