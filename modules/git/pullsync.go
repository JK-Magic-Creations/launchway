package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// The invariant of everything that touches pull requests, which the code and the tests hold (docs/architecture/git/review.md):
//
//	No Git read and no network call (the key service included) ever happens while a unit holds the repository's pull advisory lock
//	(lockPullRepository) or a lock of a row of git.pull_requests. And every unit that locks more than one pull request row takes the
//	repository's pull advisory lock FIRST.
//
// The first half means a unit that has something slow to do does it before it takes a lock: opening and reopening read the branches and
// seal and open the description first, edits and closes open and seal first and lock the row afterwards (refusing when its version moved
// meanwhile), and the jobs that read history (git.pull_read, git.pull_retip) are long jobs that read with no transaction and write in a
// short unit. A push that waits for the pull lock with the budget of a push record (five seconds) while it holds the Organization's push
// counter therefore never waits for a read. The second half means two units that write several pull requests, in whatever order each
// reaches them (a push to several refs, the write of a read that settled several revisions, a retip), never wait for each other in a
// circle: the one that comes second waits at the lock, holding no row.
const branchRefPrefix = "refs/heads/"

// zeroObject says an object id is the all-zero id Git uses for a ref that does not exist.
func zeroObject(id string) bool { return strings.Trim(id, "0") == "" }

// advancePulls records, for every live pull request that the move of a branch touches, the revision the push made (GIT-28): a push to the
// source moves its head, a push to the target moves its base. It does the cheap and certain part inside the push's unit, in one statement
// and with no Git process: the new commit ids are the next revision, marked as pending. What needs the repository's history (whether the
// push rewrote it, the merge base) is read afterwards by a job (settlePulls and readPulls), a bounded page at a time, so a push to a
// branch that many pull requests name does a bounded amount of work. A branch that was made or deleted, or a ref that is not a branch,
// changes no pull request. A push to a branch no live pull request names asks one indexed question and takes no lock of any pull request
// at all, so it never waits for a unit that holds one.
func (h *Hosting) advancePulls(ctx context.Context, u *work.Unit, repository uuid.UUID, ref string, ids api.RefUpdate, held *bool) error {
	branch, ok := movedBranch(ref, ids)
	if !ok {
		return nil
	}
	q := gitdb.New(u.Tx())
	named, err := q.PullNamesBranch(ctx, gitdb.PullNamesBranchParams{OrgID: u.Organization(), RepositoryID: repository, Branch: branch})
	if err != nil || !named {
		return err
	}
	// The push took the lock before its first ref when any ref named a pull request; a pull request opened since that check is the one case
	// where it takes it here, before any pull request row is locked.
	if !*held {
		if err = lockPullRepository(ctx, u, repository); err != nil {
			return err
		}
		*held = true
	}
	moved, err := q.AdvancePullsOnBranch(ctx, gitdb.AdvancePullsOnBranchParams{OrgID: u.Organization(), RepositoryID: repository, Branch: branch, NewID: ids.New, Now: u.Now()})
	if err != nil || len(moved) == 0 {
		return err
	}
	if err = insertPendingRevisions(ctx, u, q, repository, branch, moved); err != nil {
		return err
	}
	// A push is a reason to try again the revisions of these pull requests that were given up on.
	pullIDs := make([]uuid.UUID, 0, len(moved))
	for _, m := range moved {
		pullIDs = append(pullIDs, m.ID)
	}
	if _, err = q.RenewUnreadPullRevisions(ctx, gitdb.RenewUnreadPullRevisionsParams{OrgID: u.Organization(), PullRequestIds: pullIDs}); err != nil {
		return err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindPullsMoved, Target: target(repository), Facts: map[string]any{"branch": branch, "pulls": int64(len(moved))}}); err != nil {
		return err
	}
	return h.enqueueSettle(ctx, u, repository, 0)
}

// movedBranch is the branch a ref update moved, when it moved one that existed before and after: a ref that is not a branch, and a branch that
// was made or deleted, change no pull request.
func movedBranch(ref string, ids api.RefUpdate) (string, bool) {
	branch, ok := strings.CutPrefix(ref, branchRefPrefix)
	if !ok || zeroObject(ids.New) || zeroObject(ids.Old) {
		return "", false
	}
	return branch, true
}

