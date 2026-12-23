package git

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// The merge of a pull request is a commit the server makes, in the three steps of every such commit (commits.go): it is put together beside the
// repository and decided on in the unit of the request, given to Git as a push with no transaction open, and recorded in a second unit, or by the
// job when that unit does not come. Its intent names the pull request, so whoever records the commit records the merge with it, in one unit.
//
// What may be merged is judged for one commit, the head the caller names: the reviews and the rules of the branch are read in the first unit and
// again right before Git is asked, Git takes the source only at that commit and moves the target only from where the merge was made, so nothing
// that nobody looked at is merged and no push is lost. The rules of the refs judge the move as they do a push, with two differences: a branch
// that takes no direct push takes a merge, and a branch that only maintainers and Owners move takes the merge of a developer when one who may
// move it approved this very commit (agreed).

const (
	// PermissionMerge is the permission to merge pull requests.
	PermissionMerge = "git.merge"
	// KindPullMerged is the entry of a merge.
	KindPullMerged entry.Kind = "git.pull_merged"
)

func pullMergeKinds() []entry.Spec {
	return []entry.Spec{{Kind: KindPullMerged, Explain: "A pull request was merged: how, the commit that was merged, the commit its target branch is at since, and whether its source branch was deleted in the same move. An entry a job wrote names who merged.", Fields: []entry.Field{
		{Name: "number", Type: entry.FieldInt}, {Name: "method", Type: entry.FieldString, Max: 16}, {Name: "head", Type: entry.FieldString, Max: 64}, {Name: "commit", Type: entry.FieldString, Max: 64},
		{Name: "branch_deleted", Type: entry.FieldBool}, {Name: "by_kind", Type: entry.FieldString, Max: 32}, {Name: "by", Type: entry.FieldUUID},
	}}}
}

// MergeBlockerBody is a reason why a pull request cannot be merged now.
type MergeBlockerBody struct {
	Code  string `json:"code"`
	Text  string `json:"text"`
	Whose string `json:"whose"`
}

// MergeabilityBody says whether a pull request can be merged now, for the commits it is at.
type MergeabilityBody struct {
	Head          string             `json:"head"`
	Base          string             `json:"base"`
	State         string             `json:"state"`
	CanMerge      bool               `json:"can_merge"`
	Blockers      []MergeBlockerBody `json:"blockers"`
	Conflicts     []string           `json:"conflicts"`
	ConflictsMore bool               `json:"conflicts_more"`
	ChecksJudged  bool               `json:"checks_judged"`
	ChecksText    string             `json:"checks_text"`
	Methods       []string           `json:"methods"`
	DefaultMethod string             `json:"default_method"`
}

// MergeBody is the body of gitMergePullRequest.
type MergeBody struct {
	Head         string `json:"head"`
	Method       string `json:"method,omitempty"`
	Title        string `json:"title,omitempty"`
	Body         string `json:"body,omitempty"`
	DeleteBranch bool   `json:"delete_branch,omitempty"`
}

// MergedBody is the answer of gitMergePullRequest.
type MergedBody struct {
	PullRequest   PullBody `json:"pull_request"`
	Commit        string   `json:"commit"`
	BranchDeleted bool     `json:"branch_deleted"`
	// BranchKept says why the source branch is still there although its deletion was asked for.
	BranchKept   string `json:"branch_kept,omitempty"`
	ChecksJudged bool   `json:"checks_judged"`
	ChecksText   string `json:"checks_text"`
}

// gate is what holds a merge back that is no matter of Git's.
type gate struct {
	blockers []pulls.Blocker
	// refused is the refusal of the rules of the refs, with its entry, and bypassed are the rules the one who merges went past.
	refused  *api.RefusedPush
	bypassed []api.RefBypass
	checks   []pulls.CheckVerdict
}

