package git

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// The invariant of everything that touches pull requests, which the code and the tests hold (docs/architecture/git/review.md):
//
//	(i)   The record of a push touches no pull request and takes no pull lock: it writes its entries, numbers the push, sends the signal
//	      git.ref_updated and marks the mirrors due, and nothing else. A pull request follows a push in a job of its own (followPush),
//	      a subscriber of that signal, in a unit that starts after the record committed.
//	(ii)  No Git read ever happens while a unit holds the repository's pull advisory lock (lockPullRepository) or a lock of a row of
//	      git.pull_requests.
//	(iii) No call to the key provider ever happens while a unit holds either: sealing and opening with a key that is in memory is allowed,
//	      so a unit that will seal or open under a lock (the payload of a job it queues, the answer kept for a retry, a description) first
//	      warms the Organization's keys (warmKeys) and takes the lock after.
//	(iv)  Every unit that locks more than one pull request row takes the repository's pull advisory lock FIRST, whatever order its rows
//	      come in: the write of a read of the history, a retip, the write of a read of a branch, the follow of a push, the purge of a repository. The erasure of an
//	      Organization is the one exception, and it is no exception to the reason: see eraseRows in git.go.
//
// A unit that has something slow to do does it before it takes a lock: opening and reopening read the branches and seal and open the
// description first, edits and closes open and seal first and lock the row afterwards (refusing when its version moved meanwhile), and the
// jobs that read history (git.pull_read, git.pull_retip, git.pull_branch) are long jobs that read with no transaction and write in a short unit. The record
// of a push, which has five seconds and holds the Organization's push counter, never waits for a pull request at all. Two units that write
// several pull requests, in whatever order each reaches them, never wait for each other in a circle: the one that comes second waits at
// the lock, holding no row.
const branchRefPrefix = "refs/heads/"

// zeroObject says an object id is the all-zero id Git uses for a ref that does not exist.
func zeroObject(id string) bool { return strings.Trim(id, "0") == "" }

// lockPullRepository orders, to the end of the unit, the units that write pull requests of a repository: the ones that open or reopen one
// (after they have read the branches, for the short time they need to write the pull request), the one that follows a push, the writes of a
// read of the history, of a retip and of a branch, the claim of the revisions to read, and the purge. Whichever comes second waits for the first, holding no pull request row.
func lockPullRepository(ctx context.Context, u *work.Unit, repository uuid.UUID) error {
	return gitdb.New(u.Tx()).LockPullRepository(ctx, gitdb.LockPullRepositoryParams{OrgID: u.Organization(), RepositoryID: repository})
}

// insertPendingRevisions gives each pull request a move of the branch reached its next revision, made by the actor given, with the facts to be read afterwards pending: one statement
// whatever the number of pull requests. A pull request whose source is the branch was moved by its head, any other by its base.
func insertPendingRevisions(ctx context.Context, u *work.Unit, q *gitdb.Queries, repository uuid.UUID, branch string, by entry.Actor, moved []gitdb.SetPullsToBranchTipRow) error {
	p := gitdb.InsertPendingPullRevisionsParams{OrgID: u.Organization(), RepositoryID: repository, ActorKind: string(by.Kind), Actor: by.Ref, Now: u.Now()}
	for _, m := range moved {
		side := "target"
		if m.SourceBranch == branch {
			side = "source"
		}
		if err := addPendingRevision(&p, m.ID, m.RevisionCount, m.Head, m.Base, side); err != nil {
			return err
		}
	}
	return q.InsertPendingPullRevisions(ctx, p)
}

// addPendingRevision adds the revision of a pull request to the lists of the statement that records pending revisions.
func addPendingRevision(p *gitdb.InsertPendingPullRevisionsParams, pull uuid.UUID, seq int32, head, base, side string) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	p.Ids, p.PullRequestIds, p.Seqs = append(p.Ids, id), append(p.PullRequestIds, pull), append(p.Seqs, seq)
	p.Heads, p.Bases, p.Sides = append(p.Heads, head), append(p.Bases, base), append(p.Sides, side)
	return nil
}

