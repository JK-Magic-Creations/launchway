package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

const branchRefPrefix = "refs/heads/"

// zeroObject says an object id is the all-zero id Git uses for a ref that does not exist.
func zeroObject(id string) bool { return strings.Trim(id, "0") == "" }

// advancePulls records, for every live pull request that the move of a branch touches, the revision the push made (GIT-28): a push to the
// source moves its head, a push to the target moves its base. It does the cheap and certain part inside the push's unit, in one statement
// and with no Git process: the new commit ids are the next revision, marked as pending. What needs the repository's history (whether the
// push rewrote it, the merge base) is read afterwards by a job (settlePulls), a bounded page at a time, so a push to a branch that many
// pull requests name does a bounded amount of work. A branch that was made or deleted, or a ref that is not a branch, changes no pull request.
func (h *Hosting) advancePulls(ctx context.Context, u *work.Unit, repository uuid.UUID, ref string, ids api.RefUpdate) error {
	branch, ok := strings.CutPrefix(ref, branchRefPrefix)
	if !ok || zeroObject(ids.New) || zeroObject(ids.Old) {
		return nil
	}
	q := gitdb.New(u.Tx())
	if err := lockPullRepository(ctx, u, repository); err != nil {
		return err
	}
	moved, err := q.AdvancePullsOnBranch(ctx, gitdb.AdvancePullsOnBranchParams{OrgID: u.Organization(), RepositoryID: repository, Branch: branch, NewID: ids.New, Now: u.Now()})
	if err != nil || len(moved) == 0 {
		return err
	}
	if err = insertPendingRevisions(ctx, u, q, repository, branch, ids.Old, moved); err != nil {
		return err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindPullsMoved, Target: target(repository), Facts: map[string]any{"branch": branch, "pulls": int64(len(moved))}}); err != nil {
		return err
	}
	return h.enqueueSettle(ctx, u, repository, 0)
}

// lockPullRepository orders the units that open a pull request on a repository and the units that record a push to it, to the end of the
// unit: whichever comes second waits for the first. The opening takes it before it reads the branches, so a push that moves one meanwhile
// waits for the pull request to exist and moves it, or ran before and left the tips the opening reads.
func lockPullRepository(ctx context.Context, u *work.Unit, repository uuid.UUID) error {
	return gitdb.New(u.Tx()).LockPullRepository(ctx, gitdb.LockPullRepositoryParams{OrgID: u.Organization(), RepositoryID: repository})
}

// insertPendingRevisions gives each pull request a push moved its next revision, with the facts to be read afterwards pending: one statement
// whatever the number of pull requests. A pull request whose source is the branch was moved by its head, any other by its base.
func insertPendingRevisions(ctx context.Context, u *work.Unit, q *gitdb.Queries, repository uuid.UUID, branch, old string, moved []gitdb.AdvancePullsOnBranchRow) error {
	p := gitdb.InsertPendingPullRevisionsParams{OrgID: u.Organization(), RepositoryID: repository, OldID: old, ActorKind: string(u.Actor().Kind), Actor: u.Actor().Ref, Now: u.Now()}
	for _, m := range moved {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		side := "target"
		if m.SourceBranch == branch {
			side = "source"
		}
		p.Ids, p.PullRequestIds, p.Seqs = append(p.Ids, id), append(p.PullRequestIds, m.ID), append(p.Seqs, m.RevisionCount)
		p.Heads, p.Bases, p.Sides = append(p.Heads, m.Head), append(p.Bases, m.Base), append(p.Sides, side)
	}
	return q.InsertPendingPullRevisions(ctx, p)
}

// settlePage is how many revisions one run of the settle job reads the facts of, and settleAttempts how many times a revision is tried.
const (
	settlePage     = 20
	settleAttempts = 8
	settleBackoff  = 30 * time.Second
)

// KindPullSettle is the job that reads what pushes did to the history for the revisions they recorded.
const KindPullSettle = "git.pull_settle"

type settleTask struct {
	Repository string `json:"repository"`
}

// enqueueSettle queues the job that reads the facts of a repository's pending revisions. One job waits per repository and time.
func (h *Hosting) enqueueSettle(ctx context.Context, u *work.Unit, repository uuid.UUID, wait time.Duration) error {
	if h.jobs == nil {
		return nil
	}
	// One job of each kind waits per repository: a push that comes while one waits is heard by it, since it reads what is pending when it runs.
	key := "pull-settle/" + repository.String() + "/now"
	var opts []jobs.Option
	if wait > 0 {
		key = "pull-settle/" + repository.String() + "/later"
		opts = append(opts, jobs.Delay(wait))
	}
	opts = append(opts, jobs.DedupKey(key))
	_, err := h.jobs.EnqueueFor(ctx, u, KindPullSettle, settleTask{Repository: repository.String()}, opts...)
	return err
}

