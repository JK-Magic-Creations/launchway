package main

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// gitRepositories tells the identity part which repositories the Git part holds for an Organization, in the transaction of the call: a
// deploy key names live repositories only.
type gitRepositories struct{}

func (gitRepositories) States(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]access.RepositoryState, error) {
	rows, err := gitdb.New(tx).RepositoryStatesOf(ctx, gitdb.RepositoryStatesOfParams{OrgID: org, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]access.RepositoryState, len(rows))
	for _, r := range rows {
		if r.State == "live" {
			out[r.ID] = access.RepositoryLive
		} else {
			out[r.ID] = access.RepositoryTrashed
		}
	}
	return out, nil
}
