package main

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// gitRepositories tells the identity part which repositories the Git part holds for an Organization, in the transaction of the call: a
// deploy key names live repositories only.
type gitRepositories struct{}

func (gitRepositories) States(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]access.RepositoryState, error) {
	live, err := git.LiveRepositories(ctx, tx, org, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]access.RepositoryState, len(live))
	for id, isLive := range live {
		if isLive {
			out[id] = access.RepositoryLive
		} else {
			out[id] = access.RepositoryTrashed
		}
	}
	return out, nil
}

// coveredRefs tells the pipelines part what the refs named for a pipeline's secrets cover in its repository, as Git has them now. source is
// the Git of this server, or of the one that keeps the repositories.
func coveredRefs(source func() (git.Browser, bool)) pipelines.CoveredFunc {
	return func(ctx context.Context, org, repository uuid.UUID, covers func(ref string) bool, limit int) (pipelines.CoveredRefs, error) {
		got, err := git.Covered(ctx, source, org, repository, covers, limit)
		out := pipelines.CoveredRefs{Branches: got.Branches, AllBranches: got.AllBranches, Tags: got.Tags}
		for _, r := range got.First {
			out.First = append(out.First, pipelines.CoveredRef(r))
		}
		return out, err
	}
}