// gateOf judges a live pull request for the commit it is at. A rule, a review, a check or a right that cannot be read is an error, never a yes.
// The unit that decides a merge locks the checks, so that no run starts or ends between the read and the decision (readChecks).
func (h *Hosting) gateOf(ctx context.Context, u *work.Unit, repo Repository, row gitdb.GitPullRequest, deciding bool) (gate, error) {
	read, err := h.readReviews(ctx, u, repo.ID, row)
	if err != nil {
		return gate{}, err
	}
	approvals, asked := read.counts()
	g := gate{blockers: pulls.Tally{Draft: row.IsDraft, Title: row.Title, Approvals: approvals, ChangesRequested: asked, Rule: read.rule}.Blockers()}
	required, err := h.requiredChecks(ctx, u, repo.ID, row.TargetBranch)
	if err != nil {
		return gate{}, err
	}
	checks, err := h.readChecks(ctx, u, row, required, deciding)
	if err != nil {
		return gate{}, err
	}
	g.checks = checks.required
	g.blockers = append(g.blockers, pulls.CheckBlockers(checks.required)...)
	agreed, err := h.agreed(ctx, u, read)
	if err != nil {
		return gate{}, err
	}
	ref := branchRefPrefix + row.TargetBranch
	plan, err := h.judgeMoves(ctx, u, repo.ID, []api.RefChange{{Ref: ref, Old: row.Base, New: row.Head}}, serverMove{ref: ref, agreed: agreed})
	switch {
	case errors.As(err, &g.refused):
		g.blockers = append(g.blockers, branchBlocker(g.refused, row.TargetBranch))
		return g, nil
	case err != nil:
		return gate{}, err
	}
	g.bypassed = plan.Bypassed[ref]
	return g, nil
}

