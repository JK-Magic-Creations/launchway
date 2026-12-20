package git

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

const branchRefPrefix = "refs/heads/"

// zeroObject says an object id is the all-zero id Git uses for a ref that does not exist.
func zeroObject(id string) bool { return strings.Trim(id, "0") == "" }

// advancePulls gives every open pull request that the move of a branch touches a revision at the commits the move left (GIT-28): a
// push to the source moves its head, a push to the target moves its base, and a force push adds a revision and removes none. It runs in
// the unit that recorded the push, so the revision and the push exist together or not at all. A branch that was made or deleted, or a
// ref that is not a branch, changes no pull request.
func (h *Hosting) advancePulls(ctx context.Context, u *work.Unit, repository uuid.UUID, ref string, ids api.RefUpdate) error {
	branch, ok := strings.CutPrefix(ref, branchRefPrefix)
	if !ok || zeroObject(ids.New) || zeroObject(ids.Old) {
		return nil
	}
	q, org := gitdb.New(u.Tx()), u.Organization()
	live, err := q.LockLiveRepositoryPullsOnBranch(ctx, gitdb.LockLiveRepositoryPullsOnBranchParams{OrgID: org, RepositoryID: repository, Branch: branch})
	if err != nil || len(live) == 0 {
		return err
	}
	by := u.Actor()
	cmp := h.pullComparer(org, repository, by.Ref)
	for _, row := range live {
		if err = advanceOne(ctx, u, q, cmp, row, branch, ids); err != nil {
			return err
		}
	}
	return nil
}

// advanceOne gives one pull request its revision, when the push moved what it holds.
func advanceOne(ctx context.Context, u *work.Unit, q *gitdb.Queries, cmp pullComparer, row gitdb.GitPullRequest, branch string, ids api.RefUpdate) error {
	head, base := row.Head, row.Base
	if row.SourceBranch == branch {
		head = ids.New
	}
	if row.TargetBranch == branch {
		base = ids.New
	}
	if head == row.Head && base == row.Base {
		return nil
	}
	org, by := u.Organization(), u.Actor()
	forced := row.SourceBranch == branch && cmp.rewrote(ctx, ids.Old, ids.New)
	mergeBase := cmp.mergeBase(ctx, base, head, row.MergeBase)
	seq := row.RevisionCount + 1
	rid, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if err = q.AdvancePullRequest(ctx, gitdb.AdvancePullRequestParams{OrgID: org, ID: row.ID, Head: head, Base: base, MergeBase: mergeBase, Now: u.Now()}); err != nil {
		return err
	}
	if err = q.InsertPullRevision(ctx, gitdb.InsertPullRevisionParams{
		OrgID: org, ID: rid, PullRequestID: row.ID, Seq: seq, Head: head, Base: base, IsForced: forced, ActorKind: string(by.Kind), Actor: by.Ref, Now: u.Now(),
	}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindPullRevised, Target: pullTarget(row.ID), Facts: map[string]any{
		"number": int64(row.Number), "seq": int64(seq), "head": head, "base": base, "forced": forced,
	}})
}

// pullComparer reads what a push did to the history, from the repository's own storage; when the storage cannot be read the answers are
// the careful ones (a rewrite is assumed, and the merge base stays as it was).
type pullComparer struct {
	b Browser
	c gitview.Caller
}

func (h *Hosting) pullComparer(org, repository, by uuid.UUID) pullComparer {
	b, err := h.browser()
	if err != nil {
		return pullComparer{}
	}
	return pullComparer{b: b, c: gitview.Caller{Key: by.String(), Organization: org, Repository: repository}}
}

// rewrote says the new head does not contain the old one: a force push or a rebase.
func (p pullComparer) rewrote(ctx context.Context, oldID, newID string) bool {
	if p.b == nil {
		return true
	}
	got, err := p.b.Compare(ctx, p.c, gitview.CompareQuery{Base: oldID, Head: newID})
	return err != nil || got.Behind > 0
}

// mergeBase is the commit the head and the base share, or what it was when it cannot be read.
func (p pullComparer) mergeBase(ctx context.Context, base, head, was string) string {
	if p.b == nil {
		return was
	}
	got, err := p.b.Compare(ctx, p.c, gitview.CompareQuery{Base: base, Head: head})
	if err != nil || got.MergeBase == "" {
		return was
	}
	return got.MergeBase
}
