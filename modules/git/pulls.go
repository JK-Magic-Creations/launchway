package git

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// The pull requests of a repository (docs/architecture/git/review.md). The rules of their life are in modules/git/pulls; this file keeps
// them, seals what a customer wrote, and records every decision.

const (
	// TargetPull is the kind of target of every entry about a pull request.
	TargetPull = "git.pull_request"

	pullBodyTable  = "git.pull_requests"
	pullBodyColumn = "body_sealed"
)

// The kinds of entry about pull requests. No entry holds a title or a description: a pull request is named by its number and its id.
const (
	KindPullOpened    entry.Kind = "git.pull_opened"
	KindPullEdited    entry.Kind = "git.pull_edited"
	KindPullReady     entry.Kind = "git.pull_ready"
	KindPullDrafted   entry.Kind = "git.pull_drafted"
	KindPullClosed    entry.Kind = "git.pull_closed"
	KindPullReopened  entry.Kind = "git.pull_reopened"
	KindPullRevised   entry.Kind = "git.pull_revised"
	KindPullsMoved    entry.Kind = "git.pulls_moved"
	KindPullRetipped  entry.Kind = "git.pull_retipped"
	KindPullsRetipped entry.Kind = "git.pulls_retipped"
	KindPullUnread    entry.Kind = "git.pull_revision_unread"
	KindPullTaken     entry.Kind = "git.pull_revisions_taken"
	KindPullLeft      entry.Kind = "git.pull_revisions_left"
)

func pullKinds() []entry.Spec {
	number := entry.Field{Name: "number", Type: entry.FieldInt}
	return []entry.Spec{
		{Kind: KindPullOpened, Explain: "A pull request was opened between two branches of a repository, at the commits given.", Fields: []entry.Field{
			number, {Name: "source_branch", Type: entry.FieldString, Max: branchBound}, {Name: "target_branch", Type: entry.FieldString, Max: branchBound},
			{Name: "head", Type: entry.FieldString, Max: 64}, {Name: "base", Type: entry.FieldString, Max: 64}, {Name: "draft", Type: entry.FieldBool},
			{Name: "by_agent", Type: entry.FieldBool},
		}},
		{Kind: KindPullEdited, Explain: "The title or the description of a pull request was changed; which of them, not what they say.", Fields: []entry.Field{
			number, {Name: "title", Type: entry.FieldBool}, {Name: "body", Type: entry.FieldBool},
		}},
		{Kind: KindPullReady, Explain: "A draft pull request was marked ready for review.", Fields: []entry.Field{number}},
		{Kind: KindPullDrafted, Explain: "A pull request was put back to draft.", Fields: []entry.Field{number}},
		{Kind: KindPullClosed, Explain: "A pull request was closed without merging.", Fields: []entry.Field{number}},
		{Kind: KindPullReopened, Explain: "A closed pull request was reopened.", Fields: []entry.Field{number}},
		{Kind: KindPullsMoved, Explain: "A push to a branch live pull requests name was followed by them: how many gained a revision (none if it left them at the tip they hold).", Fields: []entry.Field{
			{Name: "branch", Type: entry.FieldString, Max: branchBound}, {Name: "pulls", Type: entry.FieldInt},
		}},
		{Kind: KindPullRetipped, Explain: "A pull request that was opened or reopened was found at other commits than it was made at, because a branch moved while it was being made: it gained the revision of the move, which the facts of are read afterwards.", Fields: []entry.Field{
			number, {Name: "seq", Type: entry.FieldInt}, {Name: "head", Type: entry.FieldString, Max: 64}, {Name: "base", Type: entry.FieldString, Max: 64},
		}},
		{Kind: KindPullsRetipped, Explain: "A read of a branch after a push found live pull requests at another commit than the branch, because its pushes were numbered in another order than Git made them in: how many were brought to the commit read, each with a revision.", Fields: []entry.Field{
			{Name: "branch", Type: entry.FieldString, Max: branchBound}, {Name: "tip", Type: entry.FieldString, Max: 64}, {Name: "pulls", Type: entry.FieldInt},
		}},
		{Kind: KindPullBranchEnded, Explain: "The read of a branch after a push could not be made for a day, and is not tried again: the pull requests that name it are as the pushes left them, and the next push to it reads it again.", Fields: []entry.Field{
			{Name: "branch", Type: entry.FieldString, Max: branchBound}, {Name: "retries", Type: entry.FieldInt},
		}},
		{Kind: KindPullUnread, Explain: "The read of a revision of a pull request failed for a cause of its own and an attempt was counted; the last attempt, or a read that could not be made for a day, gives the revision up as unread, with a reason.", Fields: []entry.Field{
			number, {Name: "seq", Type: entry.FieldInt}, {Name: "attempts", Type: entry.FieldInt}, {Name: "given_up", Type: entry.FieldBool},
			{Name: "reason", Type: entry.FieldString, Max: 32},
		}},
		{Kind: KindPullRetipEnded, Explain: "The read of the two branches of a pull request that was opened or reopened could not be made for a day, and is not tried again: the pull request is as it was, and the next push or reopening brings it to the tips.", Fields: []entry.Field{
			number, {Name: "retries", Type: entry.FieldInt},
		}},
		{Kind: KindPullTaken, Explain: "A job took revisions that pushes gave the pull requests of a repository, to read their history: how many.", Fields: []entry.Field{
			{Name: "revisions", Type: entry.FieldInt},
		}},
		{Kind: KindPullLeft, Explain: "A job gave back revisions it took with no attempt charged, as it ran out of time or could not read them for a cause that is not theirs, and they are taken again later.", Fields: []entry.Field{
			{Name: "revisions", Type: entry.FieldInt},
		}},
		{Kind: KindPullRevised, Explain: "The facts of a revision a push gave a pull request were read: the commits it was at and whether the push rewrote history; or that its commits are no longer in the repository, so that it cannot be read.", Fields: []entry.Field{
			number, {Name: "seq", Type: entry.FieldInt}, {Name: "head", Type: entry.FieldString, Max: 64}, {Name: "base", Type: entry.FieldString, Max: 64},
			{Name: "forced", Type: entry.FieldBool}, {Name: "unknown", Type: entry.FieldBool},
		}},
	}
}

func pullTarget(id uuid.UUID) entry.Ref { return entry.Ref{Kind: TargetPull, ID: id} }

