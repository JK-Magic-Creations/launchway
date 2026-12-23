package git

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// KindPullBranch is the job that brings the live pull requests that name a branch to where the branch is, after a push to it was followed. The
// follow gives them the commit the push with the largest number left, and the numbers need not be in the order Git made the pushes in
// (KindPullFollow), so what a branch is at is read, once for the branch and the push, whatever the number of pull requests.
//
// The job carries the number of the push it was queued for. A push is numbered after Git moved the branch, so the read, which is made after the
// push was numbered, sees every push numbered at or below it. A pull request that has followed no later push is therefore brought to what was
// read (SetPullsToBranchTip). One that has followed a later push is left alone, as the read may be older than that push. When the read moved a
// pull request, or left one alone that holds another commit, and pushes were numbered since, the job is queued again at the last number: a
// pull request made while the job ran may hold a newer commit than the one read, and the later read settles it. A read that moves nothing ends
// the series, so it does not go on for longer than the branch moves.
//
// The read must see every push that was recorded: it is a promise about the order of two things, and the disk of the Git server that took the
// pushes keeps it. A copy of the repository that lags behind that disk may not serve this read: it would answer with an older commit, which
// would be written over the newer one. If reads are ever spread over copies, this one goes to the one that takes the pushes, or to a copy that
// is known to hold the push numbered Order.
//
// A burst of pushes to one branch queues one read: while a read of the branch waits to start, the next push queues no other (branchKey). The
// one that waits carries the smaller number, and reads after the later push all the same: if that push left a pull request at another commit
// than the one read, the read is queued again at the last number, as above.
//
// The read has no transaction open; the short unit that writes takes the repository's pull lock first. A branch that is gone leaves the pull
// requests as they are. A read that cannot be made now is tried again as a retip is: after a wait that grows, at no cost of an attempt of the
// queue, for retipGiveUpAfter in all, and only while a live pull request names the branch. One such read waits for a branch, whatever the
// number of pushes that could not be read after: it reads after them all when it runs. When it is given up and pull requests followed pushes
// numbered after its own, those pushes have had no day of their own, so the tries begin again at the last number.
const KindPullBranch = "git.pull_branch"

// branchReadBudget is the longest one read of a branch may take, with its wait for a place in the Git role: it asks for one commit, so one that
// takes longer is of a storage that does not answer, and is tried again later.
const branchReadBudget = 10 * time.Second

// KindPullBranchEnded is the entry of a read of a branch that could not be made for retipGiveUpAfter and is not tried again.
const KindPullBranchEnded entry.Kind = "git.pull_branch_ended"

// branchTask names the branch to read and the number of the push it is read after. FirstAt is when the first job of the tries was queued.
type branchTask struct {
	Repository string    `json:"repository"`
	Branch     string    `json:"branch"`
	Order      int64     `json:"push_order"`
	Retries    int32     `json:"retries"`
	FirstAt    time.Time `json:"first_at"`
}

// branchKey is the deduplication key of the read of a branch: a name may be longer than a key, so the key holds a digest of it. A read that is to
// run now has one key for the branch, whatever the push. The read that is tried again has another, one for the branch too: it waits out a
// delay, and a new push must not be taken for it and wait too.
func branchKey(repository uuid.UUID, branch string, retries int32) string {
	key := "pull-branch/" + uuid.NewSHA1(repository, []byte(branch)).String()
	if retries > 0 {
		key += "/retry"
	}
	return key
}

// enqueueBranch queues the read of a branch after the push with the number given. At most one job that runs now and
// one that is tried again wait for a branch.
func (h *Hosting) enqueueBranch(ctx context.Context, u *work.Unit, repository uuid.UUID, branch string, order int64, first time.Time, retries int32) error {
	if h.jobs == nil {
		return nil
	}
	opts := []jobs.Option{jobs.DedupKey(branchKey(repository, branch, retries))}
	if retries > 0 {
		opts = append(opts, jobs.Delay(jobs.RetryDelay(int(retries)+1, retipBackoff, retipBackoffMax)))
	}
	_, err := h.jobs.EnqueueFor(ctx, u, KindPullBranch, branchTask{Repository: repository.String(), Branch: branch, Order: order, Retries: retries, FirstAt: first}, opts...)
	return err
}

func (h *Hosting) settleBranch(ctx context.Context, ref work.Ref, raw []byte) (jobs.Record, error) {
	return h.settleBranchFor(ctx, ref.Organization(), raw)
}

