package archive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jk-magic-creations/launchway/internal/forge"
	istore "github.com/jk-magic-creations/launchway/internal/store"
)

// Format is the value of a document's "format".
const Format = "launchway-archive/1"

// Limits of one import request, so that one call cannot hold the server.
const (
	MaxIssuesPerImport = 500
	MaxCommentsPerItem = 5000
	MaxBodyBytes       = 1 << 20
	MaxTitleBytes      = 1000
	MaxLabels          = 100
	DefaultPerPage     = 50
	MaxPerPage         = 200
)

// Comment is one comment of an imported issue.
type Comment struct {
	ID        string `json:"id,omitempty"` // the source's identifier, as text
	Author    string `json:"author"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at,omitempty"` // RFC 3339
	UpdatedAt string `json:"updated_at,omitempty"`
}

// Issue is one imported issue (or, with IsPullRequest, the source's record of
// a pull request that it kept in its issue list).
type Issue struct {
	Number        int       `json:"number"`
	Title         string    `json:"title"`
	State         string    `json:"state"` // open or closed
	Author        string    `json:"author"`
	Body          string    `json:"body"`
	Labels        []string  `json:"labels"`
	Milestone     string    `json:"milestone,omitempty"`
	Assignees     []string  `json:"assignees"`
	URL           string    `json:"url,omitempty"` // where it was at the source
	IsPullRequest bool      `json:"is_pull_request,omitempty"`
	CreatedAt     string    `json:"created_at,omitempty"`
	UpdatedAt     string    `json:"updated_at,omitempty"`
	ClosedAt      string    `json:"closed_at,omitempty"`
	CommentCount  int       `json:"comment_count"`
	Comments      []Comment `json:"comments,omitempty"` // only in a detail and in an import
}

// Document is what an import reads: a source's exported issues.
type Document struct {
	Format     string  `json:"format,omitempty"`
	Source     Source  `json:"source,omitempty"`
	ExportedAt string  `json:"exported_at,omitempty"`
	Issues     []Issue `json:"issues"`
}

// Source says where the document's issues came from.
type Source struct {
	Name string `json:"name,omitempty"` // such as the old server's name
	URL  string `json:"url,omitempty"`  // the repository's address there
}

// Result of an import.
type Result struct {
	Issues   int `json:"issues"`
	Comments int `json:"comments"`
	Replaced int `json:"replaced"` // issues that had been imported before
	Total    int `json:"total"`    // issues now held for the repository
}

// DB is what the store needs of a database: the Git hosting rows of the wall and the way to name the Organization of a
// context (the engine's Database does).
type DB interface {
	ForgeRows() *istore.Forge
	ScopeOf(ctx context.Context) istore.Scope
}

// Store is the archive's tables. The statements are in internal/store; every call acts for the Organization the
// context belongs to, and another Organization's repository has no imported issues here.
type Store struct {
	rows  *istore.Forge
	scope func(ctx context.Context) istore.Scope
	now   func() time.Time
}

// New makes a store.
func New(db DB) *Store { return &Store{rows: db.ForgeRows(), scope: db.ScopeOf, now: time.Now} }

// ErrNotFound is returned for an issue that was not imported.
var ErrNotFound = fmt.Errorf("%w: imported issue", forge.ErrNotFound)