// lockPullPushed takes the pull lock of the repository once, for a push that moves several refs, before the first ref is advanced, when any
// of them is a branch a live pull request names (one indexed question over all the push's branches). It says whether it took it. A push
// that moves no branch a pull request names takes no lock of any pull request, so it never waits for a unit that holds one.
func lockPullPushed(ctx context.Context, u *work.Unit, repository uuid.UUID, updates map[string]api.RefUpdate) (bool, error) {
	var branches []string
	for name, ids := range updates {
		if branch, ok := movedBranch(name, ids); ok && utf8.ValidString(branch) {
			branches = append(branches, branch)
		}
	}
	if len(branches) == 0 {
		return false, nil
	}
	named, err := gitdb.New(u.Tx()).PullsNameAnyBranch(ctx, gitdb.PullsNameAnyBranchParams{OrgID: u.Organization(), RepositoryID: repository, Branches: branches})
	if err != nil || !named {
		return false, err
	}
	return true, lockPullRepository(ctx, u, repository)
}

// lockPullRepository orders the units that open or reopen a pull request on a repository and the units that record a push to a branch a
// pull request names, to the end of the unit: whichever comes second waits for the first. The unit that makes a pull request live takes it
// after it has read the branches, for the short time it needs to check that they did not move meanwhile and to write the pull request.
func lockPullRepository(ctx context.Context, u *work.Unit, repository uuid.UUID) error {
	return gitdb.New(u.Tx()).LockPullRepository(ctx, gitdb.LockPullRepositoryParams{OrgID: u.Organization(), RepositoryID: repository})
}