// agreed says whether somebody who may move the default branch approved the very commit, and neither wrote it nor ever pushed it.
func (h *Hosting) agreed(ctx context.Context, u *work.Unit, read reviewsRead) (bool, error) {
	for _, person := range pulls.Independent(read.given, read.change) {
		if h.memberHolds == nil {
			return false, errors.New("git: a merge asks what a member may do, and the server gave the module no way to ask")
		}
		if ok, err := h.memberHolds(ctx, u, person, permissionPushDefault); err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// branchBlocker is the reason a branch gives: that its repository is archived, that only maintainers and Owners move it, or one of its rules.
func branchBlocker(refused *api.RefusedPush, target string) pulls.Blocker {
	if refused.Message == archivedPush {
		return pulls.Blocker{Code: pulls.BlockArchived, Text: "the repository is archived and takes no change; take it out of the archive first"}
	}
	if refused.Record != nil {
		if kind := refused.Record.Facts["forbade"]; kind == kindDefaultBranch || kind == kindSecretRef {
			return pulls.Blocker{Code: pulls.BlockPermission, Text: fmt.Sprintf("only maintainers and Owners move %s; one of them merges it, or approves this commit, which you may then merge. The approval of the author or of one who pushed this commit is not enough", target)}
		}
	}
	_, lines, _ := strings.Cut(refused.Message, "\n")
	return pulls.Blocker{Code: pulls.BlockBranchRule, Text: "the rules of " + target + " refuse it: " + strings.Join(strings.Fields(lines), " ")}
}

// gitBlocker is the reason Git gives, or false for an error that is none.
func gitBlocker(err error) (pulls.Blocker, gitview.NoMerge, bool) {
	var no *gitview.NoMerge
	if errors.Is(err, gitview.ErrBusy) {
		return pulls.Blocker{Code: pulls.BlockChecking, Text: "the server is too busy to try the merge; ask again in a moment"}, gitview.NoMerge{}, true
	}
	if !errors.As(err, &no) {
		return pulls.Blocker{}, gitview.NoMerge{}, false
	}
	code, ok := map[string]pulls.Code{
		gitview.SourceMoved: pulls.BlockMoved, gitview.SourceGone: pulls.BlockSourceGone, gitview.TargetGone: pulls.BlockTargetGone, gitview.TargetMoved: pulls.BlockChecking,
		gitview.Conflicts: pulls.BlockConflicts, gitview.NothingToMerge: pulls.BlockNothing, gitview.Unrelated: pulls.BlockUnrelated, gitview.NotRebased: pulls.BlockMethod,
	}[no.Why]
	return pulls.Blocker{Code: code, Text: no.Detail}, *no, ok
}

func mergeOver(row gitdb.GitPullRequest) error {
	switch pulls.State(row.State) {
	case pulls.Merged:
		return pulls.Refuse("the pull request is already merged")
	case pulls.Closed:
		return pulls.Refuse("the pull request is closed; reopen it to merge it")
	}
	return nil
}

// getMergeability says whether a pull request can be merged now, and why not (gitGetPullMergeability).
func (h *Hosting) getMergeability(ctx context.Context, call *api.OrgCall, _ api.None) (MergeabilityBody, error) {
	b, c, repo, err := h.target(ctx, call)
	if err != nil {
		return MergeabilityBody{}, err
	}
	_, row, err := h.pullOf(ctx, call)
	if err != nil {
		return MergeabilityBody{}, err
	}
	out := MergeabilityBody{Head: row.Head, Base: row.Base, State: row.State, Blockers: []MergeBlockerBody{}, Conflicts: []string{}, DefaultMethod: string(gitview.MergeCommit)}
	for _, m := range gitview.Methods() {
		out.Methods = append(out.Methods, string(m))
	}
	_, out.ChecksText = checksWords(nil)
	if !pullLive(row) {
		return out, nil
	}
	g, err := h.gateOf(ctx, call.Unit, repo, row, false)
	if err != nil {
		return MergeabilityBody{}, problem(err)
	}
	out.ChecksJudged, out.ChecksText = checksWords(g.checks)
	if _, tried := b.PrepareMerge(ctx, c, gitview.Merge{Source: row.SourceBranch, Target: row.TargetBranch, Head: row.Head, Method: gitview.MergeCommit, Try: true}); tried != nil {
		why, no, ok := gitBlocker(tried)
		if !ok {
			return MergeabilityBody{}, browseProblem(tried)
		}
		g.blockers = append(g.blockers, why)
		if no.Why == gitview.Conflicts {
			out.Conflicts, out.ConflictsMore = no.Files, no.More
		}
	}
	for _, why := range g.blockers {
		out.Blockers = append(out.Blockers, MergeBlockerBody{Code: string(why.Code), Text: why.Text, Whose: why.Whose()})
	}
	out.State = pulls.Readiness(g.blockers)
	if out.State == pulls.ReadyToMerge && !repo.Archived && call.Unit.Actor().Kind != entry.ActorAgent {
		if h.may == nil {
			return MergeabilityBody{}, errors.New("git: a merge asks what its caller may do, and the server gave the module no way to ask")
		}
		out.CanMerge, err = h.may(ctx, call.Unit, PermissionMerge)
	}
	return out, err
}

// landing is a merge on its way from the first unit to its record.
type landing struct {
	madeCommit
	row    gitdb.GitPullRequest
	method gitview.Method
	// drop says the source branch goes with the merge, and kept why it does not although it was asked for.
	drop bool
	kept string
	// checks are the required checks the merge was decided on.
	checks []pulls.CheckVerdict
}

// mergePull merges a pull request (gitMergePullRequest).
func (h *Hosting) mergePull(ctx context.Context, call *api.OrgCall, in MergeBody) (MergedBody, error) {
	b, c, repo, err := h.target(ctx, call)
	if err != nil {
		return MergedBody{}, err
	}
	if repo.Archived {
		return MergedBody{}, archivedCommit()
	}
	if call.Unit.Actor().Kind == entry.ActorAgent {
		return MergedBody{}, api.NewError("forbidden", "A person merges a pull request; an agent opens it and comments on it.")
	}
	_, row, err := h.pullOf(ctx, call)
	if err != nil {
		return MergedBody{}, err
	}
	if err = mergeable(row, in.Head); err != nil {
		return MergedBody{}, pullProblem(err)
	}
	l := &landing{row: row, method: gitview.Method(in.Method), madeCommit: madeCommit{h: h, b: b, c: c, repo: repo, branch: row.TargetBranch, who: call.Unit.Actor(), org: call.Unit.Slug()}}
	if in.Method == "" {
		l.method = gitview.MergeCommit
	}
	message, err := l.message(ctx, call.Unit, in)
	if err != nil {
		return MergedBody{}, err
	}
	if in.DeleteBranch {
		if l.drop, l.kept, err = l.mayDrop(ctx, call.Unit); err != nil {
			return MergedBody{}, err
		}
	}
	by, _ := h.signature(call.Unit.Actor())
	l.prepared, err = b.PrepareMerge(ctx, c, gitview.Merge{Source: row.SourceBranch, Target: row.TargetBranch, Head: row.Head, Method: l.method, Message: message, CreditAuthors: l.method == gitview.Squash,
		By: by, When: call.Unit.Now(), DeleteSource: l.drop})
	if err != nil {
		return MergedBody{}, mergeProblem(err)
	}
	out, err := l.decide(ctx, call)
	if err != nil {
		h.letGo(ctx, b, c, l.prepared)
	}
	return out, err
}

// mergeable refuses a pull request that is over, and another commit than the one it is at.
func mergeable(row gitdb.GitPullRequest, head string) error {
	if err := mergeOver(row); err != nil {
		return err
	}
	if head != row.Head {
		return pulls.Refuse("the code changed since you read it: the pull request is at %s now, and you asked to merge %s; read what changed and merge again", short(row.Head), short(head))
	}
	return nil
}

// mergeProblem is the answer for a merge Git did not put together.
func mergeProblem(err error) error {
	if errors.Is(err, gitview.ErrBusy) {
		return commitProblem(err, CommitFilesBody{})
	}
	if why, _, ok := gitBlocker(err); ok {
		return notMerged([]pulls.Blocker{why})
	}
	return browseProblem(err)
}

func notMerged(blockers []pulls.Blocker) error {
	words := make([]string, len(blockers))
	for i, b := range blockers {
		words[i] = b.Text
	}
	return api.NewError("conflict", "The pull request was not merged: "+strings.TrimSuffix(strings.Join(words, "; "), ".")+".")
}

// message is the message of the commit a merge or a squash makes: what the caller typed, and for what they did not the words of the pull request.
func (l *landing) message(ctx context.Context, u *work.Unit, in MergeBody) (string, error) {
	if l.method == gitview.Rebase {
		if in.Title != "" || in.Body != "" {
			return "", api.NewError("unprocessable", "A rebase keeps the messages of the commits, so it takes no title and no body.")
		}
		return "", nil
	}
	if namesBehalf(in.Body) {
		return "", behalfRefused()
	}
	text, err := l.h.openBody(ctx, u, l.row)
	if err != nil {
		return "", err
	}
	from := pulls.Landed{Number: int(l.row.Number), Title: l.row.Title, Body: text, Source: l.row.SourceBranch}
	title, body := from.MergeMessage()
	if l.method == gitview.Squash {
		title, body = from.SquashMessage()
	}
	if namesBehalf(body) { // the author of the pull request wrote it, not the one who merges: it stands, and is no line of the server's
		body = strings.TrimSpace(body) + fmt.Sprintf("\n\nFrom pull request #%d.", l.row.Number)
	}
	if in.Title != "" {
		title = in.Title
	}
	if in.Title != "" || in.Body != "" {
		body = in.Body
	}
	return commitMessage(title, body)
}

// mayDrop says whether the source branch may go with the merge, or why it stays: it is judged as a push that deletes it, and stays too when it is
// the default branch or another live pull request names it. That it stays does not hold the merge back.
func (l *landing) mayDrop(ctx context.Context, u *work.Unit) (ok bool, kept string, err error) {
	other, err := gitdb.New(u.Tx()).OtherPullsOfBranch(ctx, gitdb.OtherPullsOfBranchParams{OrgID: u.Organization(), RepositoryID: l.repo.ID, Branch: l.row.SourceBranch, ID: l.row.ID})
	switch {
	case err == nil:
		return false, fmt.Sprintf("Pull request #%d needs the branch %s too, so it was kept.", other, l.row.SourceBranch), nil
	case !tenancy.IsNoRows(err):
		return false, "", err
	}
	ref := branchRefPrefix + l.row.SourceBranch
	plan, err := l.h.judgePush(ctx, u, l.repo.ID, []api.RefChange{{Ref: ref, Old: l.row.Head, New: strings.Repeat("0", len(l.row.Head))}})
	var refused *api.RefusedPush
	switch {
	case errors.As(err, &refused), err == nil && len(plan.Bypassed[ref]) > 0: // a merge uses nobody's bypass to delete a branch
		return false, fmt.Sprintf("The rules of the branch %s do not let it be deleted, so it was kept.", l.row.SourceBranch), nil
	case err != nil:
		return false, "", problem(err)
	}
	return true, "", nil
}

// decide is the rest of the first unit. The pull lock is taken before the pull request and its reviews are read for the decision, and the
// intent is written under it.
func (l *landing) decide(ctx context.Context, call *api.OrgCall) (MergedBody, error) {
	u := call.Unit
	if err := l.stillThere(ctx, u); err != nil {
		return MergedBody{}, err
	}
	if err := lockPullRepository(ctx, u, l.repo.ID); err != nil {
		return MergedBody{}, err
	}
	g, err := l.judged(ctx, u, true)
	if err != nil {
		return MergedBody{}, err
	}
	l.checks = g.checks
	if len(g.blockers) > 0 {
		if g.refused != nil && g.refused.Record != nil {
			return MergedBody{}, &api.RefusedPush{Message: g.refused.Message, Record: g.refused.Record, Answer: notMerged(g.blockers)} // the door answers it, with its entry
		}
		return MergedBody{}, notMerged(g.blockers)
	}
	if err = l.intend(ctx, u, unmoved(g.bypassed), l.merged()); err != nil {
		return MergedBody{}, err
	}
	api.LaterUnit(call, l.publish, l.record)
	api.LastLook(call, l.judgeAgain)
	return MergedBody{}, nil
}

// merged is what the intent says of the merge.
func (l *landing) merged() mergeOf {
	method := string(l.method)
	out := mergeOf{pull: &l.row.ID, method: &method, head: &l.row.Head, source: l.row.SourceBranch}
	if l.drop {
		out.drop = &l.row.SourceBranch
	}
	return out
}

// judged reads the pull request again and judges it, for the commit the merge was put together from.
func (l *landing) judged(ctx context.Context, u *work.Unit, deciding bool) (gate, error) {
	row, err := gitdb.New(u.Tx()).GetPullRequest(ctx, gitdb.GetPullRequestParams{OrgID: u.Organization(), RepositoryID: l.repo.ID, Number: l.row.Number})
	if tenancy.IsNoRows(err) {
		return gate{}, pullProblem(pulls.ErrNotFound)
	}
	if err != nil {
		return gate{}, err
	}
	if err = mergeable(row, l.row.Head); err != nil {
		return gate{}, pullProblem(err)
	}
	if row.TargetBranch != l.row.TargetBranch {
		return gate{}, pullProblem(pulls.Refuse("the pull request goes to another branch now; look at it again before merging"))
	}
	g, err := l.h.gateOf(ctx, u, l.repo, row, deciding)
	return g, problem(err)
}

// judgeAgain judges once more right before Git is asked. What it finds is kept for the third step, as for every commit.
func (l *landing) judgeAgain(ctx context.Context, u *work.Unit) error {
	g, err := l.judged(ctx, u, false)
	var known *api.Error
	switch {
	case errors.As(err, &known):
		l.refused = err
	case err != nil:
		l.refused = notAuthorised(err)
	case len(g.blockers) > 0:
		l.refused = notMerged(g.blockers)
		if g.refused != nil {
			l.refusal = g.refused.Record
		}
	}
	if l.isRefused() || !l.drop {
		return nil
	}
	if ok, _, derr := l.mayDrop(ctx, u); derr != nil {
		l.refused = notAuthorised(derr)
	} else if !ok {
		l.refused = api.NewError("conflict", "The source branch may not be deleted any more. Nothing was merged; merge again to keep it.")
	}
	return nil
}

// askMerge asks what the caller may do now, with no transaction open, as the commit of files does (ask).
func (l *landing) askMerge(ctx context.Context) error {
	if l.h.holds == nil {
		return errors.New("git: a merge needs to ask what its caller may do, and the server gave the module no way to")
	}
	ok, err := l.h.holds(ctx, l.who, l.org, PermissionMerge)
	switch {
	case err != nil:
		return notAuthorised(err)
	case !ok:
		return api.NewError("forbidden", "You may not merge pull requests in this Organization any more. Nothing was merged.")
	}
	l.askRuns(ctx)
	return nil
}

// publish is the second step: Git moves the target, and removes the source when it goes with it, both or neither.
func (l *landing) publish(ctx context.Context) error {
	if !l.isRefused() {
		l.refused = l.askMerge(ctx)
	}
	if l.isRefused() {
		l.h.letGo(ctx, l.b, l.c, l.prepared)
		return nil
	}
	var err error
	l.published, err = l.b.PublishWrite(ctx, l.c, l.prepared)
	switch {
	case errors.Is(err, gitview.ErrUnknown):
		return api.NewError("unavailable", "Git ended before it said whether the branch moved, so it is not known whether the pull request was merged. Read it again in a few minutes: the server finds out by itself.").WithRetryAfter(commitSettleSeconds)
	case errors.Is(err, gitview.ErrConflict):
		if l.madeBeside(ctx, err) {
			l.beside = false // the other request and this one are one move, which whoever is first records (endIntent)
			l.sourceStays(ctx)
			return nil
		}
		l.refused = api.NewError("conflict", "A push reached the branches while the merge was made. Nothing was merged and nothing was lost; look at the pull request again and merge.")
	case err != nil:
		l.refused = commitProblem(err, CommitFilesBody{})
	}
	return nil
}

// sourceStays looks whether the source branch went with a merge that another request made: that one may have kept it, or the target may have
// come to the same commit by a push. What is not known to be gone is not said to be.
func (l *landing) sourceStays(ctx context.Context) {
	tip, err := branchTip(ctx, l.b, l.c, l.row.SourceBranch)
	l.branchStays = err != nil || tip != ""
	if l.drop && l.branchStays {
		l.drop, l.kept = false, fmt.Sprintf("The merge was made by another request at the same moment, and the branch %s was not deleted with it.", l.row.SourceBranch)
	}
}

// record is the third step, in a unit of its own: the push and the merge are recorded, unless the job was first.
func (l *landing) record(ctx context.Context, call *api.OrgCall) (any, error) {
	u := call.Unit
	if l.refused != nil {
		return MergedBody{}, l.letGo(ctx, call)
	}
	text, err := l.h.openBody(ctx, u, l.row)
	if err != nil {
		return nil, err
	}
	if err = l.h.enterMerge(ctx, u, l.repo.ID); err != nil {
		return nil, err
	}
	if err = l.settle(ctx, u); err != nil {
		return nil, err
	}
	row, err := gitdb.New(u.Tx()).GetPullRequest(ctx, gitdb.GetPullRequestParams{OrgID: u.Organization(), RepositoryID: l.repo.ID, Number: l.row.Number})
	if err != nil {
		return nil, err
	}
	call.SetETag(pullETag(row))
	judged, said := checksWords(l.checks)
	return MergedBody{PullRequest: pullBodyOf(row, text), Commit: l.prepared.Commit, BranchDeleted: l.drop, BranchKept: l.kept, ChecksJudged: judged, ChecksText: said}, nil
}

// enterMerge takes the pull lock of the repository for the record of a merge, once the keys its signals are sealed with are at hand: no key is
// asked for while the lock is held.
func (h *Hosting) enterMerge(ctx context.Context, u *work.Unit, repository uuid.UUID) error {
	if err := h.warmKeys(ctx, u); err != nil {
		return err
	}
	return lockPullRepository(ctx, u, repository)
}

// recordMerge marks the pull request of an intent merged, in the unit that records its commit. One that was closed after Git merged it is
// merged: that is what the repository holds.
func recordMerge(ctx context.Context, u *work.Unit, in gitdb.GitCommitIntent, settled bool) error {
	method, head := valueOf(in.MergeMethod), valueOf(in.MergeHead)
	row, err := gitdb.New(u.Tx()).LandPullRequest(ctx, gitdb.LandPullRequestParams{OrgID: u.Organization(), ID: *in.PullRequestID, MergeCommit: in.NewCommit, MergeMethod: method, MergedBy: in.Actor, Now: u.Now()})
	if err != nil {
		return ignoreNoRows(err)
	}
	facts := map[string]any{"number": int64(row.Number), "method": method, "head": head, "commit": in.NewCommit, "branch_deleted": in.DropBranch != nil}
	if settled {
		facts["by_kind"], facts["by"] = in.ActorKind, in.Actor
	}
	return u.Record(ctx, entry.Entry{Kind: KindPullMerged, Target: pullTarget(row.ID), Facts: facts})
}

func valueOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// reviewsRead is what the reviewers of a pull request say, held to the rules of its target branch.
type reviewsRead struct {
	rule     pulls.ReviewRule
	given    []pulls.Given
	change   pulls.Change
	standing []pulls.Standing
	at       map[uuid.UUID]time.Time
}

func (r reviewsRead) counts() (approvals, changesRequested int) {
	for _, s := range r.standing {
		switch {
		case s.Verdict == pulls.RequestChanges:
			changesRequested++
		case s.NotCounted == "":
			approvals++
		}
	}
	return approvals, changesRequested
}

// ofBranch leaves out the approvals given while the change was to go to another branch: its reviewer had other rules before them.
func ofBranch(given []gitdb.StandingPullReviewsRow, branch string) []gitdb.StandingPullReviewsRow {
	return slices.DeleteFunc(given, func(g gitdb.StandingPullReviewsRow) bool {
		return g.TargetBranch != branch && g.Verdict == string(pulls.Approve)
	})
}

// unmoved are the rules a merge bypassed, as its intent keeps them: a merge removes no name as a rename does.
func unmoved(bypassed []api.RefBypass) []intentBypass {
	out := make([]intentBypass, len(bypassed))
	for i, b := range bypassed {
		out[i] = intentBypass{RefBypass: b}
	}
	return out
}