// settlePage is how many revisions one run of the settle job takes to read, settleAttempts how many times the read of a revision may fail
// for a cause of its own before it is given up on, and settleLease how long a revision that was taken is left alone by the other runs:
// longer than the read job may run. A read that cannot be made for any other cause (the role is not ready or busy, a transport error) is
// put off with a wait that doubles from settleBackoff to settleBackoffMax and costs no attempt, for at most settleGiveUpAfter in all: a
// revision whose read could not be made for that long is given up on, unread, with the reason unavailable, and a push, a reopening or a
// retip tries it again. The revision a run ran out of time on is left alone for settleReleaseBackoff, so the run that follows takes the
// others first. A read that failed for a cause of the revision's own is tried again after a wait that doubles from settleChargeBackoff to
// settleBackoffMax, so the attempts of a revision that cannot be read are spread and not spent one after the other at once.
const (
	settlePage           = 20
	settleAttempts       = 8
	settleBackoff        = 30 * time.Second
	settleBackoffMax     = 5 * time.Minute
	settleLease          = 3 * time.Minute
	settleReadTime       = 2 * time.Minute
	settleGiveUpAfter    = 24 * time.Hour
	settleReleaseBackoff = 5 * time.Second
	settleChargeBackoff  = 5 * time.Second
)

// The reasons a revision is given up on, which a person sees: the read of it was too large, took longer than a read may, or a Git command of
// it keeps failing (each the revision's own, after settleAttempts tries), or it could not be made for a day (unavailable).
const (
	unreadTooLarge    = "too_large"
	unreadTooSlow     = "too_slow"
	unreadGitFailed   = "git_failed"
	unreadUnavailable = "unavailable"
)

// The two jobs that read what pushes did to the history for the revisions they recorded. The first takes a page of pending revisions in
// a short unit and queues the second with them; the second reads the history with no transaction open, under a time of its own, and writes
// what it found in one short unit.
const (
	KindPullSettle = "git.pull_settle"
	KindPullRead   = "git.pull_read"
)

type settleTask struct {
	Repository string `json:"repository"`
}

// readItem is a revision a settle job took, with what the read needs of it.
type readItem struct {
	ID           string `json:"id"`
	PullRequest  string `json:"pull_request"`
	Number       int32  `json:"number"`
	Seq          int32  `json:"seq"`
	Head         string `json:"head"`
	Base         string `json:"base"`
	Side         string `json:"side"`
	PreviousHead string `json:"previous_head"`
	Attempts     int32  `json:"attempts"`
	Deferrals    int32  `json:"deferrals"`
}

// readTask is what a settle job hands the read job: the revisions it took, under one claim. The claim is the time they were taken at, and
// only the job that holds it releases or settles them.
type readTask struct {
	Repository string     `json:"repository"`
	ClaimedAt  time.Time  `json:"claimed_at"`
	Revisions  []readItem `json:"revisions"`
}

// enqueueSettle queues the job that takes the pending revisions of a repository to read. One job waits per repository and time.
func (h *Hosting) enqueueSettle(ctx context.Context, u *work.Unit, repository uuid.UUID, wait time.Duration) error {
	if h.jobs == nil {
		return nil
	}
	// One job of each kind waits per repository: a push that comes while one waits is heard by it, since it reads what is pending when it runs. A
	// job that waited when the push queued its own, and starts before the push commits, would find nothing and end, and no other would be
	// queued: so every unit that queues one holds the repository's pull lock, and the job takes that lock before it looks (settlePulls).
	key := "pull-settle/" + repository.String() + "/now"
	var opts []jobs.Option
	if wait > 0 {
		key = "pull-settle/" + repository.String() + "/later/" + strconv.Itoa(int(wait.Seconds()))
		opts = append(opts, jobs.Delay(wait))
	}
	opts = append(opts, jobs.DedupKey(key))
	_, err := h.jobs.EnqueueFor(ctx, u, KindPullSettle, settleTask{Repository: repository.String()}, opts...)
	return err
}