// insertPendingRevisions gives each pull request a push moved its next revision, with the facts to be read afterwards pending: one statement
// whatever the number of pull requests. A pull request whose source is the branch was moved by its head, any other by its base.
func insertPendingRevisions(ctx context.Context, u *work.Unit, q *gitdb.Queries, repository uuid.UUID, branch string, moved []gitdb.AdvancePullsOnBranchRow) error {
	p := gitdb.InsertPendingPullRevisionsParams{OrgID: u.Organization(), RepositoryID: repository, ActorKind: string(u.Actor().Kind), Actor: u.Actor().Ref, Now: u.Now()}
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
// longer than the read job may run. A read that cannot be made for any other cause (the role is not ready or busy, a transport error, a run
// that ran out of its time) is put off with a wait that doubles from settleBackoff to settleBackoffMax and costs no attempt.
const (
	settlePage       = 20
	settleAttempts   = 8
	settleBackoff    = 30 * time.Second
	settleBackoffMax = 5 * time.Minute
	settleLease      = 3 * time.Minute
	settleReadTime   = 2 * time.Minute
)

// unreadTooLarge is the reason a revision is given up on: its read was too large or took longer than a read may, which is the revision's own.
const unreadTooLarge = "too_large"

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
	// One job of each kind waits per repository: a push that comes while one waits is heard by it, since it reads what is pending when it runs.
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
// one statement that locks only revisions, and no attempt charged) and queues the read of them. It reads no Git. It also queues itself to
// run again after the lease, so a read job that was lost (it never wrote) is not forgotten: its revisions are taken again then, and the
// claim they were taken under no longer lets the lost job write them. When nothing could be taken it looks again when the first pending
// revision may be.
func (h *Hosting) settlePulls(ctx context.Context, u *work.Unit, raw []byte) error {
	var t settleTask
	if err := json.Unmarshal(raw, &t); err != nil {
		return fmt.Errorf("git: the payload of a pull request settle: %w", err)
	}
	repository, err := parseRepository(t.Repository)
	if err != nil {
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
	// outcomeUnread: the read failed for a cause that is the revision's own (an answer too large, a read that took longer than a read may):
	// it costs an attempt, and the revision is given up on at the cap.
	outcomeUnread
	// outcomeLater: the read could not be made for a cause that is not the revision's (the role not ready or busy, a transport error): it
	// costs no attempt and waits, longer each time, before it is taken again.
	outcomeLater
	// outcomeLeft: the time of the run was over before the revision was tried, or while it was: it is given back untouched, to be taken at once.
	outcomeLeft
)

type readResult struct {
	item      readItem
	outcome   readOutcome
	forced    bool
	mergeBase string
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
	cmp := h.pullComparer(org, repository)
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
		results = append(results, cmp.read(budget, item))
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return func(ctx context.Context, u *work.Unit) error {
		return h.writeRead(ctx, u, repository, t.ClaimedAt, results)
	}, nil
}

// writeRead writes what a read found, in one short unit that does database work only: each revision that is still pending under the claim
// is settled, the revisions whose read failed for their own cause are charged an attempt (and given up on at the cap), those that could not
// be read for another cause are put off, and those that were not reached are freed. It takes the repository's pull lock first, as every
// unit that writes several pull requests does (the invariant at the top of this file), and writes the pull requests in the order of their ids.
func (h *Hosting) writeRead(ctx context.Context, u *work.Unit, repository uuid.UUID, claimed time.Time, results []readResult) error {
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
	if err = giveBack(ctx, u, repository, claimed, back); err != nil {
		return err
	}
	return h.enqueueNextSettle(ctx, u, repository)
}

// givenBack are the revisions of a run that are not settled, by what happens to each.
type givenBack struct {
	charged  []readItem
	deferred []readItem
	left     []uuid.UUID
}

// giveBack charges, defers or frees the revisions that were not settled, and says so in the entries.
func giveBack(ctx context.Context, u *work.Unit, repository uuid.UUID, claimed time.Time, back givenBack) error {
	q, org := gitdb.New(u.Tx()), u.Organization()
	if len(back.charged) > 0 {
		ids, err := itemIDs(back.charged)
		if err != nil {
			return err
		}
		rows, err := q.ChargePullRevisions(ctx, gitdb.ChargePullRevisionsParams{OrgID: org, MaxAttempts: settleAttempts, Reason: unreadTooLarge, ClaimedAt: claimed, Ids: ids})
		if err != nil {
			return err
		}
		gaveUp := map[uuid.UUID]bool{}
		for _, r := range rows {
			gaveUp[r.ID] = r.IsUnread
		}
		for _, it := range back.charged {
			id, pull := parseOrNil(it.ID), parseOrNil(it.PullRequest)
			if err = u.Record(ctx, entry.Entry{Kind: KindPullUnread, Target: pullTarget(pull), Facts: map[string]any{
				"number": int64(it.Number), "seq": int64(it.Seq), "attempts": int64(it.Attempts + 1), "given_up": gaveUp[id],
			}}); err != nil {
				return err
			}
		}
	}
	if err := deferItems(ctx, u, claimed, back.deferred); err != nil {
		return err
	}
	if len(back.left) > 0 {
		if err := q.ReleasePullRevisions(ctx, gitdb.ReleasePullRevisionsParams{OrgID: org, ClaimedAt: claimed, Ids: back.left}); err != nil {
			return err
		}
	}
	if n := len(back.left) + len(back.deferred); n > 0 {
		return u.Record(ctx, entry.Entry{Kind: KindPullLeft, Target: target(repository), Facts: map[string]any{"revisions": int64(n)}})
	}
	return nil
}

// deferItems puts off the revisions whose read could not be made, each until the wait its number of deferrals gives, which doubles up to a few minutes.
func deferItems(ctx context.Context, u *work.Unit, claimed time.Time, items []readItem) error {
	byWait := map[time.Duration][]readItem{}
	for _, it := range items {
		wait := backoffAfter(it.Deferrals, settleBackoff, settleBackoffMax)
		byWait[wait] = append(byWait[wait], it)
	}
	for wait, group := range byWait {
		ids, err := itemIDs(group)
		if err != nil {
			return err
		}
		if err = gitdb.New(u.Tx()).DeferPullRevisions(ctx, gitdb.DeferPullRevisionsParams{OrgID: u.Organization(), After: u.Now().Add(wait), ClaimedAt: claimed, Ids: ids}); err != nil {
			return err
		}
	}
	return nil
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
		case outcomeLater:
			back.deferred = append(back.deferred, r.item)
		case outcomeUnread:
			back.charged = append(back.charged, r.item)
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
			out.forced = moved.Behind > 0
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

// cut says whether a read ended because the time of the whole run was over (and makes the revision one that was left): whatever error it
// ended with, for a read that the run's time ended says nothing of the revision.
func (r *readResult) cut(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() == nil {
		return false
	}
	r.outcome = outcomeLeft
	return true
}

// failed says what a read that could not be made means: an answer too large, or a read that took longer than a read may, is the revision's own
// and costs an attempt; the role not being ready or busy, a transport error or any other failure is not, and the read is put off.
func (r readResult) failed(err error) readResult {
	r.outcome = outcomeLater
	if errors.Is(err, gitview.ErrTooLarge) {
		r.outcome = outcomeUnread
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
