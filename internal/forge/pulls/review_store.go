package pulls

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/ids"
	istore "github.com/jk-magic-creations/launchway/internal/store"
)

// Verdicts of a review.
const (
	VerdictComment        = "comment"
	VerdictApprove        = "approve"
	VerdictRequestChanges = "request_changes"
)

// Comment is a comment of the conversation (no Path) or a review comment
// anchored to a line, or a range of lines, of a file at a commit.
type Comment struct {
	ID       string `json:"id"`
	ReviewID string `json:"review_id,omitempty"`
	// ThreadID groups a review comment and its replies; it is the ID of the
	// first. Conversation comments have none.
	ThreadID string `json:"thread_id,omitempty"`
	Author   string `json:"author"`
	// Body is Markdown as written; clients render it with the sanitizer.
	Body string `json:"body"`
	Path string `json:"path,omitempty"`
	// CommitSHA is the commit the line numbers refer to. When the code moves,
	// the anchor is moved with it (Line changes, CommitSHA becomes the new
	// head) or, when the commented lines themselves changed, the comment is
	// marked Outdated and keeps where it was written (OrigLine).
	CommitSHA string `json:"commit_sha,omitempty"`
	// Side is "new" (the line of the file after the change) or "old" (a
	// removed line, numbered in the file before).
	Side      string `json:"side,omitempty"`
	StartLine int    `json:"start_line,omitempty"`
	Line      int    `json:"line,omitempty"`
	OrigLine  int    `json:"original_line,omitempty"`
	// Suggestion is the text that would replace the commented lines; it is
	// set when the comment holds a suggestion block.
	Suggestion string `json:"suggestion,omitempty"`
	// HasSuggestion tells an empty suggestion (delete the lines) from none.
	HasSuggestion bool `json:"has_suggestion,omitempty"`
	// AppliedBy is the commit that applied the suggestion.
	AppliedSHA string    `json:"applied_commit,omitempty"`
	Outdated   bool      `json:"outdated,omitempty"`
	Resolved   bool      `json:"resolved,omitempty"`
	ResolvedBy string    `json:"resolved_by,omitempty"`
	Deleted    bool      `json:"deleted,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Review is a verdict on the pull request as it was at a commit.
type Review struct {
	ID        string `json:"id"`
	Author    string `json:"author"`
	Verdict   string `json:"verdict"`
	Body      string `json:"body,omitempty"`
	CommitSHA string `json:"commit_sha"`
	// Role is the author's role on the repository when the review was
	// submitted (viewer, operator or admin): an approval counts toward a rule
	// that asks for a role only if it was given by that role.
	Role string `json:"role,omitempty"`
	// Groups are the groups the author belonged to when the review was
	// submitted: a review answers a request for a group, and counts as an
	// owner's approval for a group that owns a file, only through them.
	Groups []string `json:"reviewer_groups,omitempty"`
	// State is submitted or dismissed.
	State           string    `json:"state"`
	DismissedBy     string    `json:"dismissed_by,omitempty"`
	DismissedReason string    `json:"dismissed_reason,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	// Stale says the review is of an older head than the pull request has now.
	Stale bool `json:"stale,omitempty"`
}

// ErrForbidden is returned when the person may not do something to a comment
// or review (not theirs).
var ErrForbidden = errors.New("not allowed")

func fromCommentRow(r istore.PullCommentRow) Comment {
	c := Comment{ID: r.ID, ReviewID: r.ReviewID, ThreadID: r.ThreadID, Author: r.Author, Body: r.Body, Path: r.Path, CommitSHA: r.CommitSHA, Side: r.Side,
		StartLine: r.StartLine, Line: r.Line, OrigLine: r.OrigLine, Suggestion: r.Suggestion, HasSuggestion: r.HasSuggestion, AppliedSHA: r.AppliedSHA,
		Outdated: r.Outdated, Resolved: r.Resolved, ResolvedBy: r.ResolvedBy, Deleted: r.Deleted, CreatedAt: fromMS(r.CreatedAt), UpdatedAt: fromMS(r.UpdatedAt)}
	if c.Deleted {
		c.Body, c.Suggestion, c.HasSuggestion = "", "", false
	}
	return c
}

// AddComment stores a comment. A review comment names its file and line; a
// reply carries the thread of the comment it answers.
func (s *Store) AddComment(ctx context.Context, pullID string, c Comment) (Comment, error) {
	c.ID = ids.New("pcm")
	now := ms(s.now())
	if c.Path != "" && c.ThreadID == "" {
		c.ThreadID = c.ID
	}
	if c.Path != "" && c.OrigLine == 0 {
		c.OrigLine = c.Line
	}
	if err := s.pulls.AddPullComment(s.sc(ctx), pullID, istore.PullCommentRow{ID: c.ID, ReviewID: c.ReviewID, ThreadID: c.ThreadID, Author: c.Author, Body: c.Body, Path: c.Path,
		CommitSHA: c.CommitSHA, Side: c.Side, StartLine: c.StartLine, Line: c.Line, OrigLine: c.OrigLine, Suggestion: c.Suggestion, HasSuggestion: c.HasSuggestion,
		CreatedAt: now, UpdatedAt: now}); err != nil {
		return c, nf(err)
	}
	return s.Comment(ctx, pullID, c.ID)
}

