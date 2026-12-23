package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// Where the lines of a comment are after a push. A job reads what changed in the file since the commit the thread was last found in, with no
// transaction open, and one short unit writes the new place. A push that only added to the history says it by its patch. After a push that
// rewrote it the old commit may be out of reach, so the lines kept with the thread are looked for in the new file, and are found only when
// they are there once. A comment is called outdated before it is shown at a line it is not about.

// KindPullPlace is the job that looks for the lines of the threads of a pull request.
const KindPullPlace = "git.pull_place"

const (
	// placePage is how many threads one run looks for, and placeBytes how many bytes of paths, for a job's payload has a bound.
	placePage  = 50
	placeBytes = 32 * 1024
)

type placeTask struct {
	Repository  string      `json:"repository"`
	PullRequest string      `json:"pull_request"`
	Number      int32       `json:"number"`
	Head        string      `json:"head"`
	MergeBase   string      `json:"merge_base"`
	Threads     []placeItem `json:"threads"`
}

type placeItem struct {
	ID    string `json:"id"`
	Path  string `json:"path"`
	Side  string `json:"side"`
	Seen  string `json:"seen"`
	Start int32  `json:"start"`
	Line  int32  `json:"line"`
}

// placed is what a run found of a thread: its place, that it is gone, or the file to look for its lines in.
type placed struct {
	item   placeItem
	in     string
	at     pulls.Anchor
	gone   bool
	search *string
}

// enqueuePlace queues the look for the threads of a pull request that were last found in another commit than it is at. The unit that calls it
// may hold the pull lock: it has warmed the keys.
func (h *Hosting) enqueuePlace(ctx context.Context, u *work.Unit, pull uuid.UUID) error {
	if h.jobs == nil {
		return nil
	}
	q, org := gitdb.New(u.Tx()), u.Organization()
	row, err := q.GetPullRequestByID(ctx, gitdb.GetPullRequestByIDParams{OrgID: org, ID: pull})
	if tenancy.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := q.PullThreadsToPlace(ctx, gitdb.PullThreadsToPlaceParams{OrgID: org, PullRequestID: pull, Head: row.Head, MergeBase: row.MergeBase, PageSize: placePage})
	if err != nil || len(rows) == 0 {
		return err
	}
	t := placeTask{Repository: row.RepositoryID.String(), PullRequest: pull.String(), Number: row.Number, Head: row.Head, MergeBase: row.MergeBase}
	size := 0
	for _, r := range rows {
		if size += len(r.Path); size > placeBytes && len(t.Threads) > 0 {
			break
		}
		t.Threads = append(t.Threads, placeItem{ID: r.ID.String(), Path: r.Path, Side: r.Side, Seen: r.SeenCommit, Start: r.SeenStartLine, Line: r.SeenLine})
	}
	_, err = h.jobs.EnqueueFor(ctx, u, KindPullPlace, t, jobs.DedupKey(fmt.Sprintf("pull-place/%s/%s/%s/%s", pull, short(row.Head), short(row.MergeBase), t.Threads[0].ID)))
	return err
}

func (h *Hosting) placeThreads(ctx context.Context, ref work.Ref, raw []byte) (jobs.Record, error) {
	return h.placeThreadsFor(ctx, ref.Organization(), raw)
}

func (h *Hosting) placeThreadsFor(ctx context.Context, org uuid.UUID, raw []byte) (jobs.Record, error) {
	var t placeTask
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("git: the payload of a look for comments: %w", err)
	}
	repository, err := parseRepository(t.Repository)
	if err != nil {
		return nil, err
	}
	p := h.pullComparer(org, repository)
	if p.b == nil {
		return nil, gitview.ErrNotReady
	}
	found := make([]placed, 0, len(t.Threads))
	for _, item := range t.Threads {
		got, perr := p.place(ctx, item, t)
		if perr != nil {
			return nil, perr // the storage did not answer: the queue tries again, and the threads say that their place is pending
		}
		found = append(found, got)
	}
	return func(ctx context.Context, u *work.Unit) error { return h.writePlaces(ctx, u, t, found) }, nil
}

// transient says a read failed for a cause that is not the file's, so that it is worth trying again. A Git that was killed is a failed command and
// a role that is not ready: that is asked first.
func transient(err error) bool {
	if errors.Is(err, gitview.ErrNotReady) {
		return true
	}
	for _, own := range []error{gitview.ErrNotFound, gitview.ErrNoPath, gitview.ErrTooLarge, gitview.ErrTooSlow, gitview.ErrCommandFailed, gitview.ErrInvalid} {
		if errors.Is(err, own) {
			return false
		}
	}
	return true
}

