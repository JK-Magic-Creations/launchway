package git

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// LiveRepositories says, for the server's wiring, which of the ids are repositories of the Organization, in the transaction of the
// call: true for a live one, false for one in the trash, and absent for one that is not there, purged or another Organization's.
func LiveRepositories(ctx context.Context, tx tenancy.Tx, org uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	rows, err := gitdb.New(tx).RepositoryStatesOf(ctx, gitdb.RepositoryStatesOfParams{OrgID: org, Ids: ids})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]bool, len(rows))
	for _, r := range rows {
		out[r.ID] = r.State == "live"
	}
	return out, nil
}