// settlePulls is the settle job: it reads, for a page of the pending revisions of a repository, whether the push rewrote history and the
// merge base, and writes them. A revision whose history cannot be read now stays pending, tried again after a wait and only a number of
// times; it is never marked as rewritten for want of an answer. It is safe to run twice: a revision is settled once.
func (h *Hosting) settlePulls(ctx context.Context, u *work.Unit, raw []byte) error {
	var t settleTask
	if err := json.Unmarshal(raw, &t); err != nil {
		return fmt.Errorf("git: the payload of a pull request settle: %w", err)
	}
	repository, err := uuid.Parse(t.Repository)
	if err != nil {
		return fmt.Errorf("git: the settle names no repository: %q", t.Repository)
	}
	q, org := gitdb.New(u.Tx()), u.Organization()
	rows, err := q.ListPendingPullRevisions(ctx, gitdb.ListPendingPullRevisionsParams{OrgID: org, RepositoryID: repository, MaxAttempts: settleAttempts, PageSize: settlePage})
	if err != nil {
		return err
	}
	cmp := h.pullComparer(org, repository, u.Actor().Ref)
	failed := false
	for _, r := range rows {
		forced, mergeBase, ok := cmp.read(ctx, r)
		if !ok {
			failed = true
			if err = q.FailPullRevision(ctx, gitdb.FailPullRevisionParams{OrgID: org, ID: r.ID}); err != nil {
				return err
			}
			if err = u.Record(ctx, entry.Entry{Kind: KindPullUnread, Target: pullTarget(r.PullRequestID), Facts: map[string]any{
				"number": int64(r.Number), "seq": int64(r.Seq), "attempts": int64(r.SettleAttempts + 1),
			}}); err != nil {
				return err
			}
			continue
		}
		if err = q.SettlePullRevision(ctx, gitdb.SettlePullRevisionParams{OrgID: org, ID: r.ID, IsForced: forced}); err != nil {
			return err
		}
		if mergeBase != "" {
			if err = q.SetPullMergeBase(ctx, gitdb.SetPullMergeBaseParams{OrgID: org, ID: r.PullRequestID, MergeBase: mergeBase, RevisionCount: r.Seq}); err != nil {
				return err
			}
		}
		if err = u.Record(ctx, entry.Entry{Kind: KindPullRevised, Target: pullTarget(r.PullRequestID), Facts: map[string]any{
			"number": int64(r.Number), "seq": int64(r.Seq), "head": r.Head, "base": r.Base, "forced": forced,
		}}); err != nil {
			return err
		}
	}
	left, err := q.CountPendingPullRevisions(ctx, gitdb.CountPendingPullRevisionsParams{OrgID: org, RepositoryID: repository, MaxAttempts: settleAttempts})
	if err != nil || left == 0 {
		return err
	}
	wait := time.Duration(0)
	if failed {
		wait = settleBackoff
	}
	return h.enqueueSettle(ctx, u, repository, wait)
}

// pullComparer reads what a push did to the history, from the repository's own storage.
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

// read says whether the push of a pending revision rewrote history and what the merge base is now. ok is false when the storage cannot be
// read (nothing is guessed then). A move of the source rewrote history when the new head does not contain the old one; an old tip that no
// ref reaches any more has been replaced, which is a rewrite too.
func (p pullComparer) read(ctx context.Context, r gitdb.ListPendingPullRevisionsRow) (forced bool, mergeBase string, ok bool) {
	if p.b == nil {
		return false, "", false
	}
	if r.PushedSide == "source" {
		got, err := p.b.Compare(ctx, p.c, gitview.CompareQuery{Base: r.PushedFrom, Head: r.Head})
		switch {
		case err == nil:
			forced = got.Behind > 0
		case errors.Is(err, gitview.ErrNotFound):
			forced = true
		default:
			return false, "", false
		}
	}
	got, err := p.b.Compare(ctx, p.c, gitview.CompareQuery{Base: r.Base, Head: r.Head})
	if err != nil {
		return false, "", false
	}
	return forced, got.MergeBase, true
}
