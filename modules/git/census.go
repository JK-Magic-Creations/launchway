package git

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// PlatformRepositories returns the ids of a page of the repositories of one Organization that live on the platform's Git server, live
// or in the trash, made before a time, after an id and in id order: the repositories whose directories the server's start looks for
// on disk. A repository made after the time is left out, so one made while the check runs does not fail it. The
// transaction is the Organization's own (the database shows it no other Organization's row), so a walk that opens one transaction for
// each Organization and each page sees each repository once and none of another Organization. A page shorter than size is the last.
func PlatformRepositories(ctx context.Context, tx tenancy.Tx, org, after uuid.UUID, before time.Time, size int32) ([]uuid.UUID, error) {
	ids, err := gitdb.New(tx).PlatformRepositoriesBefore(ctx, gitdb.PlatformRepositoriesBeforeParams{OrgID: org, After: after, Before: before, PageSize: size})
	if err != nil {
		return nil, err
	}
	return ids, nil
}