// place looks for the lines of one thread in the commit its side is at now.
func (p pullComparer) place(ctx context.Context, it placeItem, t placeTask) (placed, error) {
	out := placed{item: it, in: t.Head, at: pulls.Anchor{Path: it.Path, Side: pulls.Side(it.Side), StartLine: int(it.Start), Line: int(it.Line)}}
	if it.Side == string(pulls.SideOld) {
		out.in = t.MergeBase
	}
	got, err := p.b.Compare(ctx, p.c, gitview.CompareQuery{Base: it.Seen, Head: out.in, Path: it.Path})
	if err != nil && transient(err) {
		return out, err
	}
	// The patch is of the file from the commit the two have in common, which is the one the thread was seen in only when nothing was rewritten.
	if err == nil && got.MergeBase == it.Seen && (got.Patch == nil || !got.Patch.Binary && !got.Patch.Truncated) && !out.at.WholeFile() {
		if got.Patch != nil {
			var still bool
			out.at, still = out.at.Moved(got.Patch.Text)
			out.gone = !still
		}
		return out, nil
	}
	return p.look(ctx, out)
}

// look reads the file a thread is on in the commit it is placed in, for the search of its lines: the thread's file is gone when it is not there
// or is no text any more.
func (p pullComparer) look(ctx context.Context, out placed) (placed, error) {
	blob, err := p.b.Blob(ctx, p.c, out.in, out.item.Path)
	switch {
	case err != nil && transient(err):
		return out, err
	case err != nil:
		out.gone = true
	case out.at.WholeFile():
	case blob.Kind != "file" || blob.Binary || blob.Truncated || blob.Encoding != "utf8":
		out.gone = true
	default:
		out.search = &blob.Content
	}
	return out, nil
}

// writePlaces writes what a run found, in the order of the threads' ids, and queues the next run when more are left. A thread another run
// placed meanwhile is left as that run said.
func (h *Hosting) writePlaces(ctx context.Context, u *work.Unit, t placeTask, found []placed) error {
	q, org := gitdb.New(u.Tx()), u.Organization()
	pull := parseOrNil(t.PullRequest)
	if err := h.lookUp(ctx, u, pull, found); err != nil {
		return err
	}
	if err := h.warmKeys(ctx, u); err != nil {
		return err
	}
	slices.SortFunc(found, func(a, b placed) int { return slices.Compare([]byte(a.item.ID), []byte(b.item.ID)) })
	n, outdated := int64(0), int64(0)
	for _, f := range found {
		done, err := q.PlacePullThread(ctx, gitdb.PlacePullThreadParams{OrgID: org, ID: parseOrNil(f.item.ID), Was: f.item.Seen, SeenCommit: f.in,
			SeenStartLine: int32Of(f.at.StartLine), SeenLine: int32Of(f.at.Line), IsOutdated: f.gone})
		if err != nil {
			return err
		}
		if n += done; f.gone {
			outdated += done
		}
	}
	if n == 0 {
		return nil
	}
	if err := u.Record(ctx, entry.Entry{Kind: KindPullThreadsPlaced, Target: pullTarget(pull), Facts: map[string]any{
		"number": int64(t.Number), "threads": n, "outdated": outdated}}); err != nil {
		return err
	}
	return h.enqueuePlace(ctx, u, pull)
}

// lookUp looks for the lines kept with each thread whose push rewrote history in the file as it is now. The keys are asked for with no lock held.
func (h *Hosting) lookUp(ctx context.Context, u *work.Unit, pull uuid.UUID, found []placed) error {
	for i := range found {
		f := &found[i]
		if f.search == nil {
			continue
		}
		t, err := gitdb.New(u.Tx()).GetPullThread(ctx, gitdb.GetPullThreadParams{OrgID: u.Organization(), PullRequestID: pull, ID: parseOrNil(f.item.ID)})
		if tenancy.IsNoRows(err) {
			f.gone = true
			continue
		}
		if err != nil {
			return err
		}
		lines, err := h.openIn(ctx, u, pullThreadTable, pullThreadLinesColumn, t.ID, t.LinesSealed)
		if err != nil {
			return err
		}
		at, ok := f.at.FoundIn(*f.search, lines)
		f.at, f.gone = at, !ok
	}
	return nil
}