// pullStatusKind says which entry each event of the state machine leaves.
func pullStatusKind(ev pulls.Event) entry.Kind {
	return map[pulls.Event]entry.Kind{
		pulls.EventReady: KindPullReady, pulls.EventDraft: KindPullDrafted, pulls.EventClose: KindPullClosed, pulls.EventReopen: KindPullReopened,
	}[ev]
}

// Pull is a pull request with what a customer wrote, opened.
type Pull struct {
	Row  gitdb.GitPullRequest
	Body string
}

// pullProblem turns the errors of the pull request rules into the API's.
func pullProblem(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, pulls.ErrNotFound):
		return api.NewError("not_found", "There is no such pull request.")
	case errors.Is(err, pulls.ErrInvalid):
		return api.NewError("unprocessable", pullSentence(err))
	case errors.Is(err, pulls.ErrConflict):
		return api.NewError("conflict", pullSentence(err))
	}
	return problem(err)
}

// pullSentence is the sentence of an error of the pull request rules: the words after the name of its kind, ending in a full stop.
func pullSentence(err error) string {
	text := pulls.Words(err)
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return text
}

// sealBody seals a description for the row of a pull request.
func (h *Hosting) sealBody(ctx context.Context, u *work.Unit, id uuid.UUID, text string) (module.Sealed, error) {
	if h.sealer == nil {
		return module.Sealed{}, errors.New("git: the module was given no key service to seal a description with")
	}
	b, err := h.sealer.SealIn(ctx, u, pullBodyTable, pullBodyColumn, id, []byte(text))
	if err != nil {
		return module.Sealed{}, err
	}
	return module.ParseSealed(b)
}

// openBody opens the description of a pull request.
func (h *Hosting) openBody(ctx context.Context, u *work.Unit, row gitdb.GitPullRequest) (string, error) {
	if h.sealer == nil {
		return "", errors.New("git: the module was given no key service to open a description with")
	}
	b, err := h.sealer.OpenIn(ctx, u, pullBodyTable, pullBodyColumn, row.ID, row.BodySealed.Bytes())
	return string(b), err
}

