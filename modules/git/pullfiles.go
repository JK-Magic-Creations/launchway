package git

import (
	"context"
	"errors"
	"strconv"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/owners"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// What a pull request changed: its files, with who owns each, the patch of one file, and the difference between two revisions. Every
// answer is read from the repository's own storage at the commits the pull request holds, never at the branch names, so what is shown
// is what a merge would take.

// PullFileBody is a changed file of a pull request, with the owners of its path.
type PullFileBody struct {
	gitview.FileChange
	Owners []string `json:"owners"`
	// Change is the id of this change to the file, for a mark that it was viewed, and Viewed what the file is to the person who asks.
	Change string `json:"change,omitempty"`
	Viewed string `json:"viewed"`
}

// OwnersProblemBody is one thing wrong with the owners file.
type OwnersProblemBody struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

// PullOwnersBody says who owns what a pull request changed, and whether that can be trusted: Complete is false when the list of files
// was cut at its bound, the owners file could not be read or matching it would be too much work, and an owner's approval is then never judged
// met (GIT-23, GIT-25).
type PullOwnersBody struct {
	File     string              `json:"file"`
	Present  bool                `json:"present"`
	Complete bool                `json:"complete"`
	Reason   string              `json:"reason,omitempty"`
	Problems []OwnersProblemBody `json:"problems"`
	All      []string            `json:"all"`
}

// PullChangesBody is what a pull request changes: the commits of its head that its base lacks and the files, as the comparison of the
// base and the head gives them.
type PullChangesBody struct {
	Base          string                `json:"base"`
	Head          string                `json:"head"`
	MergeBase     string                `json:"merge_base,omitempty"`
	Ahead         int                   `json:"ahead"`
	Behind        int                   `json:"behind"`
	CountsBounded bool                  `json:"counts_bounded"`
	Commits       []gitview.CommitEntry `json:"commits"`
	CommitsCut    bool                  `json:"commits_truncated"`
	Files         []PullFileBody        `json:"files"`
	FilesCut      bool                  `json:"files_truncated"`
	Additions     int                   `json:"additions"`
	Deletions     int                   `json:"deletions"`
	Owners        PullOwnersBody        `json:"owners"`
}

// pullOwners is who owns the files a pull request changed, read from the owners file at the pull request's base commit, never at its
// own branch. Complete is false when the answer cannot be relied on: the list of files was cut at its bound (a file past it has an owner
// nobody looked for), the owners file could not be read, or its patterns were too much work to match. Whatever decides on owner approval refuses to pass an incomplete answer.
type pullOwners struct {
	View     owners.View
	Complete bool
	Reason   string
}

// ownersOf reads the owners file at the base commit and resolves the changed files against it. A file that is not there is a repository
// with no owners; a file that cannot be read (the commit or the repository is not there, the storage is busy, or the file is too large, not text or not a plain file) is an
// answer that is not complete, and so are a list of files that was cut and a file whose patterns are too much work for the files changed. The
// only error is the end of the context.
func ownersOf(ctx context.Context, b Browser, c gitview.Caller, base string, files []gitview.FileChange, cut bool) (pullOwners, error) {
	paths := make([][2]string, 0, len(files))
	for _, f := range files {
		paths = append(paths, [2]string{f.Path, f.OldPath})
	}
	changed := owners.ChangedPaths(paths)
	text, found, reason := readOwnersFile(ctx, b, c, base)
	out := pullOwners{Complete: reason == "", Reason: reason}
	view, err := owners.Resolve(ctx, text, found, changed)
	if err != nil {
		return pullOwners{}, err
	}
	out.View = view
	if view.TooMuchWork {
		out.Complete, out.Reason = false, "the owners file has too many patterns to match against this many changed files, so who owns them is not known"
	}
	if len(out.View.Problems) > 0 && out.Complete {
		// A line that is not valid owns nothing, which would read as "no owner is needed": whoever decides must not take it as that.
		out.Complete, out.Reason = false, "the owners file has lines that are not valid, so who owns what is not known"
	}
	if cut {
		out.Complete, out.Reason = false, "the pull request changes more files than can be listed, so who owns them all is not known"
	}
	return out, nil
}

// readOwnersFile is the text of the owners file at a commit, whether it was there, and, when it could not be read, why.
func readOwnersFile(ctx context.Context, b Browser, c gitview.Caller, commit string) (text string, found bool, reason string) {
	blob, err := b.Blob(ctx, c, commit, owners.File)
	switch {
	case errors.Is(err, gitview.ErrNoPath):
		return "", false, ""
	case err != nil:
		return "", false, "the owners file could not be read"
	case blob.Kind != "file" || blob.Binary || blob.Truncated || blob.Encoding != "utf8":
		return "", false, "the owners file is not a plain text file it can be read from"
	}
	return blob.Content, true, ""
}

func (o pullOwners) body() PullOwnersBody {
	out := PullOwnersBody{File: owners.File, Present: o.View.Present, Complete: o.Complete, Reason: o.Reason, Problems: []OwnersProblemBody{}, All: o.View.All}
	if out.All == nil {
		out.All = []string{}
	}
	for _, p := range o.View.Problems {
		out.Problems = append(out.Problems, OwnersProblemBody{Line: p.Line, Message: p.Message})
	}
	return out
}

// ofPath says who owns one path of the change, as it was resolved.
func (o pullOwners) ofPath(path string) []string {
	if got := o.View.OfPath[path]; got != nil {
		return got
	}
	return []string{}
}

func pullFilesOf(files []gitview.FileChange, o pullOwners) []PullFileBody {
	out := make([]PullFileBody, 0, len(files))
	for _, f := range files {
		out = append(out, PullFileBody{FileChange: f, Owners: o.ofPath(f.Path), Change: f.ChangeID})
	}
	return out
}

// pullReader is the repository of the route, a Browser to read it with, and the pull request of the route (not locked).
func (h *Hosting) pullReader(ctx context.Context, call *api.OrgCall) (Browser, gitview.Caller, gitdb.GitPullRequest, error) {
	b, c, repo, err := h.target(ctx, call)
	if err != nil {
		return nil, gitview.Caller{}, gitdb.GitPullRequest{}, err
	}
	number, err := pullNumber(call)
	if err != nil {
		return nil, gitview.Caller{}, gitdb.GitPullRequest{}, err
	}
	row, err := gitdb.New(call.Unit.Tx()).GetPullRequest(ctx, gitdb.GetPullRequestParams{OrgID: call.Unit.Organization(), RepositoryID: repo.ID, Number: number})
	if tenancy.IsNoRows(err) {
		return nil, gitview.Caller{}, row, pullProblem(pulls.ErrNotFound)
	}
	return b, c, row, err
}

// pullReadProblem is the answer when the commits of a pull request cannot be read: when they are not there, its source branch was deleted
// (or rewritten) and nothing else holds them, and the answer says so, with the branch, in place of a bare "not found".
func pullReadProblem(err error, row gitdb.GitPullRequest) error {
	if errors.Is(err, gitview.ErrNotFound) {
		return api.NewError("not_found", "The changes of this pull request can no longer be read: its source branch "+row.SourceBranch+
			" was deleted or rewritten, and no other branch holds its commits. The pull request is still here to read, and to close.")
	}
	return browseProblem(err)
}

func (h *Hosting) pullFiles(ctx context.Context, call *api.OrgCall, _ api.None) (PullChangesBody, error) {
	b, c, row, err := h.pullReader(ctx, call)
	if err != nil {
		return PullChangesBody{}, err
	}
	cmp, err := b.Compare(ctx, c, gitview.CompareQuery{Base: row.Base, Head: row.Head})
	if err != nil {
		return PullChangesBody{}, pullReadProblem(err, row)
	}
	o, err := ownersOf(ctx, b, c, row.Base, cmp.Files, cmp.FilesCut)
	if err != nil {
		return PullChangesBody{}, err
	}
	files := pullFilesOf(cmp.Files, o)
	if err = viewedOf(ctx, call.Unit, row.ID, files); err != nil {
		return PullChangesBody{}, err
	}
	return PullChangesBody{
		Base: cmp.Base, Head: cmp.Head, MergeBase: cmp.MergeBase, Ahead: cmp.Ahead, Behind: cmp.Behind, CountsBounded: cmp.CountsBounded,
		Commits: entriesOf(cmp.Commits), CommitsCut: cmp.CommitsCut, Files: files, FilesCut: cmp.FilesCut,
		Additions: cmp.Additions, Deletions: cmp.Deletions, Owners: o.body(),
	}, nil
}

func (h *Hosting) pullDiff(ctx context.Context, call *api.OrgCall, _ api.None) (gitview.Patch, error) {
	b, c, row, err := h.pullReader(ctx, call)
	if err != nil {
		return gitview.Patch{}, err
	}
	path, _ := call.Query("path")
	if path == "" {
		return gitview.Patch{}, api.NewError("unprocessable", "Name the file whose patch is wanted.")
	}
	cmp, err := b.Compare(ctx, c, gitview.CompareQuery{Base: row.Base, Head: row.Head, Path: path})
	if err != nil {
		return gitview.Patch{}, pullReadProblem(err, row)
	}
	if cmp.Patch == nil {
		return gitview.Patch{}, api.NewError("not_found", "That file did not change in the pull request.")
	}
	return *cmp.Patch, nil
}

// revisionHead is the head of one revision of a pull request, read by its number and not out of the whole list.
func revisionHead(ctx context.Context, call *api.OrgCall, pull uuid.UUID, seq int32) (string, error) {
	r, err := gitdb.New(call.Unit.Tx()).GetPullRevision(ctx, gitdb.GetPullRevisionParams{OrgID: call.Unit.Organization(), PullRequestID: pull, Seq: seq})
	if tenancy.IsNoRows(err) {
		return "", api.NewError("not_found", "There is no such revision of the pull request.")
	}
	return r.Head, err
}

func (h *Hosting) comparePullRevisions(ctx context.Context, call *api.OrgCall, _ api.None) (gitview.Compare, error) {
	b, c, row, err := h.pullReader(ctx, call)
	if err != nil {
		return gitview.Compare{}, err
	}
	to, from := row.RevisionCount, row.RevisionCount-1
	toText, _ := call.Query("to")
	fromText, _ := call.Query("from")
	if toText == "" && fromText == "" && row.RevisionCount < 2 {
		return gitview.Compare{}, api.NewError("unprocessable", "This pull request has one revision, so there is nothing to compare it with yet.")
	}
	if v, ok := call.Query("to"); ok && v != "" {
		if to, err = revisionNumber(v); err != nil {
			return gitview.Compare{}, err
		}
		from = to - 1
	}
	if v, ok := call.Query("from"); ok && v != "" {
		if from, err = revisionNumber(v); err != nil {
			return gitview.Compare{}, err
		}
	}
	if from < 1 {
		return gitview.Compare{}, api.NewError("unprocessable", "Revision 1 has no revision before it: name the revision to compare it from.")
	}
	older, err := revisionHead(ctx, call, row.ID, from)
	if err != nil {
		return gitview.Compare{}, err
	}
	newer, err := revisionHead(ctx, call, row.ID, to)
	if err != nil {
		return gitview.Compare{}, err
	}
	path, _ := call.Query("path")
	got, err := b.Compare(ctx, c, gitview.CompareQuery{Base: older, Head: newer, Path: path})
	if err != nil {
		return gitview.Compare{}, browseProblem(err)
	}
	got.Commits, got.Files = orEmpty(got.Commits), orEmpty(got.Files)
	return got, nil
}

func revisionNumber(v string) (int32, error) {
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil || n < 1 {
		return 0, api.NewError("unprocessable", "A revision is named by its number, from 1.")
	}
	return int32(n), nil
}
