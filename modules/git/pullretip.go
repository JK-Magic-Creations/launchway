package git

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// KindPullRetip is the job that brings a pull request that was just made live (opened, or reopened) to the tips its branches are at now. A pull
// request that follows a push is brought to the branch by the read of that branch instead (git.pull_branch).
//
// A push that moves a branch gives a revision to the live pull requests that name it. A pull request being opened or reopened reads its
// branches with no lock, and the push that lands between that read and the commit of the pull request finds no pull request that names the
// branch, so it leaves nothing for it. Closing that gap with a lock held across the read would make every push wait for Git, so the unit that
// makes the pull request live queues this job instead, and the job reads the tips again, with no transaction open (it is a long job, as
// git.pull_read is), then takes the lock of the repository for the short unit that writes what it found.
//
// It writes only while the pull request is still live and is still at the revision, the commits and the push numbers the job was queued for:
// a push that came after has been followed by the pull request (a revision of its own, or, when the commits it names are the ones the pull
// request holds, only the push's number, which the job sees), and what the job read may be older than that push. That is the case of a branch
// that goes from A to B and back to A: the pull request made from a read at A is at A again after the second push, the job read B in between,
// and writing B would leave it behind the branch. The job then writes nothing it read, and when the pull request is not at the tips it read it
// is queued again at what the pull request is now: a read that was asked for because the numbers were not sure is not lost to a push that
// moved them. A source or target branch that is gone when it
// reads is left as it is: a pull request names no branch that is gone any more than a push to one would have changed it, and the next push
// or reopening sees what the branch is then. A read that cannot be made now (the role is not ready or busy, a transport error, the time the
// run may spend over) is no failure of the pull request: the job is queued again after a wait that grows to a few minutes, and it costs no
// attempt of the queue, as a read of the revisions settled by git.pull_read does not either.
const KindPullRetip = "git.pull_retip"

// The tries have an end: a job that has been queued again for retipGiveUpAfter, counted from the first, is not queued again, and says so in
// the entries; the pull request is as it was, and the next push or reopening brings it to the tips.
const (
	retipBackoff     = 15 * time.Second
	retipBackoffMax  = 5 * time.Minute
	retipGiveUpAfter = 24 * time.Hour
)

// KindPullRetipEnded is the entry of a retip that could not read the branches for retipGiveUpAfter and is not tried again.
const KindPullRetipEnded entry.Kind = "git.pull_retip_ended"

// retipTask names the pull request a retip is for and what the unit that queued it stored: the revision count and the commits.
type retipTask struct {
	Repository  string `json:"repository"`
	PullRequest string `json:"pull_request"`
	Source      string `json:"source_branch"`
	Target      string `json:"target_branch"`
	Revision    int32  `json:"revision_count"`
	Head        string `json:"head"`
	Base        string `json:"base"`
	// SourceOrder and TargetOrder are the push numbers the pull request had followed when the job was queued, and FirstAt is when the first job of the
	// series was queued: the tries end retipGiveUpAfter after it.
	SourceOrder int64     `json:"source_push_order"`
	TargetOrder int64     `json:"target_push_order"`
	Retries     int32     `json:"retries"`
	FirstAt     time.Time `json:"first_at"`
}

// backoffAfter is how long a read waits to be tried again after it has been tried n times without being made: doubling from base, up to max.
func backoffAfter(n int32, base, limit time.Duration) time.Duration {
	d := base
	for range n {
		if d >= limit/2 {
			return limit
		}
		d *= 2
	}
	return min(d, limit)
}

