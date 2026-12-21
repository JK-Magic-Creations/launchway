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
// What makes that harmless is the number the record gave each push, which is larger for a push that came later, and which the signal
// carries (Order). A pull request keeps, for each of its two branches, the number of the last push it followed, and follows a push only
// when its number is larger: so a push that is delivered twice, or after a later one, changes nothing, and whatever the order of delivery
// each pull request ends at the tip of the push with the largest number it was given, which is the tip the branch has. The push that
// finds the tips it names already in place is followed too, by the number alone (a pull request made from a read of Git that already held
// the push, and a job that read the tips, see it as a later push than the one it read): a job that read the tips before this push checks
// the numbers have not moved (retipCurrent), and writes nothing when they have.
//
// A branch that was made or deleted moves no tip, as before: a pull request names no branch that is gone any more than a push to one changed it,
// and a branch made again (a live pull request kept the name of the one that was deleted) is caught up by the next push to it, which moves the
// pull request from the tip it holds to the tip the push left (the read of that revision compares the two heads, so a branch that was deleted
// and made again is not mistaken for a rewrite); only the number of the push moves, so that a job that read the tips earlier sees that a push came. A ref that is not a branch is nothing to follow
// (the signal of a ref whose name is not text, which Git allows and no pull request can name, is never sent: sendRefUpdated). A repository that is in the trash or being
// purged is left alone: nothing is pushed to it, and the push that was decided while it was live and recorded after it was trashed is
// the one race there is.
const KindPullFollow = "git.pull_follow"

func (h *Hosting) followPush(ctx context.Context, u *work.Unit, raw []byte) error {
	return h.followPushWith(ctx, u, raw, true)
}

// followPushWith is followPush that warms the keys before the lock only when warm is set: a test that holds the key service asks it to leave
// the key service alone, to see the locks of the unit without waiting for the call that is held.
func (h *Hosting) followPushWith(ctx context.Context, u *work.Unit, raw []byte, warm bool) error {
	var body module.SignalBody
	if err := json.Unmarshal(raw, &body); err != nil {
		return fmt.Errorf("git: the payload of a pull request follow: %w", err)
	}
	var ev RefUpdatedSignal
	if err := json.Unmarshal(body.Payload, &ev); err != nil {
		return fmt.Errorf("git: the signal of a pull request follow: %w", err)
	}
	branch, ok := strings.CutPrefix(ev.Ref, branchRefPrefix)
	if !ok || ev.Order < 1 {
		return nil
	}
	q, org := gitdb.New(u.Tx()), u.Organization()
	follows, err := q.PullsToFollow(ctx, gitdb.PullsToFollowParams{OrgID: org, RepositoryID: ev.Repository, Branch: branch, PushOrder: ev.Order})
	if err != nil || !follows {
		return err
	}
	// The keys are warmed before the lock: the unit seals the payload of the job it queues, which must not be a call to the key service made
	// while the lock is held.
	if warm {
		if err = h.warmKeys(ctx, u); err != nil {
			return err
		}
	}
	if err = lockPullRepository(ctx, u, ev.Repository); err != nil {
		return err
	}
	if _, err = q.LiveByID(ctx, gitdb.LiveByIDParams{OrgID: org, ID: ev.Repository}); err != nil {
		return ignoreNoRows(err)
	}
	// A branch that was made or deleted moves no tip: only the numbers of the push.
	newID := ev.New
	if zeroObject(ev.New) || zeroObject(ev.Old) {
		newID = ""
	}
	moved, err := q.FollowPushOnPulls(ctx, gitdb.FollowPushOnPullsParams{OrgID: org, RepositoryID: ev.Repository, Branch: branch, NewID: newID, PushOrder: ev.Order, Now: u.Now()})
	if err != nil {
		return err
	}
	var gave []gitdb.FollowPushOnPullsRow
	for _, m := range moved {
		if m.Moved {
			gave = append(gave, m)
		}
	}
	if len(moved) == 0 {
		return nil
	}
	// Every pull request that followed the push has the number of it written (a push that moved no tip, or made or deleted its branch, only
	// moves that), so the unit says what it did whatever the push did: how many pull requests it gave a revision may be none.
	if err = u.Record(ctx, entry.Entry{Kind: KindPullsMoved, Target: target(ev.Repository), Facts: map[string]any{"branch": branch, "pulls": int64(len(gave))}}); err != nil {
		return err
	}
	if len(gave) == 0 {
		return nil
	}
	by := u.Actor()
	if ev.Pusher != uuid.Nil && ev.PusherKind != "" {
		by = entry.Actor{Kind: entry.ActorKind(ev.PusherKind), Ref: ev.Pusher}
	}
	if err = insertPendingRevisions(ctx, u, q, ev.Repository, branch, by, gave); err != nil {
		return err
	}
	// A push is a reason to try again the revisions of these pull requests that were given up on.
	pullIDs := make([]uuid.UUID, 0, len(gave))
	for _, m := range gave {
		pullIDs = append(pullIDs, m.ID)
	}
	if _, err = q.RenewUnreadPullRevisions(ctx, gitdb.RenewUnreadPullRevisionsParams{OrgID: org, PullRequestIds: pullIDs}); err != nil {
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
