package git

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// KindPullFollow is the job that gives the live pull requests a push touched their next revision (GIT-28). It is the module's subscriber to
// its own signal git.ref_updated: the record of a push touches no pull request, takes no pull lock and so can never wait for one, and the
// signal it sent in its own unit makes this job, which runs after that unit committed.
//
// Delivery of a signal is at least once and in no order: two pushes to a branch can reach this job in either order, and one of them twice.
// A pull request keeps, for each of its two branches, the number the record gave the last push it followed (Order), and follows a push only
// when its number is larger: so a push that is delivered twice, or after a later one, moves no tip back.
//
// The numbers are given when a push is recorded, which is after Git moved the branch: two pushes that come together can be numbered in the
// other order than the one Git made them in, and the push with the largest number is then not the one the branch is at. The number alone does
// not say where a branch is; what shows that the numbers and Git may differ is a push that does not begin where the pull request is (Old is not
// the tip it held on that side), or one with a smaller number that left the branch at another commit than the pull request holds. For each
// pull request of which either is so, this job queues the read of the tips that an opening queues (git.pull_retip) at the numbers it leaves the
// pull request at, and that read, which is made after every push named here was made, brings it to where the branch is. A branch that was made
// begins at no commit, so it is always read: the signal of its making or deletion moves no tip itself, only the number of the push, and a pull
// request whose branch was deleted and made again is brought to the new tip by that read (a deletion leaves it as it is). A push that arrives in
// order begins where the pull request is, and costs no read.
//
// One case shows neither sign: two pushes that together leave the branch at the commit the pull request held, numbered in the other order, with
// the read that the first of them queued made before the second was delivered. The pull request is then one commit behind until the next push
// to the branch, or a reopening.
//
// The push that finds the tips it names already in place is followed too, by the number alone (a pull request made from a read of Git that
// already held the push, and a job that read the tips, see it as a later push than the one it read): a job that read the tips before this push
// checks the numbers have not moved (retipCurrent), and writes nothing it read when they have.
//
// A ref that is not a branch is nothing to follow (the signal of a ref whose name is not text, which Git allows and no pull request can name, is
// never sent: sendRefUpdated). A repository that is in the trash or being purged is left alone: nothing is pushed to it, and the push that was
// decided while it was live and recorded after it was trashed is the one race there is.
const KindPullFollow = "git.pull_follow"

func (h *Hosting) followPush(ctx context.Context, u *work.Unit, raw []byte) error {
	return h.followPushWith(ctx, u, raw, true)
}

// followPushWith is followPush that warms the keys before the lock only when warm is set: a test that holds the key service asks it to leave
// the key service alone, to see the locks of the unit without waiting for the call that is held.
func (h *Hosting) followPushWith(ctx context.Context, u *work.Unit, raw []byte, warm bool) error {
	ev, branch, err := readRefUpdated(raw)
	if err != nil || branch == "" {
		return err
	}
	ok, err := h.enterFollow(ctx, u, ev, branch, warm)
	if err != nil || !ok {
		return err
	}
	q, org := gitdb.New(u.Tx()), u.Organization()
	// A branch that was made or deleted moves no tip: only the numbers of the push.
	newID := ev.New
	if zeroObject(ev.New) || zeroObject(ev.Old) {
		newID = ""
	}
	moved, err := q.FollowPushOnPulls(ctx, gitdb.FollowPushOnPullsParams{OrgID: org, RepositoryID: ev.Repository, Branch: branch, NewID: newID, PushOrder: ev.Order, Now: u.Now()})
	if err != nil {
		return err
	}
	if err = h.recordFollowed(ctx, u, ev, branch, moved); err != nil {
		return err
	}
	return h.readUnsure(ctx, u, ev, branch, moved)
}

// recordFollowed says in the entries that pull requests followed the push, and gives the ones it moved their revisions.
func (h *Hosting) recordFollowed(ctx context.Context, u *work.Unit, ev RefUpdatedSignal, branch string, moved []gitdb.FollowPushOnPullsRow) error {
	if len(moved) == 0 {
		return nil
	}
	var gave []gitdb.FollowPushOnPullsRow
	for _, m := range moved {
		if m.Moved {
			gave = append(gave, m)
		}
	}
	// Every pull request that followed the push has the number of it written (a push that moved no tip, or made or deleted its branch, only
	// moves that), so the unit says what it did whatever the push did: how many pull requests it gave a revision may be none.
	if err := u.Record(ctx, entry.Entry{Kind: KindPullsMoved, Target: target(ev.Repository), Facts: map[string]any{"branch": branch, "pulls": int64(len(gave))}}); err != nil || len(gave) == 0 {
		return err
	}
	return h.reviseFollowed(ctx, u, ev, branch, gave)
}