// enqueueRetip queues the read of the tips of a pull request that was made live, in the unit that made it live.
func (h *Hosting) enqueueRetip(ctx context.Context, u *work.Unit, row gitdb.GitPullRequest, first time.Time, retries int32) error {
	if h.jobs == nil {
		return nil
	}
	var opts []jobs.Option
	if retries > 0 {
		opts = append(opts, jobs.Delay(backoffAfter(retries, retipBackoff, retipBackoffMax)))
	}
	// One job waits for a pull request at a revision and a pair of push numbers: queued twice for the same, it is read once.
	opts = append(opts, jobs.DedupKey(fmt.Sprintf("pull-retip/%s/%d/%d/%d/%d", row.ID, row.RevisionCount, row.SourcePushOrder, row.TargetPushOrder, retries)))
	_, err := h.jobs.EnqueueFor(ctx, u, KindPullRetip, retipTask{
		Repository: row.RepositoryID.String(), PullRequest: row.ID.String(), Source: row.SourceBranch, Target: row.TargetBranch,
		Revision: row.RevisionCount, Head: row.Head, Base: row.Base, SourceOrder: row.SourcePushOrder, TargetOrder: row.TargetPushOrder, Retries: retries, FirstAt: first,
	}, opts...)
	return err
}

func (h *Hosting) retipPull(ctx context.Context, ref work.Ref, raw []byte) (jobs.Record, error) {
	return h.retipPullFor(ctx, ref.Organization(), raw)
}

func (h *Hosting) retipPullFor(ctx context.Context, org uuid.UUID, raw []byte) (jobs.Record, error) {
	var t retipTask
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("git: the payload of a pull request retip: %w", err)
	}
	repository, err := parseRepository(t.Repository)
	if err != nil {
		return nil, err
	}
	if _, err = uuid.Parse(t.PullRequest); err != nil {
		return nil, fmt.Errorf("git: the pull request retip names no pull request: %q", t.PullRequest)
	}
	b, err := h.browser()
	if err != nil {
		return h.retipLater(t), nil
	}
	budget, cancel := context.WithTimeout(ctx, h.cfg.PullSettleBudget)
	defer cancel()
	tips, err := readTips(budget, b, gitview.Caller{Key: "pull-retip/" + org.String(), Organization: org, Repository: repository}, t.Source, t.Target)
	if cerr := ctx.Err(); cerr != nil {
		return nil, cerr
	}
	switch {
	case err != nil:
		return h.retipLater(t), nil
	case tips.goneSource || tips.goneTarget:
		return nil, nil
	}
	return func(ctx context.Context, u *work.Unit) error { return h.writeRetip(ctx, u, repository, t, tips) }, nil
}

// retipLater is the unit that ends a retip whose read could not be made: it queues the next try, while the pull request is still live.
func (h *Hosting) retipLater(t retipTask) jobs.Record {
	return func(ctx context.Context, u *work.Unit) error {
		id, err := uuid.Parse(t.PullRequest)
		if err != nil {
			return err
		}
		row, err := gitdb.New(u.Tx()).GetPullRequestByID(ctx, gitdb.GetPullRequestByIDParams{OrgID: u.Organization(), ID: id})
		if err != nil {
			return ignoreNoRows(err)
		}
		return h.retipAgain(ctx, u, row, t)
	}
}

// retipAgain queues the next try of a retip at what the pull request is now, after a wait that grows with the tries, unless it is no longer live
// or the tries have gone on for retipGiveUpAfter, which is said in the entries.
func (h *Hosting) retipAgain(ctx context.Context, u *work.Unit, row gitdb.GitPullRequest, t retipTask) error {
	if !pullLive(row) {
		return nil
	}
	if !t.FirstAt.IsZero() && u.Now().Sub(t.FirstAt) >= retipGiveUpAfter {
		return u.Record(ctx, entry.Entry{Kind: KindPullRetipEnded, Target: pullTarget(row.ID), Facts: map[string]any{"number": int64(row.Number), "retries": int64(t.Retries)}})
	}
	return h.enqueueRetip(ctx, u, row, t.FirstAt, t.Retries+1)
}

// pullLive says whether a pull request is open or queued, which is when it follows its branches.
func pullLive(row gitdb.GitPullRequest) bool {
	return pulls.State(row.State) == pulls.Open || pulls.State(row.State) == pulls.Queued
}