// enqueueNextSettle queues the next run for when the first pending revision of the repository may be taken, and none when nothing is pending.
func (h *Hosting) enqueueNextSettle(ctx context.Context, u *work.Unit, repository uuid.UUID) error {
	next, err := gitdb.New(u.Tx()).NextPullRevisionDue(ctx, gitdb.NextPullRevisionDueParams{OrgID: u.Organization(), RepositoryID: repository, LeaseSeconds: settleLease.Seconds(), Now: u.Now()})
	if err != nil || next.Pending == 0 {
		return err
	}
	return h.enqueueSettle(ctx, u, repository, max(next.Due.Sub(u.Now()), 0).Round(time.Second))
}

func parseRepository(text string) (uuid.UUID, error) {
	repository, err := uuid.Parse(text)
	if err != nil {
		return uuid.Nil, fmt.Errorf("git: the pull request job names no repository: %q", text)
	}
	return repository, nil
}

// settlePulls is the first of the two jobs, a short one: it takes a page of the pending revisions of a repository (each marked as taken, in
// one statement, and no attempt charged) and queues the read of them. It reads no Git. It also queues itself to
// run again after the lease, so a read job that was lost (it never wrote) is not forgotten: its revisions are taken again then, and the
// claim they were taken under no longer lets the lost job write them. When nothing could be taken it looks again when the first pending
// revision may be. It takes the repository's pull lock before it looks: a unit that gave revisions, and queued no job of its own because this one
// was waiting, holds the lock until it commits, so its revisions are seen here (enqueueSettle).
func (h *Hosting) settlePulls(ctx context.Context, u *work.Unit, raw []byte) error {
	var t settleTask
	if err := json.Unmarshal(raw, &t); err != nil {
		return fmt.Errorf("git: the payload of a pull request settle: %w", err)
	}
	repository, err := parseRepository(t.Repository)
	if err != nil {
		return err
	}
	// The unit seals the payloads of the jobs it queues under the lock: the keys are in memory before it.
	if err = h.warmKeys(ctx, u); err != nil {
		return err
	}
	if err = lockPullRepository(ctx, u, repository); err != nil {
		return err
	}
	q, org, now := gitdb.New(u.Tx()), u.Organization(), u.Now()
	rows, err := q.ClaimPendingPullRevisions(ctx, gitdb.ClaimPendingPullRevisionsParams{
		OrgID: org, RepositoryID: repository, LeaseBefore: now.Add(-settleLease), PageSize: settlePage, Now: now,
	})
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return h.enqueueNextSettle(ctx, u, repository)
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindPullTaken, Target: target(repository), Facts: map[string]any{"revisions": int64(len(rows))}}); err != nil {
		return err
	}
	task := readTask{Repository: repository.String(), ClaimedAt: now, Revisions: make([]readItem, 0, len(rows))}
	for _, r := range rows {
		task.Revisions = append(task.Revisions, readItem{
			ID: r.ID.String(), PullRequest: r.PullRequestID.String(), Number: r.Number, Seq: r.Seq, Head: r.Head, Base: r.Base, Side: r.PushedSide,
			PreviousHead: r.PreviousHead, Attempts: r.SettleAttempts, Deferrals: r.SettleDeferrals,
		})
	}
	if h.jobs == nil {
		return nil
	}
	if _, err = h.jobs.EnqueueFor(ctx, u, KindPullRead, task); err != nil {
		return err
	}
	return h.enqueueSettle(ctx, u, repository, settleLease)
}

// What a read found of a revision.
type readOutcome int

