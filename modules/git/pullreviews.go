package git

import (
	"context"
	"errors"
	"fmt"
	"slices"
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
	"github.com/jk-magic-creations/launchway-kernel/modules/git/refrule"
)

// The reviews of a pull request (docs/architecture/git/review.md). A review is of one commit, the head its reviewer read, and is never
// changed but by its dismissal. That an approval no longer counts, because the code changed or its reviewer left, is not written anywhere:
// it is worked out from the reviews, the head and the rules each time it is asked, so no push has to reach a review for it to fall.

const (
	// PermissionReview is the permission of whoever reviews a pull request.
	PermissionReview = "git.review"

	pullReviewTable        = "git.pull_reviews"
	pullReviewBodyColumn   = "body_sealed"
	pullReviewReasonColumn = "dismissed_reason_sealed"

	// maxPullReviewers is how many may be asked for a review of one pull request at a time.
	maxPullReviewers = 50
	// maxDismissReason is the most bytes of the reason of a dismissal.
	maxDismissReason = 1000
	// reviewerGone is why an approval does not count whose reviewer may no longer review.
	reviewerGone = "no_longer_a_reviewer"
)

// The kinds of entry about reviews. None holds what a reviewer wrote.
const (
	KindPullReviewed        entry.Kind = "git.pull_reviewed"
	KindPullReviewDismissed entry.Kind = "git.pull_review_dismissed"
	KindPullReviewAsked     entry.Kind = "git.pull_review_asked"
	KindPullReviewUnasked   entry.Kind = "git.pull_review_unasked"
)

func pullReviewKinds() []entry.Spec {
	number := entry.Field{Name: "number", Type: entry.FieldInt}
	return []entry.Spec{
		{Kind: KindPullReviewed, Explain: "A pull request was reviewed: the verdict, the commit it is of, and whether the reviewer opened the pull request themselves (own) or is an agent.", Fields: []entry.Field{
			number, {Name: "review", Type: entry.FieldUUID}, {Name: "verdict", Type: entry.FieldString, Max: 16}, {Name: "head", Type: entry.FieldString, Max: 64},
			{Name: "own", Type: entry.FieldBool}, {Name: "by_agent", Type: entry.FieldBool},
		}},
		{Kind: KindPullReviewDismissed, Explain: "A review of a pull request was dismissed, so it counts for nothing: whose it was and what it said. The reason is kept with the review.", Fields: []entry.Field{
			number, {Name: "review", Type: entry.FieldUUID}, {Name: "verdict", Type: entry.FieldString, Max: 16}, {Name: "reviewer", Type: entry.FieldUUID},
		}},
		{Kind: KindPullReviewAsked, Explain: "A member was asked to review a pull request.", Fields: []entry.Field{number, {Name: "reviewer", Type: entry.FieldUUID}}},
		{Kind: KindPullReviewUnasked, Explain: "A member is no longer asked to review a pull request, because the asking was taken back.", Fields: []entry.Field{number, {Name: "reviewer", Type: entry.FieldUUID}}},
	}
}

// NewReviewBody is the body of gitReviewPullRequest.
type NewReviewBody struct {
	Verdict string `json:"verdict"`
	Head    string `json:"head"`
	Body    string `json:"body,omitempty"`
	// Comments are sent with the review, all of them or none.
	Comments []NewCommentBody `json:"comments,omitempty"`
}

// DismissBody is the body of gitDismissPullReview.
type DismissBody struct {
	Reason string `json:"reason"`
}

// ReviewBody is a review as the API shows it.
type ReviewBody struct {
	ID           string           `json:"id"`
	Seq          int              `json:"seq"`
	Verdict      string           `json:"verdict"`
	Body         string           `json:"body"`
	Revision     int              `json:"revision"`
	Head         string           `json:"head"`
	ForHead      bool             `json:"for_head"`
	Reviewer     string           `json:"reviewer"`
	ReviewerKind string           `json:"reviewer_kind"`
	OnBehalfOf   string           `json:"on_behalf_of,omitempty"`
	CreatedAt    time.Time        `json:"created_at"`
	Dismissed    *ReviewDismissed `json:"dismissed,omitempty"`
}

// ReviewDismissed says who dismissed a review, when and why.
type ReviewDismissed struct {
	By     string    `json:"by"`
	At     time.Time `json:"at"`
	Reason string    `json:"reason"`
}