// retipCurrent says whether a pull request is still live and still at the revision and commits a retip was queued for.
func retipCurrent(row gitdb.GitPullRequest, t retipTask) bool {
	return pullLive(row) && row.RevisionCount == t.Revision && row.Head == t.Head && row.Base == t.Base &&
		row.SourcePushOrder == t.SourceOrder && row.TargetPushOrder == t.TargetOrder
}

// writeRetip gives the pull request the revision of the tips the job read, in one short unit that takes the repository's pull lock first and
// does database work only: exactly what a push to the branch would have done for it (followPush), if the pull request is still live and
// still at what the job was queued for and the tips read are not what it holds.
func (h *Hosting) writeRetip(ctx context.Context, u *work.Unit, repository uuid.UUID, t retipTask, tips tipsRead) error {
	id, err := uuid.Parse(t.PullRequest)
	if err != nil {
		return err
	}
	// The unit seals the payload of the job it queues under the lock: the keys are in memory before it.
	if err = h.warmKeys(ctx, u); err != nil {
		return err
	}
	if err = lockPullRepository(ctx, u, repository); err != nil {
		return err
	}
	q := gitdb.New(u.Tx())
	row, err := q.LockPullRequestByID(ctx, gitdb.LockPullRequestByIDParams{OrgID: u.Organization(), ID: id})
	if err != nil {
		return ignoreNoRows(err)
	}
	if tips.head == row.Head && tips.base == row.Base {
		return nil
	}
	if !retipCurrent(row, t) {
		return h.retipAgain(ctx, u, row, t)
	}
	next, err := q.SetPullRequestTips(ctx, gitdb.SetPullRequestTipsParams{OrgID: u.Organization(), ID: row.ID, Version: row.Version, Head: tips.head, Base: tips.base, PushFloor: 0, Now: u.Now()})
	if err != nil {
		return err
	}
	side := "target"
	if tips.head != row.Head {
		side = "source"
	}
	if err = addRetipRevision(ctx, u, row, next.RevisionCount, tips, side); err != nil {
		return err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindPullRetipped, Target: pullTarget(row.ID), Facts: map[string]any{
		"number": int64(row.Number), "seq": int64(next.RevisionCount), "head": tips.head, "base": tips.base,
	}}); err != nil {
		return err
	}
	if side == "source" {
		if err = h.testPulls(ctx, u, repository, nil, row.ID); err != nil {
			return err
		}
	}
	return h.enqueueSettle(ctx, u, repository, 0)
}

// addRetipRevision adds the revision of the tips that were read, with who pushed the commit when that is known, to be settled by the job.
func addRetipRevision(ctx context.Context, u *work.Unit, row gitdb.GitPullRequest, seq int32, tips tipsRead, side string) error {
	p := gitdb.InsertPendingPullRevisionsParams{OrgID: u.Organization(), RepositoryID: row.RepositoryID, ActorKind: string(u.Actor().Kind), Actor: u.Actor().Ref, Now: u.Now()}
	pushed, err := branchPusher(ctx, u, row.RepositoryID, row.SourceBranch, tips.head)
	if err != nil {
		return err
	}
	p.PusherKind, p.Pusher = asPusher(pushed)
	if err = addPendingRevision(&p, row.ID, seq, tips.head, tips.base, side); err != nil {
		return err
	}
	q := gitdb.New(u.Tx())
	if err = q.InsertPendingPullRevisions(ctx, p); err != nil {
		return err
	}
	_, err = q.RenewUnreadPullRevisions(ctx, gitdb.RenewUnreadPullRevisionsParams{OrgID: u.Organization(), PullRequestIds: []uuid.UUID{row.ID}})
	return err
}

// ignoreNoRows is nil for the answer of a read that found no row, which for a job is a pull request that is gone: there is nothing to write.
func ignoreNoRows(err error) error {
	if tenancy.IsNoRows(err) {
		return nil
	}
	return err
}