const (
	// outcomeSettled: the commits were read; whether the push rewrote history and the merge base are known.
	outcomeSettled readOutcome = iota
	// outcomeUnknown: the commits of the revision are no longer in the repository (a later push replaced them), so it can never be read.
	outcomeUnknown
	// outcomeUnread: the read failed for a cause that is the revision's own (an answer too large, a read that took longer than a read may, a
	// Git command that fails): it costs an attempt, and the revision is given up on at the cap, with the reason.
	outcomeUnread
	// outcomeLater: the read could not be made for a cause that is not the revision's (the role not ready or busy, a transport error): it
	// costs no attempt and waits, longer each time, before it is taken again, for at most settleGiveUpAfter.
	outcomeLater
	// outcomeLeft: the time of the run was over before the revision was tried: it is given back untouched, to be taken at once.
	outcomeLeft
	// outcomeCut: the time of the run was over while the revision was being read: it is given back at no cost and left alone for a moment,
	// so the next run takes the others first.
	outcomeCut
)

type readResult struct {
	item      readItem
	outcome   readOutcome
	forced    bool
	mergeBase string
	// reason is why an unread revision could not be read (unreadTooLarge, unreadTooSlow, unreadGitFailed).
	reason string
}

// readPulls is the second job, of the long form: it reads the history for each revision the first took, with no transaction open, and
// returns the short unit that writes what it found. The whole run spends at most PullSettleBudget on Git, far under the time the job may
// run: a revision it did not reach in that time, or was reading when the time was over, is left for the next run at no cost.
func (h *Hosting) readPulls(ctx context.Context, ref work.Ref, raw []byte) (jobs.Record, error) {
	return h.readPullsFor(ctx, ref.Organization(), raw)
}

func (h *Hosting) readPullsFor(ctx context.Context, org uuid.UUID, raw []byte) (jobs.Record, error) {
	var t readTask
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("git: the payload of a pull request read: %w", err)
	}
	repository, err := parseRepository(t.Repository)
	if err != nil {
		return nil, err
	}
	history := h.pullComparer(org, repository)
	budget, cancel := context.WithTimeout(ctx, h.cfg.PullSettleBudget)
	defer cancel()
	results := make([]readResult, 0, len(t.Revisions))
	for _, item := range t.Revisions {
		if budget.Err() != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			results = append(results, readResult{item: item, outcome: outcomeLeft})
			continue
		}
		results = append(results, history.read(budget, item))
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return func(ctx context.Context, u *work.Unit) error {
		return h.writeRead(ctx, u, repository, t.ClaimedAt, results)
	}, nil
}

// writeRead writes what a read found, in one short unit that does database work only: each revision that is still pending under the claim
// is settled, the revisions whose read failed for their own cause are charged an attempt and wait (and are given up on at the cap), those that could not
// be read for another cause are put off, and those that were not reached are freed. It takes the repository's pull lock first, as every
// unit that writes several pull requests does (the invariant at the top of this file), after it warmed the keys, which seal the next job it
// queues, and writes the pull requests in the order of their ids.
func (h *Hosting) writeRead(ctx context.Context, u *work.Unit, repository uuid.UUID, claimed time.Time, results []readResult) error {
	if err := h.warmKeys(ctx, u); err != nil {
		return err
	}
	if err := lockPullRepository(ctx, u, repository); err != nil {
		return err
	}
	slices.SortFunc(results, func(a, b readResult) int {
		if c := strings.Compare(a.item.PullRequest, b.item.PullRequest); c != 0 {
			return c
		}
		return int(a.item.Seq) - int(b.item.Seq)
	})
	back, err := writeResults(ctx, u, claimed, results)
	if err != nil {
		return err
	}
	if err = h.placeAfter(ctx, u, results); err != nil {
		return err
	}
	if err = giveBack(ctx, u, repository, claimed, back); err != nil {
		return err
	}
	return h.enqueueNextSettle(ctx, u, repository)
}

// placeAfter queues the look for the comments of each pull request a revision of which was read.
func (h *Hosting) placeAfter(ctx context.Context, u *work.Unit, results []readResult) error {
	last := ""
	for _, r := range results { // in the order of the pull requests
		if r.outcome != outcomeSettled || r.item.PullRequest == last {
			continue
		}
		last = r.item.PullRequest
		if err := h.enqueuePlace(ctx, u, parseOrNil(last)); err != nil {
			return err
		}
	}
	return nil
}