func (h *Hosting) settleBranchFor(ctx context.Context, org uuid.UUID, raw []byte) (jobs.Record, error) {
	var t branchTask
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("git: the payload of a read of a branch: %w", err)
	}
	repository, err := parseRepository(t.Repository)
	if err != nil {
		return nil, err
	}
	if t.Branch == "" || t.Order < 1 {
		return nil, fmt.Errorf("git: the read of a branch names no branch or no push: %q, %d", t.Branch, t.Order)
	}
	b, err := h.browser()
	if err != nil {
		return h.branchLater(repository, t), nil
	}
	budget, cancel := context.WithTimeout(ctx, branchReadBudget)
	defer cancel()
	tip, err := branchTip(budget, b, gitview.Caller{Key: "pull-branch/" + org.String(), Organization: org, Repository: repository}, t.Branch)
	if cerr := ctx.Err(); cerr != nil {
		return nil, cerr
	}
	switch {
	case err != nil:
		return h.branchLater(repository, t), nil
	case tip == "":
		return nil, nil
	}
	return func(ctx context.Context, u *work.Unit) error { return h.writeBranch(ctx, u, repository, t, tip) }, nil
}

// branchLater is the unit that ends a read that could not be made: it queues the next try, while a live pull request names the branch and the
// tries have not gone on for retipGiveUpAfter. After that it begins again at the last push when a pull request followed a later one than the
// push it reads after, and else ends, which is said in the entries.
func (h *Hosting) branchLater(repository uuid.UUID, t branchTask) jobs.Record {
	return func(ctx context.Context, u *work.Unit) error {
		q := gitdb.New(u.Tx())
		named, err := q.PullsNameBranch(ctx, gitdb.PullsNameBranchParams{OrgID: u.Organization(), RepositoryID: repository, Branch: t.Branch})
		if err != nil || !named {
			return err
		}
		if !t.FirstAt.IsZero() && u.Now().Sub(t.FirstAt) >= retipGiveUpAfter {
			// No commit has an empty id, so this asks whether any followed a later push, whatever it holds.
			later, lerr := q.PullsPastPushElsewhere(ctx, gitdb.PullsPastPushElsewhereParams{OrgID: u.Organization(), RepositoryID: repository, Branch: t.Branch, PushOrder: t.Order, Tip: ""})
			if lerr != nil {
				return lerr
			}
			if later {
				last, ferr := pushFloor(ctx, u)
				if ferr != nil {
					return ferr
				}
				return h.enqueueBranch(ctx, u, repository, t.Branch, last, u.Now(), 0)
			}
			return u.Record(ctx, entry.Entry{Kind: KindPullBranchEnded, Target: target(repository), Facts: map[string]any{"branch": t.Branch, "retries": int64(t.Retries)}})
		}
		return h.enqueueBranch(ctx, u, repository, t.Branch, t.Order, t.FirstAt, t.Retries+1)
	}
}

// writeBranch brings the pull requests to the commit the branch was read at, in one short unit that takes the repository's pull lock first and
// does database work only. A repository whose purge began after the read is left alone, as a push to it is.
func (h *Hosting) writeBranch(ctx context.Context, u *work.Unit, repository uuid.UUID, t branchTask, tip string) error {
	// The unit seals the payloads of the jobs it queues under the lock: the keys are in memory before it.
	if err := h.warmKeys(ctx, u); err != nil {
		return err
	}
	if there, err := enterPulls(ctx, u, repository); err != nil || !there {
		return err
	}
	q, org := gitdb.New(u.Tx()), u.Organization()
	moved, err := q.SetPullsToBranchTip(ctx, gitdb.SetPullsToBranchTipParams{OrgID: org, RepositoryID: repository, Branch: t.Branch, PushOrder: t.Order, Tip: tip, Now: u.Now()})
	if err != nil {
		return err
	}
	if len(moved) > 0 {
		if err = u.Record(ctx, entry.Entry{Kind: KindPullsRetipped, Target: target(repository), Facts: map[string]any{"branch": t.Branch, "tip": tip, "pulls": int64(len(moved))}}); err != nil {
			return err
		}
		if err = h.testPulls(ctx, u, repository, nil, movedFrom(t.Branch, moved)...); err != nil {
			return err
		}
		if err = h.reviseMoved(ctx, u, repository, t.Branch, u.Actor(), moved); err != nil {
			return err
		}
	}
	elsewhere, err := q.PullsPastPushElsewhere(ctx, gitdb.PullsPastPushElsewhereParams{OrgID: org, RepositoryID: repository, Branch: t.Branch, PushOrder: t.Order, Tip: tip})
	if err != nil || (!elsewhere && len(moved) == 0) {
		return err
	}
	last, err := pushFloor(ctx, u)
	if err != nil || last <= t.Order {
		return err
	}
	return h.enqueueBranch(ctx, u, repository, t.Branch, last, u.Now(), 0)
}

// movedFrom are the pull requests a new tip moved that have the branch as their source.
func movedFrom(branch string, moved []gitdb.SetPullsToBranchTipRow) []uuid.UUID {
	var out []uuid.UUID
	for _, m := range moved {
		if m.SourceBranch == branch {
			out = append(out, m.ID)
		}
	}
	return out
}
