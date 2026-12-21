package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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

// settlePage is how many revisions one run of the settle job takes to read, settleAttempts how many times a revision is taken, and
// settleLease how long a revision that was taken is left alone by the other runs: longer than the read job may run.
const (
	settlePage     = 20
	settleAttempts = 8
	settleBackoff  = 30 * time.Second
	settleLease    = 3 * time.Minute
	settleReadTime = 2 * time.Minute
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
}

type readTask struct {
	Repository string     `json:"repository"`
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
		key = "pull-settle/" + repository.String() + "/later"
		opts = append(opts, jobs.Delay(wait))
	}
	opts = append(opts, jobs.DedupKey(key))
	_, err := h.jobs.EnqueueFor(ctx, u, KindPullSettle, settleTask{Repository: repository.String()}, opts...)
	return err
}

func parseRepository(text string) (uuid.UUID, error) {
	repository, err := uuid.Parse(text)
	if err != nil {
		return uuid.Nil, fmt.Errorf("git: the pull request job names no repository: %q", text)
	}
	return repository, nil
}

// settlePulls is the first of the two jobs, a short one: it takes a page of the pending revisions of a repository (each marked as taken,
// its attempt counted, in one statement that locks only revisions) and queues the read of them. It reads no Git. When every pending
// revision is taken by a read that is still running it looks again after the lease, so a read that was lost is not forgotten.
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
		OrgID: org, RepositoryID: repository, MaxAttempts: settleAttempts, LeaseBefore: now.Add(-settleLease), PageSize: settlePage, Now: &now,
	})
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		left, cerr := q.CountPendingPullRevisions(ctx, gitdb.CountPendingPullRevisionsParams{OrgID: org, RepositoryID: repository, MaxAttempts: settleAttempts})
		if cerr != nil || left == 0 {
			return cerr
		}
		return h.enqueueSettle(ctx, u, repository, settleLease)
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindPullTaken, Target: target(repository), Facts: map[string]any{"revisions": int64(len(rows))}}); err != nil {
		return err
	}
	task := readTask{Repository: repository.String(), Revisions: make([]readItem, 0, len(rows))}
	for _, r := range rows {
		task.Revisions = append(task.Revisions, readItem{
			ID: r.ID.String(), PullRequest: r.PullRequestID.String(), Number: r.Number, Seq: r.Seq, Head: r.Head, Base: r.Base, Side: r.PushedSide,
			PreviousHead: r.PreviousHead, Attempts: r.SettleAttempts,
		})
	}
	if h.jobs == nil {
		return nil
	}
	_, err = h.jobs.EnqueueFor(ctx, u, KindPullRead, task)
	return err
}

// What a read found of a revision.
type readOutcome int

const (
	// outcomeSettled: the commits were read; whether the push rewrote history and the merge base are known.
	outcomeSettled readOutcome = iota
	// outcomeUnknown: the commits of the revision are no longer in the repository (a later push replaced them), so it can never be read.
	outcomeUnknown
	// outcomeUnread: the history could not be read this time, which counts as a failed attempt.
	outcomeUnread
	// outcomeLeft: the time of the run was over before the revision was tried; it is given back untouched.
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
// run: a revision it did not reach in that time is left for the next run, and one it tried and could not read costs an attempt.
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
	return func(ctx context.Context, u *work.Unit) error { return h.writeRead(ctx, u, repository, results) }, nil
}