// PullBody is a pull request as the API shows it.
type PullBody struct {
	ID           string     `json:"id"`
	Number       int        `json:"number"`
	Title        string     `json:"title"`
	Body         string     `json:"body"`
	State        string     `json:"state"`
	Draft        bool       `json:"draft"`
	SourceBranch string     `json:"source_branch"`
	TargetBranch string     `json:"target_branch"`
	Head         string     `json:"head"`
	Base         string     `json:"base"`
	MergeBase    string     `json:"merge_base"`
	MergeCommit  string     `json:"merge_commit,omitempty"`
	MergeMethod  string     `json:"merge_method,omitempty"`
	MergedBy     string     `json:"merged_by,omitempty"`
	Author       string     `json:"author"`
	AuthorKind   string     `json:"author_kind"`
	OnBehalfOf   string     `json:"on_behalf_of,omitempty"`
	Reverts      int        `json:"reverts,omitempty"`
	Revisions    int        `json:"revisions"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
	MergedAt     *time.Time `json:"merged_at,omitempty"`
	ClosedAt     *time.Time `json:"closed_at,omitempty"`
}

// PullSummary is a pull request as a list shows it: the description is left out of it, not shown empty.
type PullSummary struct {
	PullBody
	Body *string `json:"body,omitempty"`
}

func pullBodyOf(row gitdb.GitPullRequest, text string) PullBody {
	out := PullBody{
		ID: row.ID.String(), Number: int(row.Number), Title: row.Title, Body: text, State: row.State, Draft: row.IsDraft,
		SourceBranch: row.SourceBranch, TargetBranch: row.TargetBranch, Head: row.Head, Base: row.Base, MergeBase: row.MergeBase,
		MergeCommit: row.MergeCommit, MergeMethod: row.MergeMethod, Author: row.AuthorPrincipal.String(), AuthorKind: row.AuthorActorKind,
		Reverts: int(row.RevertsNumber), Revisions: int(row.RevisionCount), CreatedAt: row.CreatedAt.UTC(), UpdatedAt: row.UpdatedAt.UTC(),
	}
	if row.AuthorOnBehalfOf != nil {
		out.OnBehalfOf = row.AuthorOnBehalfOf.String()
	}
	if row.MergedBy != nil {
		out.MergedBy = row.MergedBy.String()
	}
	if row.MergedAt != nil {
		t := row.MergedAt.UTC()
		out.MergedAt = &t
	}
	if row.ClosedAt != nil {
		t := row.ClosedAt.UTC()
		out.ClosedAt = &t
	}
	return out
}

func pullETag(row gitdb.GitPullRequest) string {
	return api.ETagOf(row.ID.String(), strconv.FormatInt(row.Version, 10))
}

// NewPullBody is the body of gitOpenPullRequest.
type NewPullBody struct {
	Title        string `json:"title"`
	Body         string `json:"body,omitempty"`
	SourceBranch string `json:"source_branch"`
	TargetBranch string `json:"target_branch"`
	Draft        bool   `json:"draft,omitempty"`
}

// PullChangeBody is the body of gitUpdatePullRequest: each field that is given is the new value.
type PullChangeBody struct {
	Title *string `json:"title,omitempty"`
	Body  *string `json:"body,omitempty"`
	Draft *bool   `json:"draft,omitempty"`
}

// PullPage is a page of pull requests.
type PullPage struct {
	Items      []PullSummary `json:"items"`
	NextCursor *string       `json:"next_cursor,omitempty"`
}

// RevisionBody is a revision of a pull request. While Pending is set the push is recorded but whether it rewrote history is not read yet:
// Forced is then false and means nothing. Unknown says the commits of the revision are no longer in the repository, so it can never be read.
// Unread says the read was tried as often as it is and could not be made for the revision's own reason (UnreadReason: too_large, an answer
// larger than a read may give or a read that took longer than a read may): Forced then means nothing either, and a reopening or the next
// push to the pull request tries again.
type RevisionBody struct {
	Seq     int    `json:"seq"`
	Head    string `json:"head"`
	Base    string `json:"base"`
	Forced  bool   `json:"forced"`
	Pending bool   `json:"pending"`
	Unknown bool   `json:"unknown"`
	Unread  bool   `json:"unread"`
	// UnreadReason says why a revision that was given up on could not be read.
	UnreadReason string    `json:"unread_reason,omitempty"`
	ActorKind    string    `json:"actor_kind"`
	Actor        string    `json:"actor"`
	CreatedAt    time.Time `json:"created_at"`
}

func revisionBody(r gitdb.GitPullRevision) RevisionBody {
	return RevisionBody{Seq: int(r.Seq), Head: r.Head, Base: r.Base, Forced: r.IsForced && !r.IsPending, Pending: r.IsPending, Unknown: r.IsUnknown, Unread: r.IsUnread, UnreadReason: r.UnreadReason, ActorKind: r.ActorKind, Actor: r.Actor.String(), CreatedAt: r.CreatedAt.UTC()}
}

// RevisionPage is a page of the revisions of a pull request, oldest first.
type RevisionPage struct {
	Items      []RevisionBody `json:"items"`
	NextCursor *string        `json:"next_cursor,omitempty"`
}

func pullNumber(call *api.OrgCall) (int32, error) {
	n, err := strconv.ParseInt(call.Path("number"), 10, 32)
	if err != nil || n < 1 {
		return 0, pullProblem(pulls.ErrNotFound)
	}
	return int32(n), nil
}

// pullRepository is the repository of the route, for a caller who may reach it.
func (h *Hosting) pullRepository(ctx context.Context, call *api.OrgCall) (Repository, error) {
	r, _, err := h.Find(ctx, call.Unit, call.Path("repository"))
	if err != nil {
		return Repository{}, problem(err)
	}
	if !call.Principal.Reaches(r.ID) {
		return Repository{}, problem(ErrNotFound)
	}
	return r, nil
}

// readPull finds a pull request of a repository by its number and reads it with no lock, when If-Match (if the caller sent one) names its
// version. A change reads it first, does what is slow (opens the description, seals the new one), and only then locks it (lockPullAt).
func readPull(ctx context.Context, call *api.OrgCall, repo uuid.UUID, number int32) (gitdb.GitPullRequest, error) {
	row, err := gitdb.New(call.Unit.Tx()).GetPullRequest(ctx, gitdb.GetPullRequestParams{OrgID: call.Unit.Organization(), RepositoryID: repo, Number: number})
	if tenancy.IsNoRows(err) {
		return row, pullProblem(pulls.ErrNotFound)
	}
	if err != nil {
		return row, err
	}
	return row, call.CheckIfMatch(pullETag(row))
}

// lockPullAt locks a pull request that was read, for a change, and refuses the change when it moved since: whatever was prepared from the
// read (an opened description, a sealed one, tips) is then no longer what the row holds. A caller that sent If-Match is told so (412),
// any other that the pull request changed (409).
func lockPullAt(ctx context.Context, call *api.OrgCall, seen gitdb.GitPullRequest) (gitdb.GitPullRequest, error) {
	row, err := gitdb.New(call.Unit.Tx()).LockPullRequestByID(ctx, gitdb.LockPullRequestByIDParams{OrgID: call.Unit.Organization(), ID: seen.ID})
	if tenancy.IsNoRows(err) {
		return row, pullProblem(pulls.ErrNotFound)
	}
	if err != nil {
		return row, err
	}
	if err = call.CheckIfMatch(pullETag(row)); err != nil {
		return row, err
	}
	if row.Version != seen.Version {
		return row, pullProblem(pulls.Refuse("the pull request changed while it was being changed; read it again"))
	}
	return row, nil
}

// branchRead is a new pull request checked, with the two branches it names read as they were: the commits the comparison was made at.
type branchRead struct {
	n   pulls.New
	cmp gitview.Compare
}

// readBranches checks the new pull request and reads the two branches it names, as they are now. It holds no lock and no transaction-held
// lock of any row: it is the Git read of an opening (see the invariant at the top of pullsync.go).
func (h *Hosting) readBranches(ctx context.Context, call *api.OrgCall, in NewPullBody) (branchRead, error) {
	n := pulls.New{Title: in.Title, Body: in.Body, SourceBranch: in.SourceBranch, TargetBranch: in.TargetBranch, Draft: in.Draft}
	if err := n.Validate(); err != nil {
		return branchRead{}, pullProblem(err)
	}
	for _, b := range []string{n.SourceBranch, n.TargetBranch} {
		if err := h.ValidBranch(b); err != nil {
			return branchRead{}, api.NewError("unprocessable", sentence(err))
		}
	}
	b, c, _, err := h.target(ctx, call)
	if err != nil {
		return branchRead{}, err
	}
	cmp, err := b.Compare(ctx, c, gitview.CompareQuery{Base: "refs/heads/" + n.TargetBranch, Head: "refs/heads/" + n.SourceBranch})
	if errors.Is(err, gitview.ErrNotFound) {
		return branchRead{}, missingBranch(ctx, b, c, n)
	}
	if err != nil {
		return branchRead{}, browseProblem(err)
	}
	if cmp.Ahead == 0 {
		return branchRead{}, pullProblem(pulls.Invalid("%s has nothing that %s lacks, so there is nothing to merge", n.SourceBranch, n.TargetBranch))
	}
	return branchRead{n: n, cmp: cmp}, nil
}

// tipsRead is what a read of the tips of the two branches of a pull request found: the commits, and which branch is not there.
type tipsRead struct {
	head, base             string
	goneSource, goneTarget bool
}

// readTips reads the commits a source and a target branch are at, one read each. A branch that is not there is said in the answer and
// is no error; any other error is the read's own, as the Git role gave it, for the caller to make an answer or a retry of.
func readTips(ctx context.Context, b Browser, c gitview.Caller, source, target string) (tipsRead, error) {
	head, err := branchTip(ctx, b, c, source)
	if err != nil {
		return tipsRead{}, err
	}
	base, err := branchTip(ctx, b, c, target)
	if err != nil {
		return tipsRead{}, err
	}
	return tipsRead{head: head, base: base, goneSource: head == "", goneTarget: base == ""}, nil
}

// branchTip reads the commit a branch is at, empty when there is no such branch.
func branchTip(ctx context.Context, b Browser, c gitview.Caller, branch string) (string, error) {
	page, err := b.Commits(ctx, c, gitview.CommitQuery{Rev: branchRefPrefix + branch, Limit: 1})
	if commitMissing(err) {
		return "", nil
	}
	return page.Tip, err
}

// missingBranch says which of the two branches of a new pull request is not there, naming the field: the answer is for the request, not a
// missing route.
func missingBranch(ctx context.Context, b Browser, c gitview.Caller, n pulls.New) error {
	for _, f := range []struct{ field, branch string }{{"source_branch", n.SourceBranch}, {"target_branch", n.TargetBranch}} {
		if _, err := b.Commit(ctx, c, "refs/heads/"+f.branch, ""); errors.Is(err, gitview.ErrNotFound) {
			return api.NewError("unprocessable", fmt.Sprintf("The %s %q is not a branch of this repository.", f.field, f.branch))
		} else if err != nil {
			return browseProblem(err)
		}
	}
	return api.NewError("unprocessable", "A branch of the pull request is not a branch of this repository.")
}

// errArchived is the answer for a change to a pull request of an archived repository that opens, edits or reopens it: reading and closing
// stay allowed.
func errArchived() error {
	return api.NewError("conflict", "This repository is archived, so a pull request cannot be opened, edited or reopened in it. Take the repository out of the archive first.")
}

// openPull opens a pull request. Everything slow comes before the lock of the repository: the read of the two branches by Git, the
// sealing of the description by the key service, and the reading of the keys into memory. The unit then takes the lock and does database
// work only (the number, the row, the first revision, the entry) at the commits that were read, and queues the job that reads the two tips
// again (git.pull_retip), which brings the pull request to a tip a push moved meanwhile, as the follow of that push, finding no pull request
// that named the branch, left it.
func (h *Hosting) openPull(ctx context.Context, call *api.OrgCall, in NewPullBody) (PullBody, error) {
	u := call.Unit
	repo, err := h.pullRepository(ctx, call)
	if err != nil {
		return PullBody{}, err
	}
	if repo.Archived {
		return PullBody{}, errArchived()
	}
	// The number of the last push recorded before Git is read: a push numbered at or below it is in what is read.
	floor, err := pushFloor(ctx, u)
	if err != nil {
		return PullBody{}, err
	}
	rd, err := h.readBranches(ctx, call, in)
	if err != nil {
		return PullBody{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return PullBody{}, err
	}
	sealed, err := h.sealBody(ctx, u, id, rd.n.Body)
	if err != nil {
		return PullBody{}, err
	}
	// The unit seals more under the lock (the payload of the retip job, the answer kept for a retry): the keys are in memory before it.
	if err = h.warmKeys(ctx, u); err != nil {
		return PullBody{}, err
	}
	if err = lockPullRepository(ctx, u, repo.ID); err != nil {
		return PullBody{}, err
	}
	// The repository may have gone to the trash while its branches were read: a pull request is made only in one that is live.
	if _, err = gitdb.New(u.Tx()).LiveByID(ctx, gitdb.LiveByIDParams{OrgID: u.Organization(), ID: repo.ID}); err != nil {
		if tenancy.IsNoRows(err) {
			err = problem(ErrNotFound)
		}
		return PullBody{}, err
	}
	made, err := h.insertPull(ctx, call, repo, rd, id, sealed, floor)
	if err != nil {
		return PullBody{}, pullProblem(err)
	}
	return made, nil
}

// pushFloor is the number of the last push of the Organization that was recorded: what a pull request that is made or reopened from a read
// of Git, begun after this, holds as the push numbers it has followed.
func pushFloor(ctx context.Context, u *work.Unit) (int64, error) {
	return gitdb.New(u.Tx()).PushFloor(ctx, u.Organization())
}

// insertPull writes a pull request, its first revision and its entry at the commits that were read, and queues the read of the tips again. It
// does database work only, under the lock of the repository. A refusal is an error of the pulls package, and the unit can go on after it.
func (h *Hosting) insertPull(ctx context.Context, call *api.OrgCall, repo Repository, rd branchRead, id uuid.UUID, sealed module.Sealed, floor int64) (PullBody, error) {
	u, p := call.Unit, call.Principal
	q, org := gitdb.New(u.Tx()), u.Organization()
	n, cmp := rd.n, rd.cmp
	if num, qerr := q.OpenPullBetween(ctx, gitdb.OpenPullBetweenParams{OrgID: org, RepositoryID: repo.ID, SourceBranch: n.SourceBranch, TargetBranch: n.TargetBranch}); qerr == nil {
		return PullBody{}, pulls.Refuse("pull request #%d is already open between %s and %s", num, n.SourceBranch, n.TargetBranch)
	} else if !tenancy.IsNoRows(qerr) {
		return PullBody{}, qerr
	}
	number, err := takePullNumber(ctx, q, org, repo.ID)
	if err != nil {
		return PullBody{}, err
	}
	var behalf *uuid.UUID
	if p.OnBehalfOf != uuid.Nil {
		v := p.OnBehalfOf
		behalf = &v
	}
	now := u.Now()
	row, err := q.InsertPullRequest(ctx, gitdb.InsertPullRequestParams{
		OrgID: org, ID: id, RepositoryID: repo.ID, Number: number, IsDraft: n.Draft, Title: n.Title, BodySealed: sealed,
		SourceBranch: n.SourceBranch, TargetBranch: n.TargetBranch, Head: cmp.Head, Base: cmp.Base, MergeBase: cmp.MergeBase,
		AuthorActorKind: string(p.Kind), AuthorPrincipal: p.ID, AuthorOnBehalfOf: behalf, PushFloor: floor, Now: now,
	})
	if tenancy.IsNoRows(err) {
		// Two opens at once: the index of live pull requests between two branches let one in.
		return PullBody{}, pulls.Refuse("a pull request is already open between %s and %s", n.SourceBranch, n.TargetBranch)
	}
	if err != nil {
		return PullBody{}, err
	}
	rid, err := uuid.NewV7()
	if err != nil {
		return PullBody{}, err
	}
	pushed, err := branchPusher(ctx, u, repo.ID, n.SourceBranch, cmp.Head)
	if err != nil {
		return PullBody{}, err
	}
	pusherKind, pusher := asPusher(pushed)
	if err = q.InsertPullRevision(ctx, gitdb.InsertPullRevisionParams{
		PusherKind: pusherKind, Pusher: pusher,
		OrgID: org, ID: rid, RepositoryID: repo.ID, PullRequestID: id, Seq: 1, Head: cmp.Head, Base: cmp.Base, ActorKind: string(p.Kind), Actor: p.ID, Now: now,
	}); err != nil {
		return PullBody{}, err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindPullOpened, Target: pullTarget(id), Facts: map[string]any{
		"number": int64(number), "source_branch": n.SourceBranch, "target_branch": n.TargetBranch, "head": cmp.Head, "base": cmp.Base, "draft": n.Draft,
		"by_agent": p.Kind == entry.ActorAgent,
	}}); err != nil {
		return PullBody{}, err
	}
	if err = h.enqueueRetip(ctx, u, row, u.Now(), 0); err != nil {
		return PullBody{}, err
	}
	by := h.changerNow(ctx, u)
	if err = h.testPulls(ctx, u, repo.ID, &by, id); err != nil {
		return PullBody{}, err
	}
	call.SetStatus(201)
	call.SetETag(pullETag(row))
	call.SetLocation("/v1/organizations/" + u.Slug() + "/git/repositories/" + repo.Name + "/pulls/" + strconv.Itoa(int(number)))
	return pullBodyOf(row, n.Body), nil
}

func takePullNumber(ctx context.Context, q *gitdb.Queries, org, repo uuid.UUID) (int32, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return 0, err
	}
	return q.TakePullNumber(ctx, gitdb.TakePullNumberParams{OrgID: org, ID: id, RepositoryID: repo})
}

func (h *Hosting) getPull(ctx context.Context, call *api.OrgCall, _ api.None) (PullBody, error) {
	repo, err := h.pullRepository(ctx, call)
	if err != nil {
		return PullBody{}, err
	}
	number, err := pullNumber(call)
	if err != nil {
		return PullBody{}, err
	}
	row, err := gitdb.New(call.Unit.Tx()).GetPullRequest(ctx, gitdb.GetPullRequestParams{OrgID: call.Unit.Organization(), RepositoryID: repo.ID, Number: number})
	if tenancy.IsNoRows(err) {
		return PullBody{}, pullProblem(pulls.ErrNotFound)
	}
	if err != nil {
		return PullBody{}, err
	}
	text, err := h.openBody(ctx, call.Unit, row)
	if err != nil {
		return PullBody{}, err
	}
	call.SetETag(pullETag(row))
	return pullBodyOf(row, text), nil
}

func (h *Hosting) listPulls(ctx context.Context, call *api.OrgCall, _ api.None) (PullPage, error) {
	repo, err := h.pullRepository(ctx, call)
	if err != nil {
		return PullPage{}, err
	}
	page, err := call.Page()
	if err != nil {
		return PullPage{}, err
	}
	filter, err := listFilterOf(call, repo.ID, page)
	if err != nil {
		return PullPage{}, err
	}
	rows, err := listPullRows(ctx, gitdb.New(call.Unit.Tx()), filter)
	if err != nil {
		return PullPage{}, err
	}
	more := len(rows) > page.Limit
	if more {
		rows = rows[:page.Limit]
	}
	out := PullPage{Items: make([]PullSummary, 0, len(rows))}
	for _, r := range rows {
		out.Items = append(out.Items, PullSummary{PullBody: pullBodyOf(r, "")})
	}
	if more {
		if out.NextCursor, err = page.Next([]string{strconv.Itoa(int(rows[len(rows)-1].Number))}); err != nil {
			return PullPage{}, err
		}
	}
	return out, nil
}

// listFilterOf reads what a list is narrowed by from the call, and refuses what it cannot be narrowed by.
func listFilterOf(call *api.OrgCall, repo uuid.UUID, page api.PageRequest) (listFilter, error) {
	var after int32
	if len(page.After) > 0 {
		v, err := strconv.ParseInt(page.After[0], 10, 32)
		if err != nil {
			return listFilter{}, api.NewError("invalid_cursor", "The cursor is not one this list gave.")
		}
		after = int32(v)
	}
	state, _ := call.Query("state")
	if state != "" && !pulls.State(state).Valid() {
		return listFilter{}, pullProblem(fmt.Errorf("%w: a state is open, queued, merged or closed", pulls.ErrInvalid))
	}
	var author uuid.UUID
	if v, ok := call.Query("author"); ok && v != "" {
		var err error
		if author, err = uuid.Parse(v); err != nil {
			return listFilter{}, pullProblem(fmt.Errorf("%w: an author is named by the id of the principal", pulls.ErrInvalid))
		}
	}
	source, _ := call.Query("source_branch")
	targetBranch, _ := call.Query("target_branch")
	filter := listFilter{org: call.Unit.Organization(), repo: repo, state: state, author: author, source: source, target: targetBranch, after: after, size: pageSize(page.Limit)}
	if filter.narrowed() > 1 {
		return listFilter{}, pullProblem(pulls.Invalid("a list is narrowed by one of the author, the source branch and the target branch, and may also be narrowed by a state"))
	}
	return filter, nil
}

// listFilter is what a list of pull requests is narrowed by.
type listFilter struct {
	org, repo, author uuid.UUID
	state             string
	source, target    string
	after, size       int32
}

// listPullRows reads a page through the one index that serves the narrowing asked for: the author, the source branch or the target branch,
// each alone or with a state, a state alone, or no narrowing. The cursor is a range condition on the number in each, so a page reads the
// rows it shows and one more. A list narrowed by more than one of the author and the two branches has no one index to read through and is
// refused (narrowed(f) is how many of them were given).
func listPullRows(ctx context.Context, q *gitdb.Queries, f listFilter) ([]gitdb.GitPullRequest, error) {
	switch {
	case f.author != uuid.Nil && f.state != "":
		return q.ListPullRequestsByAuthorInState(ctx, gitdb.ListPullRequestsByAuthorInStateParams{OrgID: f.org, RepositoryID: f.repo, Author: f.author, State: f.state, After: f.after, PageSize: f.size})
	case f.author != uuid.Nil:
		return q.ListPullRequestsByAuthor(ctx, gitdb.ListPullRequestsByAuthorParams{OrgID: f.org, RepositoryID: f.repo, Author: f.author, After: f.after, PageSize: f.size})
	case f.source != "" && f.state != "":
		return q.ListPullRequestsBySourceInState(ctx, gitdb.ListPullRequestsBySourceInStateParams{OrgID: f.org, RepositoryID: f.repo, SourceBranch: f.source, State: f.state, After: f.after, PageSize: f.size})
	case f.source != "":
		return q.ListPullRequestsBySource(ctx, gitdb.ListPullRequestsBySourceParams{OrgID: f.org, RepositoryID: f.repo, SourceBranch: f.source, After: f.after, PageSize: f.size})
	case f.target != "" && f.state != "":
		return q.ListPullRequestsByTargetInState(ctx, gitdb.ListPullRequestsByTargetInStateParams{OrgID: f.org, RepositoryID: f.repo, TargetBranch: f.target, State: f.state, After: f.after, PageSize: f.size})
	case f.target != "":
		return q.ListPullRequestsByTarget(ctx, gitdb.ListPullRequestsByTargetParams{OrgID: f.org, RepositoryID: f.repo, TargetBranch: f.target, After: f.after, PageSize: f.size})
	case f.state != "":
		return q.ListPullRequestsInState(ctx, gitdb.ListPullRequestsInStateParams{OrgID: f.org, RepositoryID: f.repo, State: f.state, After: f.after, PageSize: f.size})
	}
	return q.ListPullRequests(ctx, gitdb.ListPullRequestsParams{OrgID: f.org, RepositoryID: f.repo, After: f.after, PageSize: f.size})
}

// narrowed says how many of the author, the source branch and the target branch a list is narrowed by.
func (f listFilter) narrowed() int {
	n := 0
	if f.author != uuid.Nil {
		n++
	}
	if f.source != "" {
		n++
	}
	if f.target != "" {
		n++
	}
	return n
}

// changePull moves a pull request through the state machine and records what the move was. The row is read with no lock, the description
// opened for the answer (a call to the key service), and only then is the row locked, for the database work of the move.
func (h *Hosting) changePull(ctx context.Context, call *api.OrgCall, ev pulls.Event) (PullBody, error) {
	repo, err := h.pullRepository(ctx, call)
	if err != nil {
		return PullBody{}, err
	}
	number, err := pullNumber(call)
	if err != nil {
		return PullBody{}, err
	}
	seen, err := readPull(ctx, call, repo.ID, number)
	if err != nil {
		return PullBody{}, err
	}
	if err = h.mayChange(ctx, call, seen); err != nil {
		return PullBody{}, err
	}
	text, err := h.openBody(ctx, call.Unit, seen)
	if err != nil {
		return PullBody{}, err
	}
	// The answer is sealed for a retry while the row is locked: the keys are in memory before it is.
	if err = h.warmKeys(ctx, call.Unit); err != nil {
		return PullBody{}, err
	}
	row, err := lockPullAt(ctx, call, seen)
	if err != nil {
		return PullBody{}, err
	}
	row, err = moveState(ctx, call.Unit, call.Principal.ID, row, ev)
	if err != nil {
		return PullBody{}, pullProblem(err)
	}
	call.SetETag(pullETag(row))
	return pullBodyOf(row, text), nil
}

// PermissionPulls is the permission to change, close and reopen the pull requests of others. It is not git.admin, which decides what
// protects a repository: this one decides nothing, so an agent may use it for one who holds it.
const PermissionPulls = "git.pull_admin"

// mayChange says whether the caller may edit, close or reopen a pull request: its author may, and so may a maintainer (a holder of
// git.pull_admin). The author is the actor's own identity: an agent is not the person it acts for, so the person may not change what their
// agent opened by being that person, and a deploy key or a pipeline item is never an author. Anyone else holding git.pull_write (a developer) may not: the pull request is shown to them as it is, and
// the refusal says why. A permission that cannot be asked is a failure, never a yes and never told as a refusal.
func (h *Hosting) mayChange(ctx context.Context, call *api.OrgCall, row gitdb.GitPullRequest) error {
	if isAuthor(call.Unit.Actor(), row) {
		return nil
	}
	if h.maintainer != nil {
		ok, err := h.maintainer(ctx, call.Unit)
		if err != nil || ok {
			return err
		}
	}
	return api.NewError("forbidden", "Only the author of a pull request or a maintainer may change, close or reopen it.")
}

// isAuthor says whether the actor is the one that opened the pull request: the same kind and the same id the ledger names for it, and
// the actor's own id only (the person an agent acts for is not the actor, as for a bypass of a rule of refs). A deploy key, a pipeline
// item, a Station, a service or the system is never an author, whatever the id.
func isAuthor(by entry.Actor, row gitdb.GitPullRequest) bool {
	switch by.Kind {
	case entry.ActorPerson, entry.ActorAgent:
		return string(by.Kind) == row.AuthorActorKind && by.Ref == row.AuthorPrincipal
	default:
		return false
	}
}

// moveState applies an event to a locked pull request, and records it.
func moveState(ctx context.Context, u *work.Unit, by uuid.UUID, row gitdb.GitPullRequest, ev pulls.Event) (gitdb.GitPullRequest, error) {
	state, draft, err := pulls.Next(pulls.State(row.State), row.IsDraft, ev)
	if err != nil {
		return row, err
	}
	now := u.Now()
	p := gitdb.SetPullRequestStateParams{OrgID: u.Organization(), ID: row.ID, Version: row.Version, State: string(state), IsDraft: draft, Now: now}
	if state == pulls.Closed {
		p.ClosedBy, p.ClosedAt = &by, &now
	}
	next, err := gitdb.New(u.Tx()).SetPullRequestState(ctx, p)
	if tenancy.IsDuplicate(err) {
		return row, pulls.Refuse("another pull request is already open between %s and %s, so this one cannot be reopened", row.SourceBranch, row.TargetBranch)
	}
	if tenancy.IsNoRows(err) {
		return row, pulls.Refuse("the pull request changed while it was being changed; read it again")
	}
	if err != nil {
		return row, err
	}
	return next, u.Record(ctx, entry.Entry{Kind: pullStatusKind(ev), Target: pullTarget(row.ID), Facts: map[string]any{"number": int64(row.Number)}})
}

func (h *Hosting) closePull(ctx context.Context, call *api.OrgCall, _ api.None) (PullBody, error) {
	return h.changePull(ctx, call, pulls.EventClose)
}

// reopenPull makes a closed pull request live again. The branches may have moved while it was closed (a push to a branch of a closed pull
// request gives it nothing), so it reads both tips, and when they are not the commits the pull request holds it gives it their revision:
// the facts of that revision (whether it rewrote history, the merge base) are read afterwards, as for a push. A branch that is gone
// is refused (422). Like opening, it does everything slow before it locks: the read of the tips, and the opening of the description. The
// unit then takes the lock of the repository and the row and does database work only, at the tips that were read; a push that moved a
// branch between the read and the lock is brought in by the job that reads the tips again (git.pull_retip), queued in the same unit.
func (h *Hosting) reopenPull(ctx context.Context, call *api.OrgCall, _ api.None) (PullBody, error) {
	repo, _, seen, err := h.reopenable(ctx, call)
	if err != nil {
		return PullBody{}, err
	}
	u := call.Unit
	floor, err := pushFloor(ctx, u)
	if err != nil {
		return PullBody{}, err
	}
	b, c, _, err := h.target(ctx, call)
	if err != nil {
		return PullBody{}, err
	}
	head, base, err := reopenTips(ctx, b, c, seen)
	if err != nil {
		return PullBody{}, err
	}
	if err = h.mayChange(ctx, call, seen); err != nil {
		return PullBody{}, err
	}
	text, err := h.openBody(ctx, u, seen)
	if err != nil {
		return PullBody{}, err
	}
	if err = h.warmKeys(ctx, u); err != nil {
		return PullBody{}, err
	}
	if err = lockPullRepository(ctx, u, repo.ID); err != nil {
		return PullBody{}, err
	}
	row, err := lockPullAt(ctx, call, seen)
	if err != nil {
		return PullBody{}, err
	}
	row, err = moveState(ctx, u, call.Principal.ID, row, pulls.EventReopen)
	if err != nil {
		return PullBody{}, pullProblem(err)
	}
	if row, err = h.reviseOnReopen(ctx, u, row, head, base, floor); err != nil {
		return PullBody{}, err
	}
	call.SetETag(pullETag(row))
	return pullBodyOf(row, text), nil
}

// reopenable finds the pull request to reopen, and refuses what no lock is needed to refuse: a repository that is archived, a pull request
// that is not there and one that is not closed.
func (h *Hosting) reopenable(ctx context.Context, call *api.OrgCall) (Repository, int32, gitdb.GitPullRequest, error) {
	repo, err := h.pullRepository(ctx, call)
	if err != nil {
		return repo, 0, gitdb.GitPullRequest{}, err
	}
	if repo.Archived {
		return repo, 0, gitdb.GitPullRequest{}, errArchived()
	}
	number, err := pullNumber(call)
	if err != nil {
		return repo, 0, gitdb.GitPullRequest{}, err
	}
	seen, err := readPull(ctx, call, repo.ID, number)
	if err != nil {
		return repo, number, seen, err
	}
	if _, _, err = pulls.Next(pulls.State(seen.State), seen.IsDraft, pulls.EventReopen); err != nil {
		return repo, number, seen, pullProblem(err)
	}
	return repo, number, seen, nil
}

// reopenTips reads the tips of the branches of a pull request that is to be reopened. A branch that is gone is a refusal that names it.
func reopenTips(ctx context.Context, b Browser, c gitview.Caller, row gitdb.GitPullRequest) (head, base string, err error) {
	t, err := readTips(ctx, b, c, row.SourceBranch, row.TargetBranch)
	if err != nil {
		return "", "", browseProblem(err)
	}
	for _, f := range []struct {
		field, branch string
		gone          bool
	}{{"source", row.SourceBranch, t.goneSource}, {"target", row.TargetBranch, t.goneTarget}} {
		if f.gone {
			return "", "", api.NewError("unprocessable", fmt.Sprintf("The %s branch %q of this pull request is gone, so it cannot be reopened. Make the branch again, or open a new pull request.", f.field, f.branch))
		}
	}
	return t.head, t.base, nil
}

// reviseOnReopen gives a pull request that was reopened with its branches somewhere else the revision of the move, pending as a push's.
func (h *Hosting) reviseOnReopen(ctx context.Context, u *work.Unit, row gitdb.GitPullRequest, head, base string, floor int64) (gitdb.GitPullRequest, error) {
	q := gitdb.New(u.Tx())
	// A reopening is a reason to try again the revisions of the pull request that were given up on.
	renewed, err := q.RenewUnreadPullRevisions(ctx, gitdb.RenewUnreadPullRevisionsParams{OrgID: u.Organization(), PullRequestIds: []uuid.UUID{row.ID}})
	if err != nil {
		return row, err
	}
	if head == row.Head && base == row.Base {
		if renewed > 0 {
			if err = h.enqueueSettle(ctx, u, row.RepositoryID, 0); err != nil {
				return row, err
			}
		}
		stamped, serr := q.StampPullPushFloor(ctx, gitdb.StampPullPushFloorParams{OrgID: u.Organization(), ID: row.ID, PushFloor: floor})
		if serr != nil {
			return row, serr
		}
		return row, h.enqueueRetip(ctx, u, stamped, u.Now(), 0)
	}
	next, err := q.SetPullRequestTips(ctx, gitdb.SetPullRequestTipsParams{OrgID: u.Organization(), ID: row.ID, Version: row.Version, Head: head, Base: base, PushFloor: floor, Now: u.Now()})
	if tenancy.IsNoRows(err) {
		return row, pullProblem(pulls.Refuse("the pull request changed while it was being reopened; read it again"))
	}
	if err != nil {
		return row, err
	}
	side := "target"
	if head != row.Head {
		side = "source"
	}
	p := gitdb.InsertPendingPullRevisionsParams{OrgID: u.Organization(), RepositoryID: row.RepositoryID, ActorKind: string(u.Actor().Kind), Actor: u.Actor().Ref, Now: u.Now()}
	pushed, err := branchPusher(ctx, u, row.RepositoryID, row.SourceBranch, head)
	if err != nil {
		return row, err
	}
	p.PusherKind, p.Pusher = asPusher(pushed)
	if err = addPendingRevision(&p, row.ID, next.RevisionCount, head, base, side); err != nil {
		return row, err
	}
	if err = q.InsertPendingPullRevisions(ctx, p); err != nil {
		return row, err
	}
	if err = h.enqueueRetip(ctx, u, next, u.Now(), 0); err != nil {
		return row, err
	}
	by := h.changerNow(ctx, u)
	if err = h.testPulls(ctx, u, row.RepositoryID, &by, row.ID); err != nil {
		return row, err
	}
	return next, h.enqueueSettle(ctx, u, row.RepositoryID, 0)
}

// updatePull edits a pull request. As every change it reads the row with no lock, does the calls to the key service (opening the old
// description to compare it with the new, sealing the new) and only then locks the row for the database work.
func (h *Hosting) updatePull(ctx context.Context, call *api.OrgCall, in PullChangeBody) (PullBody, error) {
	repo, err := h.pullRepository(ctx, call)
	if err != nil {
		return PullBody{}, err
	}
	if repo.Archived {
		return PullBody{}, errArchived()
	}
	number, err := pullNumber(call)
	if err != nil {
		return PullBody{}, err
	}
	seen, err := readPull(ctx, call, repo.ID, number)
	if err != nil {
		return PullBody{}, err
	}
	if err = h.mayChange(ctx, call, seen); err != nil {
		return PullBody{}, err
	}
	if pulls.State(seen.State) == pulls.Merged || pulls.State(seen.State) == pulls.Closed {
		return PullBody{}, pullProblem(pulls.Refuse("a pull request that is %s cannot be edited", seen.State))
	}
	u := call.Unit
	text, err := h.openBody(ctx, u, seen)
	if err != nil {
		return PullBody{}, err
	}
	edit, err := h.prepareText(ctx, u, seen, text, in)
	if err != nil {
		return PullBody{}, err
	}
	if err = h.warmKeys(ctx, u); err != nil {
		return PullBody{}, err
	}
	row, err := lockPullAt(ctx, call, seen)
	if err != nil {
		return PullBody{}, err
	}
	row, err = applyText(ctx, u, row, edit)
	if err != nil {
		return PullBody{}, err
	}
	if row, err = markDraft(ctx, u, call.Principal.ID, row, in.Draft); err != nil {
		return PullBody{}, err
	}
	call.SetETag(pullETag(row))
	return pullBodyOf(row, edit.body), nil
}

// markDraft makes a pull request a draft or ready, when the change names the one it is not.
func markDraft(ctx context.Context, u *work.Unit, actor uuid.UUID, row gitdb.GitPullRequest, draft *bool) (gitdb.GitPullRequest, error) {
	if draft == nil || *draft == row.IsDraft {
		return row, nil
	}
	ev := pulls.EventReady
	if *draft {
		ev = pulls.EventDraft
	}
	moved, err := moveState(ctx, u, actor, row, ev)
	if err != nil {
		return row, pullProblem(err)
	}
	return moved, nil
}

func (h *Hosting) listPullRevisions(ctx context.Context, call *api.OrgCall, _ api.None) (RevisionPage, error) {
	repo, err := h.pullRepository(ctx, call)
	if err != nil {
		return RevisionPage{}, err
	}
	number, err := pullNumber(call)
	if err != nil {
		return RevisionPage{}, err
	}
	q, org := gitdb.New(call.Unit.Tx()), call.Unit.Organization()
	row, err := q.GetPullRequest(ctx, gitdb.GetPullRequestParams{OrgID: org, RepositoryID: repo.ID, Number: number})
	if tenancy.IsNoRows(err) {
		return RevisionPage{}, pullProblem(pulls.ErrNotFound)
	}
	if err != nil {
		return RevisionPage{}, err
	}
	page, err := call.Page()
	if err != nil {
		return RevisionPage{}, err
	}
	var after int32
	if len(page.After) > 0 {
		v, perr := strconv.ParseInt(page.After[0], 10, 32)
		if perr != nil {
			return RevisionPage{}, api.NewError("invalid_cursor", "The cursor is not one this list gave.")
		}
		after = int32(v)
	}
	revs, err := q.ListPullRevisions(ctx, gitdb.ListPullRevisionsParams{OrgID: org, PullRequestID: row.ID, After: after, PageSize: pageSize(page.Limit)})
	if err != nil {
		return RevisionPage{}, err
	}
	more := len(revs) > page.Limit
	if more {
		revs = revs[:page.Limit]
	}
	out := RevisionPage{Items: make([]RevisionBody, 0, len(revs))}
	for _, r := range revs {
		out.Items = append(out.Items, revisionBody(r))
	}
	if more {
		if out.NextCursor, err = page.Next([]string{strconv.Itoa(int(revs[len(revs)-1].Seq))}); err != nil {
			return RevisionPage{}, err
		}
	}
	return out, nil
}

// int32Of is a count or the number of a line as the database keeps it.
func int32Of(n int) int32 { return int32(min(max(n, 0), math.MaxInt32)) }

// pageSize is how many rows to read for a page of limit items: one more, to know whether another page follows.
func pageSize(limit int) int32 {
	if limit < 0 || limit >= math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(limit) + 1
}

// textEdit is a change of the title and the description of a pull request, checked and sealed, ready to be written.
type textEdit struct {
	title, body               string
	sealed                    module.Sealed
	titleChanged, bodyChanged bool
}

// prepareText checks the new title and description, and seals the description when it changed. It calls the key service, so no lock of the
// pull request or of the repository is held while it runs; nothing is written.
func (h *Hosting) prepareText(ctx context.Context, u *work.Unit, row gitdb.GitPullRequest, text string, in PullChangeBody) (textEdit, error) {
	e := textEdit{title: row.Title, body: text}
	if in.Title != nil {
		n := pulls.New{Title: *in.Title, SourceBranch: "a", TargetBranch: "b"}
		if err := n.Validate(); err != nil {
			return e, pullProblem(err)
		}
		e.title = n.Title
	}
	if in.Body != nil {
		if len(*in.Body) > pulls.MaxBody {
			return e, pullProblem(pulls.Invalid("the description is more than %d KiB", pulls.MaxBody/1024))
		}
		e.body = *in.Body
	}
	e.titleChanged, e.bodyChanged = e.title != row.Title, e.body != text
	if !e.titleChanged && !e.bodyChanged {
		return e, nil
	}
	var err error
	e.sealed, err = h.sealBody(ctx, u, row.ID, e.body)
	return e, err
}

// applyText writes a prepared change to the locked row, which is the one it was prepared from, and records it.
func applyText(ctx context.Context, u *work.Unit, row gitdb.GitPullRequest, e textEdit) (gitdb.GitPullRequest, error) {
	if !e.titleChanged && !e.bodyChanged {
		return row, nil
	}
	next, err := gitdb.New(u.Tx()).UpdatePullRequestText(ctx, gitdb.UpdatePullRequestTextParams{
		OrgID: u.Organization(), ID: row.ID, Version: row.Version, Title: e.title, BodySealed: e.sealed, Now: u.Now(),
	})
	if tenancy.IsNoRows(err) {
		return row, pullProblem(pulls.Refuse("the pull request changed while it was being changed; read it again"))
	}
	if err != nil {
		return row, err
	}
	return next, u.Record(ctx, entry.Entry{Kind: KindPullEdited, Target: pullTarget(next.ID), Facts: map[string]any{
		"number": int64(next.Number), "title": e.titleChanged, "body": e.bodyChanged,
	}})
}