// Validate checks and tidies a document; nothing is stored if it fails.
func Validate(d *Document) error {
	if d.Format != "" && d.Format != Format {
		return fmt.Errorf("%w: format is %q; this server reads %q", forge.ErrInvalid, d.Format, Format)
	}
	if len(d.Issues) == 0 {
		return fmt.Errorf("%w: the document holds no issues", forge.ErrInvalid)
	}
	if len(d.Issues) > MaxIssuesPerImport {
		return fmt.Errorf("%w: %d issues in one import; send at most %d at a time", forge.ErrInvalid, len(d.Issues), MaxIssuesPerImport)
	}
	seen := map[int]bool{}
	for i := range d.Issues {
		is := &d.Issues[i]
		switch {
		case is.Number <= 0:
			return fmt.Errorf("%w: issue %d has no number", forge.ErrInvalid, i+1)
		case seen[is.Number]:
			return fmt.Errorf("%w: issue #%d appears twice", forge.ErrInvalid, is.Number)
		case len(is.Title) > MaxTitleBytes || len(is.Body) > MaxBodyBytes:
			return fmt.Errorf("%w: issue #%d has a title or body that is too long", forge.ErrInvalid, is.Number)
		case len(is.Comments) > MaxCommentsPerItem:
			return fmt.Errorf("%w: issue #%d has more than %d comments", forge.ErrInvalid, is.Number, MaxCommentsPerItem)
		case len(is.Labels) > MaxLabels || len(is.Assignees) > MaxLabels:
			return fmt.Errorf("%w: issue #%d has too many labels or assignees", forge.ErrInvalid, is.Number)
		}
		seen[is.Number] = true
		is.State = strings.ToLower(is.State)
		if is.State != "open" && is.State != "closed" {
			return fmt.Errorf("%w: issue #%d: state %q is neither open nor closed", forge.ErrInvalid, is.Number, is.State)
		}
		for _, c := range is.Comments {
			if len(c.Body) > MaxBodyBytes {
				return fmt.Errorf("%w: a comment of issue #%d is too long", forge.ErrInvalid, is.Number)
			}
		}
		for _, t := range append([]string{is.CreatedAt, is.UpdatedAt, is.ClosedAt}, commentTimes(is.Comments)...) {
			if t == "" {
				continue
			}
			if _, err := time.Parse(time.RFC3339, t); err != nil {
				return fmt.Errorf("%w: issue #%d: %q is not an RFC 3339 time", forge.ErrInvalid, is.Number, t)
			}
		}
		is.Title, is.Body = cleanText(is.Title), strings.ToValidUTF8(is.Body, "�")
		if is.Labels == nil {
			is.Labels = []string{}
		}
		if is.Assignees == nil {
			is.Assignees = []string{}
		}
	}
	return nil
}

func commentTimes(cs []Comment) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.CreatedAt, c.UpdatedAt)
	}
	return out
}

func cleanText(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == utf8.RuneError {
			return ' '
		}
		return r
	}, s)
}

func millis(t string) int64 {
	if t == "" {
		return 0
	}
	p, err := time.Parse(time.RFC3339, t)
	if err != nil {
		return 0
	}
	return p.UnixMilli()
}

func iso(ms int64) string {
	if ms == 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339)
}

// Import stores a validated document for a repository. Each issue is replaced
// as a whole (its comments too), so importing the same export again changes
// nothing, and a corrected export fixes what it corrects. The whole document is
// one change.
func (s *Store) Import(ctx context.Context, repoID, by string, d Document) (Result, error) {
	var res Result
	if err := Validate(&d); err != nil {
		return res, err
	}
	now := s.now().UnixMilli()
	in := make([]istore.ImportedIssueWith, 0, len(d.Issues))
	for _, is := range d.Issues {
		labels, _ := json.Marshal(is.Labels)
		assignees, _ := json.Marshal(is.Assignees)
		x := istore.ImportedIssueWith{Issue: istore.ImportedIssueRow{Number: is.Number, Title: is.Title, State: is.State, Author: cleanText(is.Author), Body: is.Body,
			Labels: string(labels), Milestone: cleanText(is.Milestone), Assignees: string(assignees), URL: cleanText(is.URL), IsPull: is.IsPullRequest,
			CreatedAt: millis(is.CreatedAt), UpdatedAt: millis(is.UpdatedAt), ClosedAt: millis(is.ClosedAt), CommentCount: len(is.Comments),
			Source: cleanText(d.Source.Name), ImportedAt: now, ImportedBy: by}}
		for i, c := range is.Comments {
			x.Comments = append(x.Comments, istore.ImportedCommentRow{Number: is.Number, Position: i, SourceID: cleanText(c.ID), Author: cleanText(c.Author),
				Body: strings.ToValidUTF8(c.Body, "\uFFFD"), CreatedAt: millis(c.CreatedAt), UpdatedAt: millis(c.UpdatedAt)})
		}
		in = append(in, x)
	}
	r, err := s.rows.ImportIssues(s.scope(ctx), repoID, in)
	if errors.Is(err, istore.ErrNotFound) {
		return res, fmt.Errorf("%w: repository", forge.ErrNotFound)
	}
	return Result{Issues: r.Issues, Comments: r.Comments, Replaced: r.Replaced, Total: r.Total}, err
}