// readUnsure queues the read of the tips of each pull request the numbers of the pushes do not place for sure: one the push moved, or only
// numbered, from another commit than the push says the branch was at, and one that followed a later push and holds another commit than this one
// left. The caller holds the repository's pull lock.
func (h *Hosting) readUnsure(ctx context.Context, u *work.Unit, ev RefUpdatedSignal, branch string, moved []gitdb.FollowPushOnPullsRow) error {
	var unsure []gitdb.GitPullRequest
	for _, m := range moved {
		if m.PreviousTip != ev.Old {
			unsure = append(unsure, gitdb.GitPullRequest{ID: m.ID, RepositoryID: ev.Repository, SourceBranch: m.SourceBranch, TargetBranch: m.TargetBranch, RevisionCount: m.RevisionCount,
				Head: m.Head, Base: m.Base, SourcePushOrder: m.SourcePushOrder, TargetPushOrder: m.TargetPushOrder})
		}
	}
	if at := leftAt(ev); at != "" {
		ahead, err := gitdb.New(u.Tx()).PullsAheadOfPush(ctx, gitdb.PullsAheadOfPushParams{OrgID: u.Organization(), RepositoryID: ev.Repository, Branch: branch, PushOrder: ev.Order, LeftAt: at})
		if err != nil {
			return err
		}
		unsure = append(unsure, ahead...)
	}
	for _, row := range unsure {
		if err := h.enqueueRetip(ctx, u, row, u.Now(), 0); err != nil {
			return err
		}
	}
	return nil
}

// leftAt is the commit the push left the branch at, and empty when it deleted it.
func leftAt(ev RefUpdatedSignal) string {
	if zeroObject(ev.New) {
		return ""
	}
	return ev.New
}

// enterFollow asks whether any live pull request has not followed a push as new as this one, or may be past it wrongly (the push to a branch no pull request names takes
// no lock), warms the keys when it is told to, takes the repository's pull lock, and says whether the repository is live: a repository in
// the trash or being purged is followed by no one.
func (h *Hosting) enterFollow(ctx context.Context, u *work.Unit, ev RefUpdatedSignal, branch string, warm bool) (bool, error) {
	q, org := gitdb.New(u.Tx()), u.Organization()
	follows, err := q.PullsToFollow(ctx, gitdb.PullsToFollowParams{OrgID: org, RepositoryID: ev.Repository, Branch: branch, PushOrder: ev.Order, LeftAt: leftAt(ev)})
	if err != nil || !follows {
		return false, err
	}
	// The keys are warmed before the lock: the unit seals the payload of the job it queues, which must not be a call to the key service made
	// while the lock is held.
	if warm {
		if err = h.warmKeys(ctx, u); err != nil {
			return false, err
		}
	}
	if err = lockPullRepository(ctx, u, ev.Repository); err != nil {
		return false, err
	}
	if _, err = q.LiveByID(ctx, gitdb.LiveByIDParams{OrgID: org, ID: ev.Repository}); err != nil {
		return false, ignoreNoRows(err)
	}
	return true, nil
}

// readRefUpdated reads the signal of a ref move and the branch it names: no branch when the ref is not a branch or the push has no number.
func readRefUpdated(raw []byte) (ev RefUpdatedSignal, branch string, err error) {
	var body module.SignalBody
	if err = json.Unmarshal(raw, &body); err != nil {
		return ev, "", fmt.Errorf("git: the payload of a pull request follow: %w", err)
	}
	if err = json.Unmarshal(body.Payload, &ev); err != nil {
		return ev, "", fmt.Errorf("git: the signal of a pull request follow: %w", err)
	}
	branch, ok := strings.CutPrefix(ev.Ref, branchRefPrefix)
	if !ok || ev.Order < 1 {
		return ev, "", nil
	}
	return ev, branch, nil
}

// reviseFollowed gives the pull requests the push moved their pending revisions, made by the pusher, and queues the read of them; the caller
// holds the repository's pull lock.
func (h *Hosting) reviseFollowed(ctx context.Context, u *work.Unit, ev RefUpdatedSignal, branch string, gave []gitdb.FollowPushOnPullsRow) error {
	by := u.Actor()
	if ev.Pusher != uuid.Nil && ev.PusherKind != "" {
		by = entry.Actor{Kind: entry.ActorKind(ev.PusherKind), Ref: ev.Pusher}
	}
	q := gitdb.New(u.Tx())
	if err := insertPendingRevisions(ctx, u, q, ev.Repository, branch, by, gave); err != nil {
		return err
	}
	// A push is a reason to try again the revisions of these pull requests that were given up on.
	pullIDs := make([]uuid.UUID, 0, len(gave))
	for _, m := range gave {
		pullIDs = append(pullIDs, m.ID)
	}
	if _, err := q.RenewUnreadPullRevisions(ctx, gitdb.RenewUnreadPullRevisionsParams{OrgID: u.Organization(), PullRequestIds: pullIDs}); err != nil {
		return err
	}
	return h.enqueueSettle(ctx, u, ev.Repository, 0)
}

// warmKeys reads the keys of the unit's Organization into memory, so that what the unit seals and opens after calls no key service. It is
// asked before a lock is taken; a module with no key service has nothing to warm.
func (h *Hosting) warmKeys(ctx context.Context, u *work.Unit) error {
	if h.sealer == nil {
		return nil
	}
	return h.sealer.WarmIn(ctx, u)
}
