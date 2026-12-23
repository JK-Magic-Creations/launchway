package git

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// keepBranchPush keeps who pushed a branch last, for a pull request that somebody else opens from it. It comes after the push took its number, at a
// row every push of the Organization takes first, so two pushes of the same branches wait in one order. A name that is not text is no pull request's.
func keepBranchPush(ctx context.Context, u *work.Unit, repository uuid.UUID, name string, ids api.RefUpdate, by pusher) error {
	branch, ok := strings.CutPrefix(name, branchRefPrefix)
	if !ok || branch == "" || !utf8.ValidString(branch) {
		return nil
	}
	q := gitdb.New(u.Tx())
	if zeroObject(ids.New) {
		return q.ForgetBranchPush(ctx, gitdb.ForgetBranchPushParams{OrgID: u.Organization(), RepositoryID: repository, Branch: branch})
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return q.RecordBranchPush(ctx, gitdb.RecordBranchPushParams{OrgID: u.Organization(), ID: id, RepositoryID: repository, Branch: branch,
		Commit: ids.New, ActorKind: by.kind, Actor: by.id, Now: u.Now()})
}

// branchPusher is who left a branch at a commit, or nobody when that is not known: the push is older than the record of it, or not recorded yet.
func branchPusher(ctx context.Context, u *work.Unit, repository uuid.UUID, branch, commit string) (pulls.Party, error) {
	row, err := gitdb.New(u.Tx()).BranchPusher(ctx, gitdb.BranchPusherParams{OrgID: u.Organization(), RepositoryID: repository, Branch: branch, Commit: commit})
	if tenancy.IsNoRows(err) {
		return pulls.Party{}, nil
	}
	if err != nil {
		return pulls.Party{}, err
	}
	return pulls.Party{Kind: row.ActorKind, ID: row.Actor}, nil
}

// asPusher is a pusher as a revision keeps it: nothing when it is not known who pushed.
func asPusher(p pulls.Party) (kind *string, id *uuid.UUID) {
	if p.ID == uuid.Nil {
		return nil, nil
	}
	return &p.Kind, &p.ID
}