// writeRead writes what a read found, in one short unit: each revision that is still pending and unchanged is settled, the revisions that
// could not be read are freed with their attempt kept, and those that were not reached are freed with theirs given back. The pull
// requests are written in the order of their ids, as a push writes them, so two writers never wait for each other in a circle.
func (h *Hosting) writeRead(ctx context.Context, u *work.Unit, repository uuid.UUID, results []readResult) error {
	q, org := gitdb.New(u.Tx()), u.Organization()
	// The pull lock first, as every unit that locks several pull requests takes it: a push to several refs locks the pull requests of its
	// refs in the order of the refs, this unit in the order of their ids, and only the lock keeps the two from waiting for each other.
	if err := lockPullRepository(ctx, u, repository); err != nil {
		return err
	}
	slices.SortFunc(results, func(a, b readResult) int {
		if c := strings.Compare(a.item.PullRequest, b.item.PullRequest); c != 0 {
			return c
		}
		return int(a.item.Seq) - int(b.item.Seq)
	})
	freed, returned, failed, err := writeResults(ctx, u, results)
	if err != nil {
		return err
	}
	if err = giveBack(ctx, u, repository, freed, returned); err != nil {
		return err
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

// giveBack frees the revisions that could not be read (their attempt is kept) and gives back the attempt of those that were not reached, and
// says so in an entry.
func giveBack(ctx context.Context, u *work.Unit, repository uuid.UUID, freed, returned []uuid.UUID) error {
	q, org := gitdb.New(u.Tx()), u.Organization()
	if len(freed) > 0 {
		if err := q.ReleasePullRevisions(ctx, gitdb.ReleasePullRevisionsParams{OrgID: org, Ids: freed}); err != nil {
			return err
		}
	}
	if len(returned) == 0 {
		return nil
	}
	if err := q.RefundPullRevisions(ctx, gitdb.RefundPullRevisionsParams{OrgID: org, Ids: returned}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindPullLeft, Target: target(repository), Facts: map[string]any{"revisions": int64(len(returned))}})
}

// writeResults settles what was read, one revision at a time, and says which revisions are to be freed (could not be read) and which are to
// be given back (not reached), and whether any could not be read.
func writeResults(ctx context.Context, u *work.Unit, results []readResult) ([]uuid.UUID, []uuid.UUID, bool, error) {
	q := gitdb.New(u.Tx())
	var freed, returned []uuid.UUID
	failed := false
	for _, r := range results {
		id, err := uuid.Parse(r.item.ID)
		if err != nil {
			return nil, nil, false, err
		}
		pull, err := uuid.Parse(r.item.PullRequest)
		if err != nil {
			return nil, nil, false, err
		}
		switch r.outcome {
		case outcomeLeft:
			returned = append(returned, id)
		case outcomeUnread:
			failed = true
			freed = append(freed, id)
			if err = u.Record(ctx, entry.Entry{Kind: KindPullUnread, Target: pullTarget(pull), Facts: map[string]any{
				"number": int64(r.item.Number), "seq": int64(r.item.Seq), "attempts": int64(r.item.Attempts),
			}}); err != nil {
				return nil, nil, false, err
			}
		default:
			if err = settleRevision(ctx, u, q, r, id, pull); err != nil {
				return nil, nil, false, err
			}
		}
	}
	return freed, returned, failed, nil
}

// settleRevision writes the facts read of one revision, unless another run settled it first.
func settleRevision(ctx context.Context, u *work.Unit, q *gitdb.Queries, r readResult, id, pull uuid.UUID) error {
	unknown := r.outcome == outcomeUnknown
	n, err := q.SettlePullRevision(ctx, gitdb.SettlePullRevisionParams{OrgID: u.Organization(), ID: id, IsForced: r.forced, IsUnknown: unknown, Head: r.item.Head, Base: r.item.Base})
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
	out := readResult{item: it, outcome: outcomeUnread}
	if p.b == nil {
		return out
	}
	got, err := p.b.Compare(ctx, p.c, gitview.CompareQuery{Base: it.Base, Head: it.Head})
	switch {
	case errors.Is(err, gitview.ErrNotFound):
		out.outcome = outcomeUnknown
		return out
	case err != nil:
		return out
	}
	out.mergeBase = got.MergeBase
	if it.Side == "source" && it.PreviousHead != "" {
		moved, merr := p.b.Compare(ctx, p.c, gitview.CompareQuery{Base: it.PreviousHead, Head: it.Head})
		switch {
		case merr == nil:
			out.forced = moved.Behind > 0
		case errors.Is(merr, gitview.ErrNotFound):
			out.forced = true
		default:
			return out
		}
	}
	out.outcome = outcomeSettled
	return out
}
