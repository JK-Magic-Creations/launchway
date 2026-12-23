package git

import (
	"context"
	"errors"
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

// The comments on a pull request (docs/architecture/git/review.md, GIT-28). A thread stays at the commit it was started at and shows the
// lines it was about, whatever is pushed; where those lines are now is found by a job (pullplace.go).

const (
	pullThreadTable       = "git.pull_threads"
	pullThreadLinesColumn = "lines_sealed"
	pullCommentTable      = "git.pull_comments"
	pullCommentBodyColumn = "body_sealed"

	// maxThreadComments is how many comments a thread takes; a page holds each thread whole.
	maxThreadComments = 100
	// maxThreadPageBytes is the most the stored words of the comments of one page of threads come to. It holds a thread of the most
	// comments of the longest words (maxThreadComments of pulls.MaxComment), so a page always has at least one thread. The contract
	// of gitListPullThreads says this number.
	maxThreadPageBytes = 8 << 20
	// maxQuotedLines is the most bytes of the lines a comment is about, which are kept with it.
	maxQuotedLines = 64 * 1024
)

// The kinds of entry about comments. None holds what was written, nor the lines it is about.
const (
	KindPullCommented      entry.Kind = "git.pull_commented"
	KindPullCommentEdited  entry.Kind = "git.pull_comment_edited"
	KindPullCommentDeleted entry.Kind = "git.pull_comment_deleted"
	KindPullThreadResolved entry.Kind = "git.pull_thread_resolved"
	KindPullThreadReopened entry.Kind = "git.pull_thread_reopened"
	KindPullThreadsPlaced  entry.Kind = "git.pull_threads_placed"
)

func pullThreadKinds() []entry.Spec {
	number, thread := entry.Field{Name: "number", Type: entry.FieldInt}, entry.Field{Name: "thread", Type: entry.FieldUUID}
	comment := entry.Field{Name: "comment", Type: entry.FieldUUID}
	return []entry.Spec{
		{Kind: KindPullCommented, Explain: "A comment was written on a pull request: its thread, whether it started it, and whether an agent wrote it.", Fields: []entry.Field{
			number, thread, comment, {Name: "started", Type: entry.FieldBool}, {Name: "by_agent", Type: entry.FieldBool}}},
		{Kind: KindPullCommentEdited, Explain: "The writer of a comment on a pull request changed its words.", Fields: []entry.Field{number, thread, comment}},
		{Kind: KindPullCommentDeleted, Explain: "A comment on a pull request was deleted, and its words are gone: whose it was.", Fields: []entry.Field{
			number, thread, comment, {Name: "writer", Type: entry.FieldUUID}}},
		{Kind: KindPullThreadResolved, Explain: "A thread of comments on a pull request was resolved.", Fields: []entry.Field{number, thread}},
		{Kind: KindPullThreadReopened, Explain: "A resolved thread of comments on a pull request was opened again.", Fields: []entry.Field{number, thread}},
		{Kind: KindPullThreadsPlaced, Explain: "After a push, the lines that comments on a pull request are about were looked for in the new code: how many threads, and how many of them are outdated because the lines changed or are gone.", Fields: []entry.Field{
			number, {Name: "threads", Type: entry.FieldInt}, {Name: "outdated", Type: entry.FieldInt}}},
	}
}

// NewCommentBody is a comment that starts a thread: about the pull request, a file (path) or lines of it (line, and start_line for more).
type NewCommentBody struct {
	Body      string `json:"body"`
	Path      string `json:"path,omitempty"`
	Side      string `json:"side,omitempty"`
	StartLine int    `json:"start_line,omitempty"`
	Line      int    `json:"line,omitempty"`
}

// NewThreadBody is the body of gitStartPullThread.
type NewThreadBody struct {
	Head string `json:"head"`
	NewCommentBody
}

// CommentTextBody is the body of a reply and of an edit.
type CommentTextBody struct {
	Body string `json:"body"`
}

// ResolvedBody is the body of gitResolvePullThread.
type ResolvedBody struct {
	Resolved bool `json:"resolved"`
}

// ThreadBody is a thread as the API shows it. Commit, StartLine and Line are where it was started; Now is where those lines are in the pull
// request as it is, and absent when the thread is about no file.
type ThreadBody struct {
	ID         string        `json:"id"`
	Seq        int           `json:"seq"`
	Revision   int           `json:"revision"`
	Path       string        `json:"path,omitempty"`
	Side       string        `json:"side,omitempty"`
	Commit     string        `json:"commit"`
	StartLine  int           `json:"start_line,omitempty"`
	Line       int           `json:"line,omitempty"`
	Lines      string        `json:"lines,omitempty"`
	Now        *ThreadPlace  `json:"now,omitempty"`
	Resolved   bool          `json:"resolved"`
	ResolvedBy string        `json:"resolved_by,omitempty"`
	ResolvedAt *time.Time    `json:"resolved_at,omitempty"`
	CreatedAt  time.Time     `json:"created_at"`
	Comments   []CommentBody `json:"comments"`
}

// ThreadPlace is where the lines of a thread are now. Pending says a push was not looked at yet, so the place is of the commit before it.
type ThreadPlace struct {
	State     string `json:"state"`
	Commit    string `json:"commit"`
	StartLine int    `json:"start_line,omitempty"`
	Line      int    `json:"line,omitempty"`
}

// The states of a place.
const (
	placeCurrent  = "current"
	placePending  = "pending"
	placeOutdated = "outdated"
)

// CommentBody is a comment as the API shows it. A deleted one keeps its place in the thread and has no words.
type CommentBody struct {
	ID         string     `json:"id"`
	Seq        int        `json:"seq"`
	Body       string     `json:"body"`
	Review     string     `json:"review,omitempty"`
	Writer     string     `json:"writer"`
	WriterKind string     `json:"writer_kind"`
	OnBehalfOf string     `json:"on_behalf_of,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	EditedAt   *time.Time `json:"edited_at,omitempty"`
	DeletedAt  *time.Time `json:"deleted_at,omitempty"`
}

// ThreadPage is a page of the threads of a pull request, in the order they were started, each with all its comments.
type ThreadPage struct {
	Items      []ThreadBody `json:"items"`
	NextCursor *string      `json:"next_cursor,omitempty"`
}

// newThread is a thread that is ready to be written: checked against the file it is about, and sealed.
type newThread struct {
	id, comment uuid.UUID
	at          pulls.Anchor
	commit      string
	quoted      string
	lines, body module.Sealed
	text        string
}

// threadMaker makes threads of comments of one pull request, and reads each file once. Its refusals are those of the pull request rules.
type threadMaker struct {
	h     *Hosting
	row   gitdb.GitPullRequest
	files map[string]gitview.Blob
}

// make checks a comment and seals it. It reads Git and may call the key service, so it is done before any lock.
func (m *threadMaker) make(ctx context.Context, call *api.OrgCall, in NewCommentBody) (newThread, error) {
	t := newThread{at: pulls.Anchor{Path: in.Path, Side: pulls.Side(in.Side), StartLine: in.StartLine, Line: in.Line}, text: in.Body, commit: m.row.Head}
	if err := pulls.CheckComment(in.Body); err != nil {
		return t, err
	}
	var err error
	if in.Path == "" {
		if !t.at.WholeFile() {
			return t, pulls.Invalid("Name the file whose lines the comment is about.")
		}
		t.at.Side = pulls.SideNew
	} else if err = t.at.Validate(); err != nil {
		return t, err
	}
	if t.at.Side == pulls.SideOld {
		t.commit = m.row.MergeBase
	}
	if in.Path != "" {
		if t.quoted, err = m.quote(ctx, call, t); err != nil {
			return t, err
		}
	}
	if t.id, err = uuid.NewV7(); err != nil {
		return t, err
	}
	if t.comment, err = uuid.NewV7(); err != nil {
		return t, err
	}
	if t.quoted != "" {
		if t.lines, err = m.h.sealIn(ctx, call.Unit, pullThreadTable, pullThreadLinesColumn, t.id, t.quoted); err != nil {
			return t, err
		}
	}
	t.body, err = m.h.sealIn(ctx, call.Unit, pullCommentTable, pullCommentBodyColumn, t.comment, in.Body)
	return t, err
}

// commentProblem is the answer to a comment that was not made, the n-th of those sent together: a refusal of one of several says which.
func commentProblem(err error, n, of int) error {
	var refused *pulls.Refused
	if !errors.As(err, &refused) {
		return err
	}
	if of > 1 {
		return pullProblem(pulls.Invalid("Comment %d of %d: %s", n, of, refused.Words))
	}
	return pullProblem(err)
}

// quote reads the lines a comment is about from the file at its commit, and refuses the comment when they are not there.
func (m *threadMaker) quote(ctx context.Context, call *api.OrgCall, t newThread) (string, error) {
	blob, err := m.file(ctx, call, t.commit, t.at.Path)
	if errors.Is(err, gitview.ErrNoPath) {
		return "", pulls.Invalid("There is no file %s on the %s side of the pull request.", t.at.Path, t.at.Side)
	}
	if err != nil {
		return "", pullReadProblem(err, m.row)
	}
	if t.at.WholeFile() {
		return "", nil
	}
	if blob.Kind != "file" || blob.Binary || blob.Encoding != "utf8" {
		return "", pulls.Invalid("%s is not a text file, so a comment is about the whole of it: leave the line out.", t.at.Path)
	}
	lines := pulls.Lines(blob.Content)
	if blob.Truncated && t.at.Line >= len(lines) {
		return "", pulls.Invalid("%s is too large to be read as far as that line. Comment on the whole file: leave the line out.", t.at.Path)
	}
	if err = t.at.Within(len(lines)); err != nil {
		return "", err
	}
	quoted := strings.Join(lines[t.at.StartLine-1:t.at.Line], "\n")
	if len(quoted) > maxQuotedLines {
		return "", pulls.Invalid("Those lines are %d KiB; a comment is about at most %d KiB of code. Choose fewer lines.", len(quoted)/1024, maxQuotedLines/1024)
	}
	return quoted + "\n", nil
}

func (m *threadMaker) file(ctx context.Context, call *api.OrgCall, commit, path string) (gitview.Blob, error) {
	key := commit + ":" + path
	if blob, ok := m.files[key]; ok {
		return blob, nil
	}
	b, c, _, err := m.h.target(ctx, call)
	if err != nil {
		return gitview.Blob{}, err
	}
	blob, err := b.Blob(ctx, c, commit, path)
	if err == nil {
		m.files[key] = blob
	}
	return blob, err
}

// insertThread writes a thread and its first comment under the lock of the pull request, and records it.
func insertThread(ctx context.Context, u *work.Unit, row gitdb.GitPullRequest, t newThread, review *uuid.UUID) (gitdb.GitPullThread, gitdb.GitPullComment, error) {
	made, err := gitdb.New(u.Tx()).InsertPullThread(ctx, gitdb.InsertPullThreadParams{OrgID: u.Organization(), ID: t.id, RepositoryID: row.RepositoryID, PullRequestID: row.ID,
		Revision: row.RevisionCount, AtCommit: t.commit, Path: t.at.Path, Side: string(t.at.Side), StartLine: int32Of(t.at.StartLine), Line: int32Of(t.at.Line), LinesSealed: t.lines, Now: u.Now()})
	if err != nil {
		return made, gitdb.GitPullComment{}, err
	}
	c, err := insertComment(ctx, u, row, made, t.comment, t.body, review)
	return made, c, err
}

func insertComment(ctx context.Context, u *work.Unit, row gitdb.GitPullRequest, t gitdb.GitPullThread, id uuid.UUID, body module.Sealed, review *uuid.UUID) (gitdb.GitPullComment, error) {
	by := u.Actor()
	c, err := gitdb.New(u.Tx()).InsertPullComment(ctx, gitdb.InsertPullCommentParams{OrgID: u.Organization(), ID: id, RepositoryID: row.RepositoryID, PullRequestID: row.ID,
		ThreadID: t.ID, ReviewID: review, Seq: t.CommentCount, BodySealed: body, ActorKind: string(by.Kind), Actor: by.Ref, OnBehalfOf: behalfOf(by), Now: u.Now()})
	if err != nil {
		return c, err
	}
	return c, u.Record(ctx, entry.Entry{Kind: KindPullCommented, Target: pullTarget(row.ID), Facts: map[string]any{
		"number": int64(row.Number), "thread": t.ID, "comment": id, "started": t.CommentCount == 1, "by_agent": by.Kind == entry.ActorAgent}})
}

// startThread starts a thread at the commit the commenter read. A comment on a file is refused when a push was followed since, so that it is
// never put on lines its writer did not see; one on the pull request as a whole is not.
func (h *Hosting) startThread(ctx context.Context, call *api.OrgCall, in NewThreadBody) (ThreadBody, error) {
	seen, err := h.commentable(ctx, call)
	if err != nil {
		return ThreadBody{}, err
	}
	fresh := func(row gitdb.GitPullRequest) error {
		if in.Path == "" {
			return nil
		}
		if rerr := reviewable(row, in.Head, pulls.Comment); rerr != nil {
			return rerr
		}
		if in.Side == string(pulls.SideOld) && row.MergeBase != seen.MergeBase {
			return pullProblem(pulls.Refuse("the pull request changed while you commented; read it again"))
		}
		return nil
	}
	if err = fresh(seen); err != nil {
		return ThreadBody{}, err
	}
	m := threadMaker{h: h, row: seen, files: map[string]gitview.Blob{}}
	t, err := m.make(ctx, call, in.NewCommentBody)
	if err != nil {
		return ThreadBody{}, commentProblem(err, 1, 1)
	}
	if err = h.warmKeys(ctx, call.Unit); err != nil {
		return ThreadBody{}, err
	}
	row, err := lockPullOf(ctx, call.Unit, seen.ID)
	if err != nil {
		return ThreadBody{}, err
	}
	if err = fresh(row); err != nil {
		return ThreadBody{}, err
	}
	made, c, err := insertThread(ctx, call.Unit, row, t, nil)
	if err != nil {
		return ThreadBody{}, err
	}
	return threadBodyOf(made, row, t.quoted, []CommentBody{commentBodyOf(c, in.Body)}), nil
}

// commentable is the pull request of the route for one who comments on it: open or over, in a repository that is not archived.
func (h *Hosting) commentable(ctx context.Context, call *api.OrgCall) (gitdb.GitPullRequest, error) {
	if err := mayReviewAs(call.Unit.Actor().Kind); err != nil {
		return gitdb.GitPullRequest{}, err
	}
	repo, row, err := h.pullOf(ctx, call)
	if err == nil && repo.Archived {
		err = errArchived()
	}
	return row, err
}

// threadOf is the thread of the route, of the pull request given.
func threadOf(ctx context.Context, call *api.OrgCall, pull uuid.UUID) (gitdb.GitPullThread, error) {
	none := api.NewError("not_found", "There is no such thread of comments.")
	id, err := uuid.Parse(call.Path("thread"))
	if err != nil {
		return gitdb.GitPullThread{}, none
	}
	t, err := gitdb.New(call.Unit.Tx()).GetPullThread(ctx, gitdb.GetPullThreadParams{OrgID: call.Unit.Organization(), PullRequestID: pull, ID: id})
	if tenancy.IsNoRows(err) {
		err = none
	}
	return t, err
}

func (h *Hosting) replyThread(ctx context.Context, call *api.OrgCall, in CommentTextBody) (CommentBody, error) {
	seen, err := h.commentable(ctx, call)
	if err != nil {
		return CommentBody{}, err
	}
	u := call.Unit
	t, err := threadOf(ctx, call, seen.ID)
	if err != nil {
		return CommentBody{}, err
	}
	if err = pulls.CheckComment(in.Body); err != nil {
		return CommentBody{}, pullProblem(err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return CommentBody{}, err
	}
	sealed, err := h.sealIn(ctx, u, pullCommentTable, pullCommentBodyColumn, id, in.Body)
	if err != nil {
		return CommentBody{}, err
	}
	if err = h.warmKeys(ctx, u); err != nil {
		return CommentBody{}, err
	}
	row, err := lockPullOf(ctx, u, seen.ID)
	if err != nil {
		return CommentBody{}, err
	}
	t, err = gitdb.New(u.Tx()).CountPullComment(ctx, gitdb.CountPullCommentParams{OrgID: u.Organization(), PullRequestID: row.ID, ID: t.ID, Cap: maxThreadComments})
	if tenancy.IsNoRows(err) {
		return CommentBody{}, pullProblem(pulls.Refuse("the thread holds %d comments, the most it takes; start another", maxThreadComments))
	}
	if err != nil {
		return CommentBody{}, err
	}
	c, err := insertComment(ctx, u, row, t, id, sealed, nil)
	return commentBodyOf(c, in.Body), err
}

// commentOf is the comment of the route.
func commentOf(ctx context.Context, call *api.OrgCall, t gitdb.GitPullThread) (gitdb.GitPullComment, error) {
	none := api.NewError("not_found", "There is no such comment.")
	id, err := uuid.Parse(call.Path("comment"))
	if err != nil {
		return gitdb.GitPullComment{}, none
	}
	c, err := gitdb.New(call.Unit.Tx()).GetPullComment(ctx, gitdb.GetPullCommentParams{OrgID: call.Unit.Organization(), PullRequestID: t.PullRequestID, ThreadID: t.ID, ID: id})
	if tenancy.IsNoRows(err) || err == nil && c.DeletedAt != nil {
		err = none
	}
	return c, err
}

func wrote(by entry.Actor, c gitdb.GitPullComment) bool {
	return string(by.Kind) == c.ActorKind && by.Ref == c.Actor
}

// commentToChange is the comment of the route with its pull request and thread.
func (h *Hosting) commentToChange(ctx context.Context, call *api.OrgCall) (gitdb.GitPullRequest, gitdb.GitPullComment, error) {
	row, err := h.commentable(ctx, call)
	if err != nil {
		return row, gitdb.GitPullComment{}, err
	}
	t, err := threadOf(ctx, call, row.ID)
	if err != nil {
		return row, gitdb.GitPullComment{}, err
	}
	c, err := commentOf(ctx, call, t)
	return row, c, err
}

// editComment changes the words of a comment: only its writer does, for words stand under the name of who wrote them.
func (h *Hosting) editComment(ctx context.Context, call *api.OrgCall, in CommentTextBody) (CommentBody, error) {
	row, c, err := h.commentToChange(ctx, call)
	if err != nil {
		return CommentBody{}, err
	}
	u := call.Unit
	if !wrote(u.Actor(), c) {
		return CommentBody{}, api.NewError("forbidden", "Only its writer changes a comment. Reply to it instead.")
	}
	if err = pulls.CheckComment(in.Body); err != nil {
		return CommentBody{}, pullProblem(err)
	}
	sealed, err := h.sealIn(ctx, u, pullCommentTable, pullCommentBodyColumn, c.ID, in.Body)
	if err != nil {
		return CommentBody{}, err
	}
	c, err = gitdb.New(u.Tx()).EditPullComment(ctx, gitdb.EditPullCommentParams{OrgID: u.Organization(), ThreadID: c.ThreadID, ID: c.ID, BodySealed: sealed, Now: u.Now()})
	if tenancy.IsNoRows(err) {
		return CommentBody{}, pullProblem(pulls.Refuse("the comment was deleted"))
	}
	if err != nil {
		return CommentBody{}, err
	}
	return commentBodyOf(c, in.Body), u.Record(ctx, entry.Entry{Kind: KindPullCommentEdited, Target: pullTarget(row.ID), Facts: map[string]any{
		"number": int64(row.Number), "thread": c.ThreadID, "comment": c.ID}})
}

// deleteComment removes the words of a comment for good, for its writer or a maintainer. That there was one stays in the thread.
func (h *Hosting) deleteComment(ctx context.Context, call *api.OrgCall, _ api.None) (CommentBody, error) {
	row, c, err := h.commentToChange(ctx, call)
	if err != nil {
		return CommentBody{}, err
	}
	u := call.Unit
	if !wrote(u.Actor(), c) {
		ok := false
		if h.maintainer != nil {
			ok, err = h.maintainer(ctx, u)
		}
		if err != nil || !ok {
			return CommentBody{}, api.NewError("forbidden", "Only its writer or a maintainer deletes a comment.")
		}
	}
	now := u.Now()
	n, err := gitdb.New(u.Tx()).DeletePullComment(ctx, gitdb.DeletePullCommentParams{OrgID: u.Organization(), ThreadID: c.ThreadID, ID: c.ID, Now: now})
	if err != nil {
		return CommentBody{}, err
	}
	if n == 0 {
		return CommentBody{}, pullProblem(pulls.Refuse("the comment was deleted before"))
	}
	c.DeletedAt = &now
	return commentBodyOf(c, ""), u.Record(ctx, entry.Entry{Kind: KindPullCommentDeleted, Target: pullTarget(row.ID), Facts: map[string]any{
		"number": int64(row.Number), "thread": c.ThreadID, "comment": c.ID, "writer": c.Actor}})
}

// resolveThread resolves a thread or opens it again. One that is so already stays so: nothing changes and nothing is recorded.
func (h *Hosting) resolveThread(ctx context.Context, call *api.OrgCall, in ResolvedBody) (ThreadBody, error) {
	seen, err := h.commentable(ctx, call)
	if err != nil {
		return ThreadBody{}, err
	}
	u := call.Unit
	t, err := threadOf(ctx, call, seen.ID)
	if err != nil {
		return ThreadBody{}, err
	}
	shown, err := h.threadBodies(ctx, u, seen, []gitdb.GitPullThread{t})
	if err != nil {
		return ThreadBody{}, err
	}
	if err = h.warmKeys(ctx, u); err != nil {
		return ThreadBody{}, err
	}
	// The pull request is locked as for a review: what decides whether it may be merged counts the open threads under the same lock.
	row, err := lockPullOf(ctx, u, seen.ID)
	if err != nil {
		return ThreadBody{}, err
	}
	p, kind := gitdb.ResolvePullThreadParams{OrgID: u.Organization(), PullRequestID: row.ID, ID: t.ID, Now: u.Now()}, KindPullThreadReopened
	if in.Resolved {
		by := u.Actor().Ref
		p.ResolvedBy, kind = &by, KindPullThreadResolved
	}
	done, err := gitdb.New(u.Tx()).ResolvePullThread(ctx, p)
	if tenancy.IsNoRows(err) {
		return shown[0], nil
	}
	if err != nil {
		return ThreadBody{}, err
	}
	return threadBodyOf(done, row, shown[0].Lines, shown[0].Comments), u.Record(ctx, entry.Entry{Kind: kind, Target: pullTarget(row.ID), Facts: map[string]any{
		"number": int64(row.Number), "thread": t.ID}})
}

func (h *Hosting) listThreads(ctx context.Context, call *api.OrgCall, _ api.None) (ThreadPage, error) {
	_, row, err := h.pullOf(ctx, call)
	if err != nil {
		return ThreadPage{}, err
	}
	page, err := call.Page()
	if err != nil {
		return ThreadPage{}, err
	}
	after, err := seqAfter(page.After)
	if err != nil {
		return ThreadPage{}, err
	}
	open, _ := call.Query("open")
	rows, err := gitdb.New(call.Unit.Tx()).ListPullThreads(ctx, gitdb.ListPullThreadsParams{OrgID: call.Unit.Organization(), PullRequestID: row.ID, After: after,
		OpenOnly: open == "true", PageSize: pageSize(page.Limit)})
	if err != nil {
		return ThreadPage{}, err
	}
	more := len(rows) > page.Limit
	if more {
		rows = rows[:page.Limit]
	}
	comments, err := threadsThatFit(ctx, call.Unit, rows)
	if err != nil {
		return ThreadPage{}, err
	}
	more = more || len(comments) < len(rows)
	rows = rows[:len(comments)]
	out := ThreadPage{}
	if out.Items, err = h.openThreads(ctx, call.Unit, row, rows, comments); err != nil || !more {
		return out, err
	}
	out.NextCursor, err = page.Next([]string{strconv.Itoa(int(rows[len(rows)-1].Seq))})
	return out, err
}

// seqAfter reads the cursor of a list in the order of a number.
func seqAfter(after []string) (int32, error) {
	if len(after) == 0 {
		return 0, nil
	}
	n, err := strconv.ParseInt(after[0], 10, 32)
	if err != nil {
		return 0, api.NewError("invalid_cursor", "The cursor is not one this list gave.")
	}
	return int32(n), nil
}

// threadsThatFit reads the comments of the threads, from the first, for as long as a page of them comes to no more than
// maxThreadPageBytes: those of at least one thread, when there is one, and of no thread in part. It returns one list for each thread
// that fits. It reads a thread at a time, so what is held is never more than a page and one thread.
func threadsThatFit(ctx context.Context, u *work.Unit, rows []gitdb.GitPullThread) ([][]gitdb.GitPullComment, error) {
	q := gitdb.New(u.Tx())
	out := make([][]gitdb.GitPullComment, 0, len(rows))
	total := 0
	for _, t := range rows {
		said, err := q.CommentsOfPullThreads(ctx, gitdb.CommentsOfPullThreadsParams{OrgID: u.Organization(), ThreadIds: []uuid.UUID{t.ID}})
		if err != nil {
			return nil, err
		}
		for _, c := range said {
			total += len(c.BodySealed.Bytes())
		}
		if total > maxThreadPageBytes && len(out) > 0 {
			break
		}
		out = append(out, said)
	}
	return out, nil
}

// threadBodies opens threads with all their comments.
func (h *Hosting) threadBodies(ctx context.Context, u *work.Unit, row gitdb.GitPullRequest, rows []gitdb.GitPullThread) ([]ThreadBody, error) {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, t := range rows {
		ids = append(ids, t.ID)
	}
	all, err := gitdb.New(u.Tx()).CommentsOfPullThreads(ctx, gitdb.CommentsOfPullThreadsParams{OrgID: u.Organization(), ThreadIds: ids})
	if err != nil {
		return nil, err
	}
	of := make(map[uuid.UUID][]gitdb.GitPullComment, len(rows))
	for _, c := range all {
		of[c.ThreadID] = append(of[c.ThreadID], c)
	}
	comments := make([][]gitdb.GitPullComment, len(rows))
	for i, t := range rows {
		comments[i] = of[t.ID]
	}
	return h.openThreads(ctx, u, row, rows, comments)
}

// openThreads opens what is sealed of the threads and of their comments, one list for each thread.
func (h *Hosting) openThreads(ctx context.Context, u *work.Unit, row gitdb.GitPullRequest, rows []gitdb.GitPullThread, comments [][]gitdb.GitPullComment) ([]ThreadBody, error) {
	out := make([]ThreadBody, 0, len(rows))
	for i, t := range rows {
		var said []CommentBody
		for _, c := range comments[i] {
			text := ""
			var err error
			if c.DeletedAt == nil {
				if text, err = h.openIn(ctx, u, pullCommentTable, pullCommentBodyColumn, c.ID, c.BodySealed); err != nil {
					return nil, err
				}
			}
			said = append(said, commentBodyOf(c, text))
		}
		lines := ""
		var err error
		if !t.LinesSealed.IsZero() {
			if lines, err = h.openIn(ctx, u, pullThreadTable, pullThreadLinesColumn, t.ID, t.LinesSealed); err != nil {
				return nil, err
			}
		}
		out = append(out, threadBodyOf(t, row, lines, said))
	}
	return out, nil
}

func threadBodyOf(t gitdb.GitPullThread, row gitdb.GitPullRequest, lines string, said []CommentBody) ThreadBody {
	out := ThreadBody{ID: t.ID.String(), Seq: int(t.Seq), Revision: int(t.Revision), Path: t.Path, Commit: t.AtCommit, StartLine: int(t.StartLine), Line: int(t.Line),
		Lines: lines, Resolved: t.ResolvedAt != nil, CreatedAt: t.CreatedAt.UTC(), Comments: said}
	if t.ResolvedAt != nil && t.ResolvedBy != nil {
		at := t.ResolvedAt.UTC()
		out.ResolvedAt, out.ResolvedBy = &at, t.ResolvedBy.String()
	}
	if t.Path == "" {
		return out
	}
	out.Side = t.Side
	out.Now = &ThreadPlace{State: placeCurrent, Commit: t.SeenCommit, StartLine: int(t.SeenStartLine), Line: int(t.SeenLine)}
	switch {
	case t.IsOutdated:
		out.Now = &ThreadPlace{State: placeOutdated, Commit: t.SeenCommit}
	case t.SeenCommit != sideCommit(row, t.Side):
		out.Now.State = placePending
	}
	return out
}

// sideCommit is the commit whose files a side of a pull request shows now.
func sideCommit(row gitdb.GitPullRequest, side string) string {
	if side == string(pulls.SideOld) {
		return row.MergeBase
	}
	return row.Head
}

func commentBodyOf(c gitdb.GitPullComment, text string) CommentBody {
	out := CommentBody{ID: c.ID.String(), Seq: int(c.Seq), Body: text, Writer: c.Actor.String(), WriterKind: c.ActorKind, CreatedAt: c.CreatedAt.UTC()}
	if c.OnBehalfOf != nil {
		out.OnBehalfOf = c.OnBehalfOf.String()
	}
	if c.ReviewID != nil {
		out.Review = c.ReviewID.String()
	}
	if c.EditedAt != nil {
		at := c.EditedAt.UTC()
		out.EditedAt = &at
	}
	if c.DeletedAt != nil {
		at := c.DeletedAt.UTC()
		out.DeletedAt = &at
	}
	return out
}

// behalfOf is the person an agent acted for, for a column that is empty when there is none.
func behalfOf(by entry.Actor) *uuid.UUID {
	if by.OnBehalfOf == uuid.Nil {
		return nil
	}
	person := by.OnBehalfOf
	return &person
}

// sealIn seals a text for a column of a row of the module.
func (h *Hosting) sealIn(ctx context.Context, u *work.Unit, table, column string, id uuid.UUID, text string) (module.Sealed, error) {
	if h.sealer == nil {
		return module.Sealed{}, errors.New("git: the module was given no key service to seal with")
	}
	b, err := h.sealer.SealIn(ctx, u, table, column, id, []byte(text))
	if err != nil {
		return module.Sealed{}, err
	}
	return module.ParseSealed(b)
}

// openIn opens a text of a column of a row of the module.
func (h *Hosting) openIn(ctx context.Context, u *work.Unit, table, column string, id uuid.UUID, sealed module.Sealed) (string, error) {
	if h.sealer == nil {
		return "", errors.New("git: the module was given no key service to open with")
	}
	b, err := h.sealer.OpenIn(ctx, u, table, column, id, sealed.Bytes())
	return string(b), err
}