// Query narrows a list.
type Query struct {
	State   string // open, closed or "" for both
	Text    string // matched in titles, bodies and comments, ignoring case
	Page    int    // from 1
	PerPage int
}

// Page is one page of a list, with the totals the interface shows.
type Page struct {
	Items   []Issue `json:"items"`
	Total   int     `json:"total"`  // matching the query
	Open    int     `json:"open"`   // of the repository's imported issues, whatever the query
	Closed  int     `json:"closed"` // likewise
	Page    int     `json:"page"`
	PerPage int     `json:"per_page"`
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

const issueCols = `number, title, state, author, body, labels, milestone, assignees, url, is_pull, created_at, updated_at, closed_at, comment_count`

func issueOf(r istore.ImportedIssueRow) Issue {
	is := Issue{Number: r.Number, Title: r.Title, State: r.State, Author: r.Author, Body: r.Body, Milestone: r.Milestone, URL: r.URL, IsPullRequest: r.IsPull,
		CommentCount: r.CommentCount, CreatedAt: iso(r.CreatedAt), UpdatedAt: iso(r.UpdatedAt), ClosedAt: iso(r.ClosedAt)}
	_ = json.Unmarshal([]byte(r.Labels), &is.Labels)
	_ = json.Unmarshal([]byte(r.Assignees), &is.Assignees)
	if is.Labels == nil {
		is.Labels = []string{}
	}
	if is.Assignees == nil {
		is.Assignees = []string{}
	}
	return is
}

// List returns a page of a repository's imported issues, newest number first.
// A list leaves out each issue's text: the detail has it.
func (s *Store) List(ctx context.Context, repoID string, q Query) (Page, error) {
	if q.PerPage <= 0 {
		q.PerPage = DefaultPerPage
	}
	q.PerPage = min(q.PerPage, MaxPerPage)
	q.Page = max(q.Page, 1)
	pg := Page{Items: []Issue{}, Page: q.Page, PerPage: q.PerPage}
	sq := istore.ImportedQuery{Limit: q.PerPage, Offset: (q.Page - 1) * q.PerPage}
	switch q.State {
	case "open", "closed":
		sq.State = q.State
	case "", "all":
	default:
		return pg, fmt.Errorf("%w: state is open, closed or all", forge.ErrInvalid)
	}
	if t := strings.ToLower(strings.TrimSpace(q.Text)); t != "" {
		if len(t) > 200 {
			return pg, fmt.Errorf("%w: search text is longer than 200 characters", forge.ErrInvalid)
		}
		sq.Pattern = "%" + escapeLike(t) + "%"
	}
	got, err := s.rows.ImportedIssues(s.scope(ctx), repoID, sq)
	if err != nil {
		if errors.Is(err, istore.ErrNotFound) { // no Organization to ask in: nothing is listed
			return pg, nil
		}
		return pg, err
	}
	pg.Total, pg.Open, pg.Closed = got.Total, got.Open, got.Closed
	for _, r := range got.Items {
		is := issueOf(r)
		is.Body = "" // a list is short; the detail has the text
		pg.Items = append(pg.Items, is)
	}
	return pg, nil
}

// Get returns one imported issue with its comments in the order they had.
func (s *Store) Get(ctx context.Context, repoID string, number int) (Issue, error) {
	r, cs, err := s.rows.ImportedIssue(s.scope(ctx), repoID, number)
	if errors.Is(err, istore.ErrNotFound) {
		return Issue{}, ErrNotFound
	}
	if err != nil {
		return Issue{}, err
	}
	is := issueOf(r)
	is.Comments = []Comment{}
	for _, c := range cs {
		is.Comments = append(is.Comments, Comment{ID: c.SourceID, Author: c.Author, Body: c.Body, CreatedAt: iso(c.CreatedAt), UpdatedAt: iso(c.UpdatedAt)})
	}
	return is, nil
}