// ReviewPage is a page of the reviews of a pull request, oldest first.
type ReviewPage struct {
	Items      []ReviewBody `json:"items"`
	NextCursor *string      `json:"next_cursor,omitempty"`
}

// ReviewStanding is what the reviewers of a pull request say now, and who is still asked.
type ReviewStanding struct {
	Head             string            `json:"head"`
	Approvals        int               `json:"approvals"`
	ChangesRequested int               `json:"changes_requested"`
	Rule             ApprovalRuleBody  `json:"rule"`
	Standing         []StandingBody    `json:"standing"`
	Asked            []AskedReviewBody `json:"asked"`
}

// StandingBody is the last word of one reviewer. ForHead says it is of the very commit the pull request is at.
type StandingBody struct {
	Review       string    `json:"review"`
	Reviewer     string    `json:"reviewer"`
	ReviewerKind string    `json:"reviewer_kind"`
	Verdict      string    `json:"verdict"`
	Head         string    `json:"head"`
	ForHead      bool      `json:"for_head"`
	Counts       bool      `json:"counts"`
	NotCounted   string    `json:"not_counted,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// AskedReviewBody is a member who was asked for a review and has not given one since.
type AskedReviewBody struct {
	Reviewer string    `json:"reviewer"`
	AskedBy  string    `json:"asked_by"`
	AskedAt  time.Time `json:"asked_at"`
}

// pullOf is the pull request of the route, read with no lock, with its repository.
func (h *Hosting) pullOf(ctx context.Context, call *api.OrgCall) (Repository, gitdb.GitPullRequest, error) {
	repo, err := h.pullRepository(ctx, call)
	if err != nil {
		return repo, gitdb.GitPullRequest{}, err
	}
	number, err := pullNumber(call)
	if err != nil {
		return repo, gitdb.GitPullRequest{}, err
	}
	row, err := gitdb.New(call.Unit.Tx()).GetPullRequest(ctx, gitdb.GetPullRequestParams{OrgID: call.Unit.Organization(), RepositoryID: repo.ID, Number: number})
	if tenancy.IsNoRows(err) {
		err = pullProblem(pulls.ErrNotFound)
	}
	return repo, row, err
}

// lockPullOf locks a pull request that was read. What the caller prepared from the read must still be so: it checks the row that is returned.
func lockPullOf(ctx context.Context, u *work.Unit, id uuid.UUID) (gitdb.GitPullRequest, error) {
	row, err := gitdb.New(u.Tx()).LockPullRequestByID(ctx, gitdb.LockPullRequestByIDParams{OrgID: u.Organization(), ID: id})
	if tenancy.IsNoRows(err) {
		err = pullProblem(pulls.ErrNotFound)
	}
	return row, err
}

// reviewable refuses a review of another commit than the one the pull request is at, and a decision on one that is over.
func reviewable(row gitdb.GitPullRequest, head string, v pulls.Verdict) error {
	if s := pulls.State(row.State); v != pulls.Comment && s != pulls.Open && s != pulls.Queued {
		return pullProblem(pulls.Refuse("the pull request is %s, so it is no longer decided on; a comment is still welcome", row.State))
	}
	if head != row.Head {
		return pullProblem(pulls.Refuse("the code changed since you read it: the pull request is at %s now, and your review is of %s; read what changed and review again", short(row.Head), short(head)))
	}
	return nil
}

func short(commit string) string { return commit[:min(len(commit), 10)] }

// mayReviewAs refuses what is neither a person, an agent nor a service account: a deploy key or a pipeline item says nothing about a change.
func mayReviewAs(k entry.ActorKind) error {
	switch k {
	case entry.ActorPerson, entry.ActorAgent, entry.ActorService:
		return nil
	}
	return api.NewError("forbidden", "Only a member, an agent or a service account reviews a pull request.")
}

// reviewPull records a review of the head the reviewer read. The text is sealed before the row is locked, and the head is looked at again
// under the lock: a push that was followed meanwhile refuses the review, so no one approves code they did not see.
func (h *Hosting) reviewPull(ctx context.Context, call *api.OrgCall, in NewReviewBody) (ReviewBody, error) {
	u, v := call.Unit, pulls.Verdict(in.Verdict)
	if err := mayReviewAs(u.Actor().Kind); err != nil {
		return ReviewBody{}, err
	}
	repo, seen, err := h.pullOf(ctx, call)
	if err != nil {
		return ReviewBody{}, err
	}
	if repo.Archived {
		return ReviewBody{}, errArchived()
	}
	if err = pulls.CheckReview(v, in.Body, len(in.Comments), string(u.Actor().Kind)); err != nil {
		return ReviewBody{}, pullProblem(err)
	}
	if err = reviewable(seen, in.Head, v); err != nil {
		return ReviewBody{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return ReviewBody{}, err
	}
	sealed, threads, err := h.preparedReview(ctx, call, seen, id, in)
	if err != nil {
		return ReviewBody{}, err
	}
	row, err := lockPullOf(ctx, u, seen.ID)
	if err != nil {
		return ReviewBody{}, err
	}
	if err = reviewable(row, in.Head, v); err != nil {
		return ReviewBody{}, err
	}
	if len(threads) > 0 && row.MergeBase != seen.MergeBase {
		return ReviewBody{}, pullProblem(pulls.Refuse("the pull request changed while you reviewed it; read it again"))
	}
	made, err := insertReview(ctx, u, row, id, v, sealed)
	if err != nil {
		return ReviewBody{}, err
	}
	for _, t := range threads {
		if _, _, err = insertThread(ctx, u, row, t, &id); err != nil {
			return ReviewBody{}, err
		}
	}
	return reviewBodyOf(made, row.Head, in.Body, ""), nil
}

// preparedReview seals the text of a review and makes its comments ready, and asks for the keys, all before any lock is taken.
func (h *Hosting) preparedReview(ctx context.Context, call *api.OrgCall, seen gitdb.GitPullRequest, id uuid.UUID, in NewReviewBody) (module.Sealed, []newThread, error) {
	sealed, err := h.sealReview(ctx, call.Unit, pullReviewBodyColumn, id, in.Body)
	if err != nil {
		return sealed, nil, err
	}
	threads, err := h.makeThreads(ctx, call, seen, in.Comments)
	if err != nil {
		return sealed, nil, err
	}
	return sealed, threads, h.warmKeys(ctx, call.Unit)
}

// makeThreads makes the comments of a review ready to be written, and says which of them is refused.
func (h *Hosting) makeThreads(ctx context.Context, call *api.OrgCall, seen gitdb.GitPullRequest, in []NewCommentBody) ([]newThread, error) {
	m := threadMaker{h: h, row: seen, files: map[string]gitview.Blob{}}
	out := make([]newThread, 0, len(in))
	for i, c := range in {
		t, err := m.make(ctx, call, c)
		if err != nil {
			return nil, commentProblem(err, i+1, len(in))
		}
		out = append(out, t)
	}
	return out, nil
}

// insertReview writes a review of a locked pull request. The one who was asked for it is asked no longer.
func insertReview(ctx context.Context, u *work.Unit, row gitdb.GitPullRequest, id uuid.UUID, v pulls.Verdict, sealed module.Sealed) (gitdb.GitPullReview, error) {
	q, by := gitdb.New(u.Tx()), u.Actor()
	made, err := q.InsertPullReview(ctx, gitdb.InsertPullReviewParams{OrgID: u.Organization(), ID: id, RepositoryID: row.RepositoryID, PullRequestID: row.ID,
		Revision: row.RevisionCount, Head: row.Head, TargetBranch: row.TargetBranch, Verdict: string(v), BodySealed: sealed, ActorKind: string(by.Kind), Actor: by.Ref, OnBehalfOf: behalfOf(by), Now: u.Now()})
	if err != nil {
		return made, err
	}
	if by.Kind == entry.ActorPerson {
		if _, err = q.RemovePullReviewer(ctx, gitdb.RemovePullReviewerParams{OrgID: u.Organization(), PullRequestID: row.ID, Reviewer: by.Ref}); err != nil {
			return made, err
		}
	}
	return made, u.Record(ctx, entry.Entry{Kind: KindPullReviewed, Target: pullTarget(row.ID), Facts: map[string]any{
		"number": int64(row.Number), "review": id, "verdict": string(v), "head": row.Head, "own": ownWork(row, by), "by_agent": by.Kind == entry.ActorAgent}})
}

// ownWork says whether the actor opened the pull request, or an agent opened it for them.
func ownWork(row gitdb.GitPullRequest, by entry.Actor) bool {
	return isAuthor(by, row) || by.Kind == entry.ActorPerson && row.AuthorOnBehalfOf != nil && *row.AuthorOnBehalfOf == by.Ref
}

func (h *Hosting) sealReview(ctx context.Context, u *work.Unit, column string, id uuid.UUID, text string) (module.Sealed, error) {
	return h.sealIn(ctx, u, pullReviewTable, column, id, text)
}

// openReview opens what a review and its dismissal say.
func (h *Hosting) openReview(ctx context.Context, u *work.Unit, r gitdb.GitPullReview) (body, reason string, err error) {
	body, err = h.openIn(ctx, u, pullReviewTable, pullReviewBodyColumn, r.ID, r.BodySealed)
	if err != nil || r.DismissedAt == nil {
		return body, "", err
	}
	reason, err = h.openIn(ctx, u, pullReviewTable, pullReviewReasonColumn, r.ID, r.DismissedReasonSealed)
	return body, reason, err
}

func reviewBodyOf(r gitdb.GitPullReview, head, body, reason string) ReviewBody {
	out := ReviewBody{ID: r.ID.String(), Seq: int(r.Seq), Verdict: r.Verdict, Body: body, Revision: int(r.Revision), Head: r.Head, ForHead: r.Head == head,
		Reviewer: r.Actor.String(), ReviewerKind: r.ActorKind, CreatedAt: r.CreatedAt.UTC()}
	if r.OnBehalfOf != nil {
		out.OnBehalfOf = r.OnBehalfOf.String()
	}
	if r.DismissedAt != nil && r.DismissedBy != nil {
		out.Dismissed = &ReviewDismissed{By: r.DismissedBy.String(), At: r.DismissedAt.UTC(), Reason: reason}
	}
	return out
}

func (h *Hosting) listPullReviews(ctx context.Context, call *api.OrgCall, _ api.None) (ReviewPage, error) {
	_, row, err := h.pullOf(ctx, call)
	if err != nil {
		return ReviewPage{}, err
	}
	page, err := call.Page()
	if err != nil {
		return ReviewPage{}, err
	}
	after, err := seqAfter(page.After)
	if err != nil {
		return ReviewPage{}, err
	}
	rows, err := gitdb.New(call.Unit.Tx()).ListPullReviews(ctx, gitdb.ListPullReviewsParams{OrgID: call.Unit.Organization(), PullRequestID: row.ID, After: after, PageSize: pageSize(page.Limit)})
	if err != nil {
		return ReviewPage{}, err
	}
	more := len(rows) > page.Limit
	if more {
		rows = rows[:page.Limit]
	}
	out := ReviewPage{Items: make([]ReviewBody, 0, len(rows))}
	for _, r := range rows {
		body, reason, oerr := h.openReview(ctx, call.Unit, r)
		if oerr != nil {
			return ReviewPage{}, oerr
		}
		out.Items = append(out.Items, reviewBodyOf(r, row.Head, body, reason))
	}
	if more {
		out.NextCursor, err = page.Next([]string{strconv.Itoa(int(rows[len(rows)-1].Seq))})
	}
	return out, err
}

// dismissReview takes the weight from a review, with a reason that stays beside it. The reviewer may take back their own; for another's it
// takes a maintainer, so the author of a change does not clear the way for it.
func (h *Hosting) dismissReview(ctx context.Context, call *api.OrgCall, in DismissBody) (ReviewBody, error) {
	u := call.Unit
	reason := strings.TrimSpace(in.Reason)
	if reason == "" || len(reason) > maxDismissReason {
		return ReviewBody{}, api.NewError("unprocessable", fmt.Sprintf("Say why the review is dismissed, in at most %d bytes: the reason is shown beside it.", maxDismissReason))
	}
	_, seen, err := h.pullOf(ctx, call)
	if err != nil {
		return ReviewBody{}, err
	}
	id, err := uuid.Parse(call.Path("review"))
	if err != nil {
		return ReviewBody{}, noSuchReview()
	}
	q, org := gitdb.New(u.Tx()), u.Organization()
	r, err := q.GetPullReview(ctx, gitdb.GetPullReviewParams{OrgID: org, PullRequestID: seen.ID, ID: id})
	if tenancy.IsNoRows(err) {
		return ReviewBody{}, noSuchReview()
	}
	if err != nil {
		return ReviewBody{}, err
	}
	if err = h.mayDismiss(ctx, u, r); err != nil {
		return ReviewBody{}, err
	}
	body, _, err := h.openReview(ctx, u, r)
	if err != nil {
		return ReviewBody{}, err
	}
	sealed, err := h.sealReview(ctx, u, pullReviewReasonColumn, id, reason)
	if err != nil {
		return ReviewBody{}, err
	}
	if err = h.warmKeys(ctx, u); err != nil {
		return ReviewBody{}, err
	}
	// The pull request is locked as for a review: what decides whether it may be merged reads the reviews under the same lock.
	row, err := lockPullOf(ctx, u, seen.ID)
	if err != nil {
		return ReviewBody{}, err
	}
	done, err := q.DismissPullReview(ctx, gitdb.DismissPullReviewParams{OrgID: org, PullRequestID: row.ID, ID: id, Now: u.Now(), DismissedBy: u.Actor().Ref, DismissedReasonSealed: sealed})
	if tenancy.IsNoRows(err) {
		return ReviewBody{}, pullProblem(pulls.Refuse("the review was dismissed before"))
	}
	if err != nil {
		return ReviewBody{}, err
	}
	return reviewBodyOf(done, row.Head, body, reason), u.Record(ctx, entry.Entry{Kind: KindPullReviewDismissed, Target: pullTarget(row.ID), Facts: map[string]any{
		"number": int64(row.Number), "review": id, "verdict": done.Verdict, "reviewer": done.Actor}})
}

func noSuchReview() error { return api.NewError("not_found", "There is no such review.") }

func (h *Hosting) mayDismiss(ctx context.Context, u *work.Unit, r gitdb.GitPullReview) error {
	if by := u.Actor(); string(by.Kind) == r.ActorKind && by.Ref == r.Actor {
		return nil
	}
	if h.maintainer != nil && u.Actor().Kind == entry.ActorPerson { // an agent decides nothing about a review (GIT-30)
		if ok, err := h.maintainer(ctx, u); err == nil && ok {
			return nil
		}
	}
	return api.NewError("forbidden", "Only a maintainer dismisses the review of someone else. Its reviewer can take it back, or review again.")
}

// askReviewer asks a member for a review. Asked again, they stay asked: nothing changes and nothing is recorded.
func (h *Hosting) askReviewer(ctx context.Context, call *api.OrgCall, _ api.None) (ReviewStanding, error) {
	u := call.Unit
	repo, seen, err := h.pullOf(ctx, call)
	if err != nil {
		return ReviewStanding{}, err
	}
	if repo.Archived {
		return ReviewStanding{}, errArchived()
	}
	reviewer, err := h.askable(ctx, u, seen, call.Path("reviewer"))
	if err != nil {
		return ReviewStanding{}, err
	}
	if err = h.warmKeys(ctx, u); err != nil {
		return ReviewStanding{}, err
	}
	row, err := lockPullOf(ctx, u, seen.ID)
	if err != nil {
		return ReviewStanding{}, err
	}
	if s := pulls.State(row.State); s != pulls.Open && s != pulls.Queued {
		return ReviewStanding{}, pullProblem(pulls.Refuse("the pull request is %s, so no review of it is asked for", row.State))
	}
	id, err := uuid.NewV7()
	if err != nil {
		return ReviewStanding{}, err
	}
	q := gitdb.New(u.Tx())
	n, err := q.AskPullReviewer(ctx, gitdb.AskPullReviewerParams{OrgID: u.Organization(), ID: id, PullRequestID: row.ID, Reviewer: reviewer, AskedBy: u.Actor().Ref, Now: u.Now()})
	if err != nil {
		return ReviewStanding{}, err
	}
	out, err := h.standing(ctx, u, repo, row)
	if err != nil || n == 0 {
		return out, err
	}
	if len(out.Asked) > maxPullReviewers {
		return ReviewStanding{}, pullProblem(pulls.Refuse("%d members are asked to review this already; take one back first", maxPullReviewers))
	}
	return out, u.Record(ctx, entry.Entry{Kind: KindPullReviewAsked, Target: pullTarget(row.ID), Facts: map[string]any{"number": int64(row.Number), "reviewer": reviewer}})
}

// askable is the member an id names, when they may review the pull request and it is not their own work.
func (h *Hosting) askable(ctx context.Context, u *work.Unit, row gitdb.GitPullRequest, text string) (uuid.UUID, error) {
	reviewer, err := uuid.Parse(text)
	if err != nil {
		return reviewer, noSuchReviewer()
	}
	if ownWork(row, entry.Actor{Kind: entry.ActorPerson, Ref: reviewer}) {
		return reviewer, pullProblem(pulls.Refuse("the pull request is their own work; ask someone else to review it"))
	}
	ok, err := h.reviewsStill(ctx, u, reviewer)
	if err == nil && !ok {
		err = noSuchReviewer()
	}
	return reviewer, err
}

func noSuchReviewer() error {
	return api.NewError("unprocessable", "The one you named is not a member of the Organization who may review its pull requests. An Owner can give them the role developer.")
}

// unaskReviewer takes the asking back. One who is not asked stays so: nothing changes and nothing is recorded.
func (h *Hosting) unaskReviewer(ctx context.Context, call *api.OrgCall, _ api.None) (ReviewStanding, error) {
	u := call.Unit
	repo, seen, err := h.pullOf(ctx, call)
	if err != nil {
		return ReviewStanding{}, err
	}
	reviewer, err := uuid.Parse(call.Path("reviewer"))
	if err != nil {
		return ReviewStanding{}, noSuchReviewer()
	}
	if err = h.warmKeys(ctx, u); err != nil {
		return ReviewStanding{}, err
	}
	row, err := lockPullOf(ctx, u, seen.ID)
	if err != nil {
		return ReviewStanding{}, err
	}
	n, err := gitdb.New(u.Tx()).RemovePullReviewer(ctx, gitdb.RemovePullReviewerParams{OrgID: u.Organization(), PullRequestID: row.ID, Reviewer: reviewer})
	if err != nil {
		return ReviewStanding{}, err
	}
	out, err := h.standing(ctx, u, repo, row)
	if err != nil || n == 0 {
		return out, err
	}
	return out, u.Record(ctx, entry.Entry{Kind: KindPullReviewUnasked, Target: pullTarget(row.ID), Facts: map[string]any{"number": int64(row.Number), "reviewer": reviewer}})
}

func (h *Hosting) getReviewStanding(ctx context.Context, call *api.OrgCall, _ api.None) (ReviewStanding, error) {
	repo, row, err := h.pullOf(ctx, call)
	if err != nil {
		return ReviewStanding{}, err
	}
	return h.standing(ctx, call.Unit, repo, row)
}

// standing is what the reviewers of a pull request say now, and who is still asked.
func (h *Hosting) standing(ctx context.Context, u *work.Unit, repo Repository, row gitdb.GitPullRequest) (ReviewStanding, error) {
	read, err := h.readReviews(ctx, u, repo.ID, row)
	if err != nil {
		return ReviewStanding{}, err
	}
	asked, err := gitdb.New(u.Tx()).ListPullReviewers(ctx, gitdb.ListPullReviewersParams{OrgID: u.Organization(), PullRequestID: row.ID, Cap: maxPullReviewers + 1})
	if err != nil {
		return ReviewStanding{}, err
	}
	out := ReviewStanding{Head: row.Head, Rule: approvalRuleBody(read.rule), Standing: []StandingBody{}, Asked: make([]AskedReviewBody, 0, len(asked))}
	out.Approvals, out.ChangesRequested = read.counts()
	for _, a := range asked {
		out.Asked = append(out.Asked, AskedReviewBody{Reviewer: a.Reviewer.String(), AskedBy: a.AskedBy.String(), AskedAt: a.AskedAt.UTC()})
	}
	for _, s := range read.standing {
		out.add(s, read.at[s.ID])
	}
	return out, nil
}

// bringersAtOnce is of how many reviewers one read says whether they brought the head commit.
const bringersAtOnce = 100

// readReviews reads what the reviewers of a pull request say now, held to the rules of its target branch. It fails when a rule or the right of a
// reviewer cannot be read: an approval is never taken to count because the question could not be asked.
func (h *Hosting) readReviews(ctx context.Context, u *work.Unit, repo uuid.UUID, row gitdb.GitPullRequest) (reviewsRead, error) {
	rule, err := h.approvalRule(ctx, u, repo, row.TargetBranch)
	if err != nil {
		return reviewsRead{}, err
	}
	q, org := gitdb.New(u.Tx()), u.Organization()
	given, err := q.StandingPullReviews(ctx, gitdb.StandingPullReviewsParams{OrgID: org, PullRequestID: row.ID})
	if err != nil {
		return reviewsRead{}, err
	}
	pusher, err := q.PullHeadPusher(ctx, gitdb.PullHeadPusherParams{OrgID: org, PullRequestID: row.ID, Head: row.Head})
	if err != nil {
		return reviewsRead{}, err
	}
	// Who left the branch at the head is asked for too: their push may have been recorded only after the pull request was opened.
	last, err := branchPusher(ctx, u, repo, row.SourceBranch, row.Head)
	if err != nil {
		return reviewsRead{}, err
	}
	if last.ID != uuid.Nil {
		pusher.ActorKind, pusher.Actor = last.Kind, last.ID
	}
	out := reviewsRead{rule: rule, at: make(map[uuid.UUID]time.Time, len(given)), change: pulls.Change{Head: row.Head, Author: pulls.Party{Kind: row.AuthorActorKind, ID: row.AuthorPrincipal},
		OnBehalfOf: row.AuthorOnBehalfOf, Pusher: pulls.Party{Kind: pusher.ActorKind, ID: pusher.Actor}}}
	people := make([]uuid.UUID, 0, len(given))
	for _, g := range given {
		people = append(people, g.Actor)
	}
	for some := range slices.Chunk(people, bringersAtOnce) {
		brought, berr := q.PullHeadBringers(ctx, gitdb.PullHeadBringersParams{OrgID: org, PullRequestID: row.ID, Head: row.Head, People: some, Cap: bringersAtOnce})
		if berr != nil {
			return reviewsRead{}, berr
		}
		out.change.Brought = append(out.change.Brought, brought...)
	}
	out.change.Brought = append(out.change.Brought, pusher.Actor)
	for _, g := range ofBranch(given, row.TargetBranch) {
		out.given = append(out.given, pulls.Given{ID: g.ID, By: pulls.Party{Kind: g.ActorKind, ID: g.Actor}, Verdict: pulls.Verdict(g.Verdict), Head: g.Head, Seq: int64(g.Seq)})
		out.at[g.ID] = g.CreatedAt.UTC()
	}
	for _, s := range pulls.Stand(out.given, out.change, rule) {
		if s.Verdict == pulls.Approve && s.NotCounted == "" {
			ok, aerr := h.reviewsStill(ctx, u, s.By.ID)
			if aerr != nil {
				return reviewsRead{}, aerr
			}
			if !ok {
				s.NotCounted = reviewerGone
			}
		}
		out.standing = append(out.standing, s)
	}
	return out, nil
}

func (out *ReviewStanding) add(s pulls.Standing, at time.Time) {
	out.Standing = append(out.Standing, StandingBody{Review: s.ID.String(), Reviewer: s.By.ID.String(), ReviewerKind: s.By.Kind, Verdict: string(s.Verdict), Head: s.Head,
		ForHead: s.ForHead, Counts: s.NotCounted == "", NotCounted: s.NotCounted, CreatedAt: at})
}

// reviewsStill says whether a person may review pull requests of the Organization now.
func (h *Hosting) reviewsStill(ctx context.Context, u *work.Unit, person uuid.UUID) (bool, error) {
	if h.memberHolds == nil {
		return false, errors.New("git: a review asks what a member may do, and the server gave the module no way to ask")
	}
	return h.memberHolds(ctx, u, person, PermissionReview)
}

// approvalRule is what the rules that cover a branch ask of an approval, the strictest of them. A rule that cannot be read is an error.
func (h *Hosting) approvalRule(ctx context.Context, u *work.Unit, repo uuid.UUID, branch string) (pulls.ReviewRule, error) {
	var out pulls.ReviewRule
	all, err := h.refRulesOf(ctx, u, repo)
	if err != nil {
		return out, err
	}
	for _, r := range all {
		covers, cerr := refrule.Covering([]refrule.Rule{r.judged()}, branchRefPrefix+branch)
		if cerr != nil {
			return out, cerr
		}
		if len(covers) > 0 {
			out = out.With(r.Approvals)
		}
	}
	return out, nil
}
