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

// Store is the pull request tables. It holds no SQL: the statements are internal/store's, and every one is for the
// Organization the context of the call is for.
type Store struct {
	rows  *istore.Forge
	pulls *istore.Pulls
	scope func(ctx context.Context) istore.Scope
	now   func() time.Time
}

// DB is what a database must give the pull request store: the rows of the wall and the Organization of a context (the
// engine's Database does).
type DB interface {
	ForgeRows() *istore.Forge
	PullRows() *istore.Pulls
	ScopeOf(ctx context.Context) istore.Scope
}

// NewStore makes a store over a database.
func NewStore(db DB) *Store {
	return &Store{rows: db.ForgeRows(), pulls: db.PullRows(), scope: db.ScopeOf, now: time.Now}
}

// sc is the Organization the work of ctx is for.
func (s *Store) sc(ctx context.Context) istore.Scope { return s.scope(ctx) }

// nf says a pull request, comment, review or queue entry that is not the Organization's is the same as one that is not
// there: the store's not-found becomes this package's, with the same words.
func nf(err error) error {
	if errors.Is(err, istore.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMS(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.UnixMilli(v).UTC()
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// pulled is a row with what the merge judgment was made for.
type pulled struct {
	PullRequest
	checkedHead, checkedBase string
}

// fromRow turns what the store holds into a pull request.
func fromRow(r istore.PullRow) pulled {
	p := pulled{checkedHead: r.CheckedHead, checkedBase: r.CheckedBase}
	p.ID, p.RepoID, p.Number, p.Title, p.Body, p.Author, p.SourceRepo = r.ID, r.RepoID, r.Number, r.Title, r.Body, r.Author, r.SourceRepo
	p.SourceBranch, p.TargetBranch, p.State, p.Draft, p.AllowMaintainerEdits = r.SourceBranch, r.TargetBranch, State(r.State), r.Draft, r.AllowMaintainerEdits
	p.HeadSHA, p.BaseSHA, p.MergeBase = r.HeadSHA, r.BaseSHA, r.MergeBase
	p.Mergeability.Behind, p.Mergeability.Ahead, p.Mergeability.Reason = r.MergeBehind, r.MergeAhead, r.MergeReason
	p.MergeCommit, p.MergeMethod, p.MergedBy, p.Reverts, p.AutoMerge, p.AutoMergeBy = r.MergeCommit, r.MergeMethod, r.MergedBy, r.Reverts, r.AutoMerge, r.AutoMergeBy
	p.ClosedBy, p.RunApprovedHead = r.ClosedBy, r.RunApprovedHead
	_ = json.Unmarshal([]byte(r.Labels), &p.Labels)
	_ = json.Unmarshal([]byte(r.MergeFiles), &p.Mergeability.Files)
	if p.Labels == nil {
		p.Labels = []string{}
	}
	p.Mergeability.State = MergeState(r.MergeState)
	p.Mergeability.CheckedAt = fromMS(r.CheckedAt)
	p.CreatedAt, p.UpdatedAt, p.MergedAt, p.ClosedAt = fromMS(r.CreatedAt), fromMS(r.UpdatedAt), fromMS(r.MergedAt), fromMS(r.ClosedAt)
	// A judgment made for another head or base is not a judgment of this one.
	if p.State == Open && (p.checkedHead != p.HeadSHA || p.checkedBase != p.BaseSHA) && p.Mergeability.State != MergeUnknown {
		p.Mergeability.State = MergeChecking
	}
	p.Assignees, p.Reviewers, p.ReviewerGroups, p.LinkedRuns = []string{}, []string{}, []string{}, []string{}
	for _, x := range r.People {
		switch x.Kind {
		case "assignee":
			p.Assignees = append(p.Assignees, x.Name)
		case "reviewer_group":
			p.ReviewerGroups = append(p.ReviewerGroups, x.Name)
		default:
			p.Reviewers = append(p.Reviewers, x.Name)
		}
	}
	p.Revisions = r.Revisions
	if r.Runs != nil {
		p.LinkedRuns = r.Runs
	}
	return p
}

func fromRows(rows []istore.PullRow) []PullRequest {
	out := make([]PullRequest, 0, len(rows))
	for _, r := range rows {
		out = append(out, fromRow(r).PullRequest)
	}
	return out
}

// nextNumber hands out the next number of a repository, atomically; the numbers of one repository are its own, and the
// repository is the Organization's.
func (s *Store) nextNumber(ctx context.Context, repoID string) (int, error) {
	n, err := s.pulls.NextPullNumber(s.sc(ctx), repoID)
	return n, nf(err)
}

// Create records a pull request opened by author on a repository whose
// branches are at head and base. The first revision is recorded with it.
func (s *Store) Create(ctx context.Context, repoID, author string, n New, head, base, mergeBase string) (PullRequest, error) {
	if err := n.Validate(); err != nil {
		return PullRequest{}, err
	}
	labels, _ := json.Marshal(n.Labels)
	for _, who := range append(append([]string{}, n.Assignees...), n.Reviewers...) {
		if w := strings.TrimSpace(who); w == "" || len(w) > 128 {
			return PullRequest{}, invalid("%q is not a user name", w)
		}
	}
	trim := func(in []string) []string {
		var out []string
		for _, x := range in {
			out = append(out, strings.TrimSpace(x))
		}
		return out
	}
	_, num, err := s.pulls.CreatePull(s.sc(ctx), istore.PullNew{ID: ids.New("pul"), RepoID: repoID, Author: author, Title: n.Title, Body: n.Body, SourceRepo: n.SourceRepo,
		SourceBranch: n.SourceBranch, TargetBranch: n.TargetBranch, Number: n.Number, Draft: n.Draft, AllowMaintainerEdits: n.AllowMaintainerEdits,
		Labels: string(labels), HeadSHA: head, BaseSHA: base, MergeBase: mergeBase, Reverts: n.Reverts, Assignees: trim(n.Assignees), Reviewers: trim(n.Reviewers)}, ms(s.now()))
	if err != nil {
		return PullRequest{}, nf(err)
	}
	return s.Get(ctx, repoID, num)
}

// Get finds a pull request by its number.
func (s *Store) Get(ctx context.Context, repoID string, number int) (PullRequest, error) {
	r, err := s.pulls.PullByNumber(s.sc(ctx), repoID, number)
	if err != nil {
		return PullRequest{}, nf(err)
	}
	return fromRow(r).PullRequest, nil
}

// ByID finds a pull request by its ID.
func (s *Store) ByID(ctx context.Context, id string) (PullRequest, error) {
	r, err := s.pulls.PullByID(s.sc(ctx), id)
	if err != nil {
		return PullRequest{}, nf(err)
	}
	return fromRow(r).PullRequest, nil
}

// List returns a repository's pull requests, newest first, and how many match.
func (s *Store) List(ctx context.Context, repoID string, f Filter) ([]PullRequest, int, error) {
	state := f.State
	switch f.State {
	case "open", "merged", "closed":
	case "", "all":
		state = ""
	default:
		return nil, 0, invalid("state %q is not open, closed, merged or all", f.State)
	}
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, total, err := s.pulls.ListPulls(s.sc(ctx), repoID, istore.PullFilter{State: state, Author: f.Author, Assignee: f.Assignee, Reviewer: f.Reviewer,
		Label: f.Label, Source: f.Source, Target: f.Target, Query: f.Query, Limit: limit, Offset: max(f.Offset, 0)})
	if err != nil {
		return nil, 0, nf(err)
	}
	return fromRows(rows), total, nil
}

func (s *Store) open(ctx context.Context, repoID string, by istore.PullBy, value string) ([]PullRequest, error) {
	rows, err := s.pulls.OpenPulls(s.sc(ctx), repoID, by, value)
	return fromRows(rows), nf(err)
}

// OpenFromSource returns the open pull requests whose source is a branch.
func (s *Store) OpenFromSource(ctx context.Context, repoID, branch string) ([]PullRequest, error) {
	return s.open(ctx, repoID, istore.PullBySource, branch)
}

// OpenToTarget returns the open pull requests that go into a branch.
func (s *Store) OpenToTarget(ctx context.Context, repoID, branch string) ([]PullRequest, error) {
	return s.open(ctx, repoID, istore.PullByTarget, branch)
}

// OpenAt returns the open pull requests whose head is a commit.
func (s *Store) OpenAt(ctx context.Context, repoID, sha string) ([]PullRequest, error) {
	return s.open(ctx, repoID, istore.PullByHead, sha)
}

// Edit changes what a person may change on a pull request; nil stays.
type Edit struct {
	Title  *string
	Body   *string
	Draft  *bool
	Labels *[]string
	Target *string
}

// Apply writes an edit.
func (s *Store) Apply(ctx context.Context, id string, e Edit) error {
	var w istore.PullEdit
	if e.Title != nil {
		t := strings.TrimSpace(*e.Title)
		if t == "" || len(t) > maxTitle {
			return invalid("the title must be between 1 and %d characters", maxTitle)
		}
		w.Title = &t
	}
	if e.Body != nil {
		if len(*e.Body) > maxBody {
			return invalid("the description is more than %d KiB", maxBody/1024)
		}
		w.Body = e.Body
	}
	w.Draft = e.Draft
	if e.Labels != nil {
		l, err := cleanNames(*e.Labels, "label")
		if err != nil {
			return err
		}
		j, _ := json.Marshal(l)
		js := string(j)
		w.Labels = &js
	}
	w.Target = e.Target
	return nf(s.pulls.EditPull(s.sc(ctx), id, w, ms(s.now())))
}

// AddPerson adds an assignee or a requested reviewer (kind "assignee" or
// "reviewer"); adding one again changes nothing.
func (s *Store) AddPerson(ctx context.Context, pullID, kind, name, by string) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 128 {
		return invalid("%q is not a user name", name)
	}
	return nf(s.pulls.AddPullPerson(s.sc(ctx), pullID, kind, name, by, ms(s.now())))
}

// RemovePerson removes one.
func (s *Store) RemovePerson(ctx context.Context, pullID, kind, name string) error {
	return nf(s.pulls.RemovePullPerson(s.sc(ctx), pullID, kind, name))
}

// AddRevision records the head and base at an update.
func (s *Store) AddRevision(ctx context.Context, pullID, head, base string, forced bool, actor string) error {
	return nf(s.pulls.AddPullRevision(s.sc(ctx), pullID, head, base, forced, actor, ms(s.now())))
}

// Revisions lists a pull request's revisions, oldest first.
func (s *Store) Revisions(ctx context.Context, pullID string) ([]Revision, error) {
	rows, err := s.pulls.PullRevisions(s.sc(ctx), pullID)
	if err != nil {
		return nil, nf(err)
	}
	out := []Revision{}
	for _, r := range rows {
		out = append(out, Revision{Seq: r.Seq, HeadSHA: r.HeadSHA, BaseSHA: r.BaseSHA, Forced: r.Forced, Actor: r.Actor, CreatedAt: fromMS(r.CreatedAt)})
	}
	return out, nil
}

// MoveTips records the tips a pull request now has (after a push to either
// branch); the judgment of mergeability becomes stale by itself because it
// remembers what it was made for.
func (s *Store) MoveTips(ctx context.Context, id, head, base, mergeBase string) error {
	return nf(s.pulls.MovePullTips(s.sc(ctx), id, head, base, mergeBase, ms(s.now())))
}

// SetMergeability stores a judgment with the tips it was made for. It is
// kept only if the pull request is still at those tips.
func (s *Store) SetMergeability(ctx context.Context, id, head, base string, m Mergeability) error {
	files, _ := json.Marshal(m.Files)
	if m.Files == nil {
		files = []byte("[]")
	}
	return nf(s.pulls.SetPullJudgment(s.sc(ctx), id, head, base, istore.PullJudgment{State: string(m.State), Files: string(files), Reason: m.Reason, Behind: m.Behind, Ahead: m.Ahead}, ms(s.now())))
}

// SetState moves a pull request to closed or open again.
func (s *Store) SetState(ctx context.Context, id string, st State, by string) error {
	now := ms(s.now())
	switch st {
	case Closed:
		return nf(s.pulls.ClosePull(s.sc(ctx), id, by, now))
	case Open:
		return nf(s.pulls.ReopenPull(s.sc(ctx), id, now))
	}
	return invalid("a pull request is merged by merging it")
}

// SetMerged records that a pull request landed.
func (s *Store) SetMerged(ctx context.Context, id, commit, method, by string) error {
	landed, err := s.pulls.MergePull(s.sc(ctx), id, commit, method, by, ms(s.now()))
	if err != nil {
		return nf(err)
	}
	if !landed {
		return conflict("the pull request is not open")
	}
	return nil
}

// SetAutoMerge turns auto-merge on (with a method) or off ("").
func (s *Store) SetAutoMerge(ctx context.Context, id, method, by string) error {
	return nf(s.pulls.SetPullAutoMerge(s.sc(ctx), id, method, by, ms(s.now())))
}

// LinkRun records that a run belongs to a pull request. The run is an id of the run tables, which are not behind the
// wall yet (stage S2): it is only kept, and listed back to the same Organization.
func (s *Store) LinkRun(ctx context.Context, pullID, runID, head string) error {
	return nf(s.pulls.LinkPullRun(s.sc(ctx), pullID, runID, head, ms(s.now())))
}

// Candidate is a pull request waiting for its rules to pass.
type Candidate struct{ RepoID, ID string }

// AutoMergeCandidates lists the open pull requests of the Organization of ctx that asked for auto-merge.
func (s *Store) AutoMergeCandidates(ctx context.Context) ([]Candidate, error) {
	rows, err := s.pulls.AutoMergeCandidates(s.sc(ctx))
	if err != nil {
		return nil, nf(err)
	}
	var out []Candidate
	for _, r := range rows {
		out = append(out, Candidate{RepoID: r.RepoID, ID: r.ID})
	}
	return out, nil
}