// givenBack are the revisions of a run that are not settled, by what happens to each.
type givenBack struct {
	charged  []readResult
	deferred []readItem
	left     []uuid.UUID
	cut      []uuid.UUID
}

// giveBack charges, defers or frees the revisions that were not settled, and says so in the entries.
func giveBack(ctx context.Context, u *work.Unit, repository uuid.UUID, claimed time.Time, back givenBack) error {
	if err := chargeItems(ctx, u, claimed, back.charged); err != nil {
		return err
	}
	if err := deferItems(ctx, u, claimed, back.deferred); err != nil {
		return err
	}
	q, org := gitdb.New(u.Tx()), u.Organization()
	if len(back.left) > 0 {
		if err := q.ReleasePullRevisions(ctx, gitdb.ReleasePullRevisionsParams{OrgID: org, ClaimedAt: claimed, Ids: back.left}); err != nil {
			return err
		}
	}
	if len(back.cut) > 0 {
		after := u.Now().Add(settleReleaseBackoff)
		if err := q.ReleasePullRevisions(ctx, gitdb.ReleasePullRevisionsParams{OrgID: org, ClaimedAt: claimed, Ids: back.cut, After: &after}); err != nil {
			return err
		}
	}
	if n := len(back.left) + len(back.cut) + len(back.deferred); n > 0 {
		return u.Record(ctx, entry.Entry{Kind: KindPullLeft, Target: target(repository), Facts: map[string]any{"revisions": int64(n)}})
	}
	return nil
}

// chargeItems charges each revision whose read failed for a cause of its own an attempt, and gives up on the ones that reach the cap, one
// statement for each reason and number of attempts, which says how long the revision then waits.
func chargeItems(ctx context.Context, u *work.Unit, claimed time.Time, items []readResult) error {
	type charge struct {
		reason   string
		attempts int32
	}
	groups := map[charge][]readResult{}
	for _, r := range items {
		key := charge{r.reason, r.item.Attempts}
		groups[key] = append(groups[key], r)
	}
	for _, key := range slices.SortedFunc(maps.Keys(groups), func(a, b charge) int {
		return cmp.Or(strings.Compare(a.reason, b.reason), cmp.Compare(a.attempts, b.attempts))
	}) {
		group, reason := groups[key], key.reason
		ids, err := resultIDs(group)
		if err != nil {
			return err
		}
		rows, err := gitdb.New(u.Tx()).ChargePullRevisions(ctx, gitdb.ChargePullRevisionsParams{
			OrgID: u.Organization(), MaxAttempts: settleAttempts, Reason: reason, ClaimedAt: claimed, Ids: ids,
			After: u.Now().Add(jobs.RetryDelay(int(key.attempts)+1, settleChargeBackoff, settleBackoffMax)),
		})
		if err != nil {
			return err
		}
		gaveUp := map[uuid.UUID]bool{}
		for _, r := range rows {
			gaveUp[r.ID] = r.IsUnread
		}
		for _, r := range group {
			if err = recordUnread(ctx, u, r.item, r.item.Attempts+1, gaveUp[parseOrNil(r.item.ID)], reason); err != nil {
				return err
			}
		}
	}
	return nil
}

// recordUnread says in the entries that a read of a revision failed for a cause of its own, or that the revision was given up on.
func recordUnread(ctx context.Context, u *work.Unit, it readItem, attempts int32, givenUp bool, reason string) error {
	return u.Record(ctx, entry.Entry{Kind: KindPullUnread, Target: pullTarget(parseOrNil(it.PullRequest)), Facts: map[string]any{
		"number": int64(it.Number), "seq": int64(it.Seq), "attempts": int64(attempts), "given_up": givenUp, "reason": reason,
	}})
}

