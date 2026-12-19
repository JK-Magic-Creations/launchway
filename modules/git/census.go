package git

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// PlatformRepositories returns the ids of a page of the repositories of one Organization that live on the platform's Git server, live
// or in the trash, after an id and in id order: the repositories whose directories the server's start looks for on disk. The
// transaction is the Organization's own (the database shows it no other Organization's row), so a walk that opens one transaction for
// each Organization and each page sees each repository once and none of another Organization. A page shorter than size is the last.
func PlatformRepositories(ctx context.Context, tx tenancy.Tx, org, after uuid.UUID, size int32) ([]uuid.UUID, error) {
	rows, err := gitdb.New(tx).ReconcilePage(ctx, gitdb.ReconcilePageParams{OrgID: org, After: after, PageSize: size})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids, nil
}