// Comment finds a comment of a pull request.
func (s *Store) Comment(ctx context.Context, pullID, id string) (Comment, error) {
	r, err := s.pulls.PullComment(s.sc(ctx), pullID, id)
	if err != nil {
		return Comment{}, nf(err)
	}
	return fromCommentRow(r), nil
}

// Comments lists every comment of a pull request, oldest first.
func (s *Store) Comments(ctx context.Context, pullID string) ([]Comment, error) {
	rows, err := s.pulls.PullComments(s.sc(ctx), pullID)
	if err != nil {
		return nil, nf(err)
	}
	out := []Comment{}
	for _, r := range rows {
		out = append(out, fromCommentRow(r))
	}
	return out, nil
}

// EditComment changes a comment's text; only its author may.
func (s *Store) EditComment(ctx context.Context, pullID, id, by, body string, sugg string, hasSugg bool) (Comment, error) {
	c, err := s.Comment(ctx, pullID, id)
	if err != nil {
		return c, err
	}
	if c.Author != by {
		return c, ErrForbidden
	}
	if c.AppliedSHA != "" {
		return c, conflict("this suggestion was already applied; write a new comment")
	}
	if err := s.pulls.EditPullComment(s.sc(ctx), pullID, id, body, sugg, hasSugg, ms(s.now())); err != nil {
		return c, nf(err)
	}
	return s.Comment(ctx, pullID, id)
}

// DeleteComment removes a comment's text (the thread keeps its shape).
func (s *Store) DeleteComment(ctx context.Context, pullID, id string) error {
	return nf(s.pulls.DeletePullComment(s.sc(ctx), pullID, id, ms(s.now())))
}

// Resolve marks every comment of a thread resolved (or open again).
func (s *Store) Resolve(ctx context.Context, pullID, thread, by string, on bool) error {
	by2 := by
	if !on {
		by2 = ""
	}
	return nf(s.pulls.ResolvePullThread(s.sc(ctx), pullID, thread, by2, on, ms(s.now())))
}

// Reanchor moves a review comment's anchor.
func (s *Store) Reanchor(ctx context.Context, pullID, id string, line, start int, sha string, outdated bool) error {
	return nf(s.pulls.ReanchorPullComment(s.sc(ctx), pullID, id, line, start, sha, outdated))
}

// MarkApplied records the commit that applied a suggestion and resolves its thread.
func (s *Store) MarkApplied(ctx context.Context, pullID, id, sha, by string) error {
	c, err := s.Comment(ctx, pullID, id)
	if err != nil {
		return err
	}
	if err := s.pulls.MarkPullCommentApplied(s.sc(ctx), pullID, id, sha); err != nil {
		return nf(err)
	}
	return s.Resolve(ctx, pullID, c.ThreadID, by, true)
}

func fromReviewRow(r istore.PullReviewRow) Review {
	out := Review{ID: r.ID, Author: r.Author, Verdict: r.Verdict, Body: r.Body, CommitSHA: r.CommitSHA, Role: r.Role, State: r.State,
		DismissedBy: r.DismissedBy, DismissedReason: r.DismissedReason, CreatedAt: fromMS(r.CreatedAt)}
	_ = json.Unmarshal([]byte(r.Groups), &out.Groups)
	return out
}

// AddReview stores a review.
func (s *Store) AddReview(ctx context.Context, pullID string, r Review) (Review, error) {
	r.ID = ids.New("prv")
	if err := s.pulls.AddPullReview(s.sc(ctx), pullID, istore.PullReviewRow{ID: r.ID, Author: r.Author, Verdict: r.Verdict, Body: r.Body, CommitSHA: r.CommitSHA,
		Role: r.Role, CreatedAt: ms(s.now()), Groups: groupsJSON(r.Groups)}); err != nil {
		return r, nf(err)
	}
	return s.Review(ctx, pullID, r.ID)
}

// Review finds a review of a pull request.
func (s *Store) Review(ctx context.Context, pullID, id string) (Review, error) {
	r, err := s.pulls.PullReview(s.sc(ctx), pullID, id)
	if err != nil {
		return Review{}, nf(err)
	}
	return fromReviewRow(r), nil
}

// Reviews lists the reviews of a pull request, oldest first.
func (s *Store) Reviews(ctx context.Context, pullID string) ([]Review, error) {
	rows, err := s.pulls.PullReviews(s.sc(ctx), pullID)
	if err != nil {
		return nil, nf(err)
	}
	out := []Review{}
	for _, r := range rows {
		out = append(out, fromReviewRow(r))
	}
	return out, nil
}

// DismissReview marks a review dismissed, with who and why.
func (s *Store) DismissReview(ctx context.Context, pullID, id, by, reason string) error {
	return nf(s.pulls.DismissPullReview(s.sc(ctx), pullID, id, by, reason))
}

// Mentions lists the users a text mentions with @name, once each, in order.
func Mentions(body string) []string {
	var out []string
	seen := map[string]bool{}
	for i := 0; i < len(body); i++ {
		if body[i] != '@' || (i > 0 && isNameByte(body[i-1])) {
			continue
		}
		j := i + 1
		for j < len(body) && isNameByte(body[j]) {
			j++
		}
		if n := strings.TrimRight(body[i+1:j], ".-_"); n != "" && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
		i = j - 1
	}
	return out
}

func isNameByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '-' || b == '_' || b == '.'
}

func groupsJSON(g []string) string {
	if g == nil {
		g = []string{}
	}
	b, _ := json.Marshal(g)
	return string(b)
}