// deferItems puts off the revisions whose read could not be made, each until the wait its number of deferrals gives, which doubles up to a few
// minutes. A revision that has been put off for settleGiveUpAfter is given up on instead (unread, unavailable), which is said in the entries.
func deferItems(ctx context.Context, u *work.Unit, claimed time.Time, items []readItem) error {
	// One wait is drawn for each number of deferrals, so that those with the same are written together.
	byDeferrals := map[int32][]readItem{}
	for _, it := range items {
		byDeferrals[it.Deferrals] = append(byDeferrals[it.Deferrals], it)
	}
	for _, deferrals := range slices.Sorted(maps.Keys(byDeferrals)) {
		group, wait := byDeferrals[deferrals], jobs.RetryDelay(int(deferrals)+1, settleBackoff, settleBackoffMax)
		ids, err := itemIDs(group)
		if err != nil {
			return err
		}
		rows, err := gitdb.New(u.Tx()).DeferPullRevisions(ctx, gitdb.DeferPullRevisionsParams{
			OrgID: u.Organization(), After: u.Now().Add(wait), Now: u.Now(), GiveUpAfterSeconds: settleGiveUpAfter.Seconds(), Reason: unreadUnavailable, ClaimedAt: claimed, Ids: ids,
		})
		if err != nil {
			return err
		}
		gaveUp := map[uuid.UUID]bool{}
		for _, r := range rows {
			gaveUp[r.ID] = r.IsUnread
		}
		for _, it := range group {
			if gaveUp[parseOrNil(it.ID)] {
				if err = recordUnread(ctx, u, it, it.Attempts, true, unreadUnavailable); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func resultIDs(rs []readResult) ([]uuid.UUID, error) {
	items := make([]readItem, 0, len(rs))
	for _, r := range rs {
		items = append(items, r.item)
	}
	return itemIDs(items)
}

func itemIDs(items []readItem) ([]uuid.UUID, error) {
	out := make([]uuid.UUID, 0, len(items))
	for _, it := range items {
		id, err := uuid.Parse(it.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

// writeResults settles what was read, one revision at a time, and says which revisions are to be charged, put off or freed.
func writeResults(ctx context.Context, u *work.Unit, claimed time.Time, results []readResult) (givenBack, error) {
	q := gitdb.New(u.Tx())
	var back givenBack
	for _, r := range results {
		id, err := uuid.Parse(r.item.ID)
		if err != nil {
			return back, err
		}
		pull, err := uuid.Parse(r.item.PullRequest)
		if err != nil {
			return back, err
		}
		switch r.outcome {
		case outcomeLeft:
			back.left = append(back.left, id)
		case outcomeCut:
			back.cut = append(back.cut, id)
		case outcomeLater:
			back.deferred = append(back.deferred, r.item)
		case outcomeUnread:
			back.charged = append(back.charged, r)
		default:
			if err = settleRevision(ctx, u, q, claimed, r, id, pull); err != nil {
				return back, err
			}
		}
	}
	return back, nil
}

// settleRevision writes the facts read of one revision, unless another run settled it first or took it after this one's lease. What guards
// a revision from being settled twice is the claim: only the job that holds the claim it was taken under writes it, and only while it is pending.
func settleRevision(ctx context.Context, u *work.Unit, q *gitdb.Queries, claimed time.Time, r readResult, id, pull uuid.UUID) error {
	unknown := r.outcome == outcomeUnknown
	n, err := q.SettlePullRevision(ctx, gitdb.SettlePullRevisionParams{OrgID: u.Organization(), ID: id, IsForced: r.forced, IsUnknown: unknown, ClaimedAt: claimed})
	if err != nil || n == 0 {
		return err
	}
	if r.mergeBase != "" {
		if err = q.SetPullMergeBase(ctx, gitdb.SetPullMergeBaseParams{OrgID: u.Organization(), ID: pull, MergeBase: r.mergeBase, RevisionCount: r.item.Seq}); err != nil {
			return err
		}
	}
	return u.Record(ctx, entry.Entry{Kind: KindPullRevised, Target: pullTarget(pull), Facts: map[string]any{
		"number": int64(r.item.Number), "seq": int64(r.item.Seq), "head": r.item.Head, "base": r.item.Base, "forced": r.forced, "unknown": unknown,
	}})
}

// pullComparer reads what a push did to the history, from the repository's own storage.
type pullComparer struct {
	b Browser
	c gitview.Caller
}

// pullComparer is the reader of the history for the work of the Organization in a repository: its calls are counted against the
// Organization as a whole and not against any person, as no person is waiting for them.
func (h *Hosting) pullComparer(org, repository uuid.UUID) pullComparer {
	b, err := h.browser()
	if err != nil {
		return pullComparer{}
	}
	return pullComparer{b: b, c: gitview.Caller{Key: "pull-settle/" + org.String(), Organization: org, Repository: repository}}
}

// read says what the push of a pending revision did: the merge base now, and whether it rewrote history. Nothing is guessed: a storage
// that cannot be read leaves the revision unread, and a rewrite is only what the commits show. A move of the source rewrote history when
// the new head does not contain the head of the revision before it (what the pull request was at; not the commit the branch was at
// before the push, which a branch deleted and made again, or moved while the pull request was closed, does not share). A head that is
// no longer in the repository cannot be compared with anything: the revision is unknown, never forced. A previous head that no ref
// reaches any more, while the new head is readable, has been replaced, which is a rewrite.
func (p pullComparer) read(ctx context.Context, it readItem) readResult {
	out := readResult{item: it, outcome: outcomeLater}
	if p.b == nil {
		return out
	}
	got, err := p.b.Compare(ctx, p.c, gitview.CompareQuery{Base: it.Base, Head: it.Head})
	if out.cut(ctx, err) {
		return out
	}
	if commitMissing(err) {
		out.outcome = outcomeUnknown
		return out
	}
	if err != nil {
		return out.failed(err)
	}
	out.mergeBase = got.MergeBase
	if it.Side == "source" && it.PreviousHead != "" {
		moved, merr := p.b.Compare(ctx, p.c, gitview.CompareQuery{Base: it.PreviousHead, Head: it.Head})
		switch {
		case out.cut(ctx, merr):
			return out
		case merr == nil:
			out.forced = moved.MergeBase != moved.Base // the count may be missing
		case commitMissing(merr):
			out.forced = true
		default:
			return out.failed(merr)
		}
	}
	out.outcome = outcomeSettled
	return out
}

// commitMissing says an error is a commit that is not there, which is all that makes a revision unknown or a rewrite: a repository that is
// not there says nothing of the commits, and leaves the revision pending.
func commitMissing(err error) bool {
	return errors.Is(err, gitview.ErrNotFound) && !errors.Is(err, gitview.ErrNoRepository)
}

// cut says whether a read ended because the time of the whole run was over (and makes the revision one that was cut off, given back at no
// cost): whatever error it ended with, for a read that the run's time ended says nothing of the revision.
func (r *readResult) cut(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() == nil {
		return false
	}
	r.outcome = outcomeCut
	return true
}

// failed says what a read that could not be made means: an answer too large, a read that took longer than a read may, and a Git command that
// fails are the revision's own and cost an attempt (each with its reason); the role not being ready or busy, a transport error or any other
// failure is not, and the read is put off. A Git that was killed is a failed command and a role that is not ready: that is asked first.
func (r readResult) failed(err error) readResult {
	r.outcome = outcomeUnread
	switch {
	case errors.Is(err, gitview.ErrNotReady):
		r.outcome = outcomeLater
	case errors.Is(err, gitview.ErrTooSlow):
		r.reason = unreadTooSlow
	case errors.Is(err, gitview.ErrTooLarge):
		r.reason = unreadTooLarge
	case errors.Is(err, gitview.ErrCommandFailed):
		r.reason = unreadGitFailed
	default:
		r.outcome = outcomeLater
	}
	return r
}

// parseOrNil is the id a text names, or the zero id when it names none: the ids of a read task were written by the module itself.
func parseOrNil(text string) uuid.UUID {
	id, err := uuid.Parse(text)
	if err != nil {
		return uuid.Nil
	}
	return id
}
