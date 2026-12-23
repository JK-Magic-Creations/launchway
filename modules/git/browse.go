package git

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// Browser is the part of the Git server that reads a repository: the refs, the log, a commit, a directory, a file, the difference of two
// refs and the blame of a file, and that makes a commit of files (Writer). It is the Git role's server, which the module is given once the Git transport has made it (see
// DiskLink.SetBrowser). Each read runs Git under bounds of time, output and concurrency.
type Browser interface {
	Refs(ctx context.Context, c gitview.Caller, q gitview.RefQuery) (gitview.RefPage, error)
	// Names are every branch and tag, by full name, each with the commit it ends at.
	Names(ctx context.Context, c gitview.Caller) ([]gitview.RefAt, error)
	Commits(ctx context.Context, c gitview.Caller, q gitview.CommitQuery) (gitview.CommitPage, error)
	Commit(ctx context.Context, c gitview.Caller, rev, path string) (gitview.Commit, error)
	Raw(ctx context.Context, c gitview.Caller, rev, path string) ([]byte, error)
	// Archive gives the files of a ref as one archive, and its length.
	Archive(ctx context.Context, c gitview.Caller, q gitview.ArchiveQuery) (io.ReadCloser, int64, error)
	Tree(ctx context.Context, c gitview.Caller, q gitview.TreeQuery) (gitview.Tree, error)
	Blob(ctx context.Context, c gitview.Caller, rev, path string) (gitview.Blob, error)
	Compare(ctx context.Context, c gitview.Caller, q gitview.CompareQuery) (gitview.Compare, error)
	Blame(ctx context.Context, c gitview.Caller, q gitview.BlameQuery) (gitview.Blame, error)
	Writer
}

// browserHolder is where a DiskLink keeps its Browser.
type browserHolder struct{ b atomic.Pointer[Browser] }

// SetBrowser gives the link its Browser, once.
func (l *DiskLink) SetBrowser(b Browser) error {
	if b == nil || !l.browse.b.CompareAndSwap(nil, &b) {
		return ErrDiskSet
	}
	return nil
}

// Browser is the Browser the link was given, once it was: what a server with the disk answers its cell peers with.
func (l *DiskLink) Browser() (Browser, bool) {
	b := l.browse.b.Load()
	if b == nil {
		return nil, false
	}
	return *b, true
}

// browser is the Browser of the module's disk, or an error that says there is none yet.
func (h *Hosting) browser() (Browser, error) {
	if h.browse != nil {
		return h.browse, nil
	}
	link, ok := h.disk.(*DiskLink)
	if !ok || link == nil {
		return nil, gitview.ErrNotReady
	}
	b := link.browse.b.Load()
	if b == nil {
		return nil, gitview.ErrNotReady
	}
	return *b, nil
}

// Covered counts the branches and tags of a repository for which covers answers true, for the server's wiring: another part asks what a
// pattern it was given comes to. source gives the Git of this server, or of the one that has the repositories. The Organization is the
// caller, for the share of the reads it may take.
func Covered(ctx context.Context, source func() (Browser, bool), org, repo uuid.UUID, covers func(ref string) bool, limit int) (gitview.CoveredRefs, error) {
	b, ok := source()
	if !ok {
		return gitview.CoveredRefs{}, gitview.ErrNotReady
	}
	names, err := b.Names(ctx, gitview.Caller{Key: org.String(), Organization: org, Repository: repo})
	if err != nil {
		return gitview.CoveredRefs{}, err
	}
	return gitview.Cover(names, covers, limit), nil
}

// browseProblem turns the errors of a read into the API's. Why Git did not answer is kept for the log: it may have been killed since a disk is failing.
func browseProblem(err error) error {
	var r *gitview.Refusal
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gitview.ErrNoRepository):
		// The caller found the live record and may read it, so the repository is one the platform keeps: the disk does not have it
		// (yet). It is never answered as not found, which would send the caller to check the name and the permission.
		return api.NewError("unavailable", "The repository is not on the Git server: it is being made, or its making failed. Try again in a moment.").WithRetryAfter(5)
	case errors.As(err, &r) && errors.Is(err, gitview.ErrNotFound):
		return api.NewError("not_found", r.Detail+".")
	case errors.Is(err, gitview.ErrNotFound):
		return api.NewError("not_found", "There is no such repository, ref or path.")
	case errors.As(err, &r):
		return api.NewError("unprocessable", r.Detail+".")
	case errors.Is(err, gitview.ErrTooLarge):
		return api.NewError("unprocessable", "The answer is larger than a read may give: ask for less, or for a narrower path.")
	case errors.Is(err, gitview.ErrBusy):
		return api.NewError("unavailable", "The server is busy with other reads. Try again in a moment.").WithRetryAfter(5)
	case errors.Is(err, gitview.ErrUnreachable):
		return api.NewError("unavailable", "The Git server cannot be reached. Try again in a moment.").WithCause(err).WithRetryAfter(5)
	case errors.Is(err, gitview.ErrNotReady):
		return api.NewError("unavailable", "The Git storage is not ready. Try again in a moment.").WithCause(err).WithRetryAfter(30)
	}
	return err
}

// target is the repository of the route and the caller: a live repository of the Organization of the route, by its name or an old name
// (a read follows a rename), on the platform's own Git server. A repository of another Organization is not found, as it is not by the
// transport.
func (h *Hosting) target(ctx context.Context, call *api.OrgCall) (Browser, gitview.Caller, Repository, error) {
	r, _, err := h.Find(ctx, call.Unit, call.Path("repository"))
	if err != nil {
		return nil, gitview.Caller{}, Repository{}, problem(err)
	}
	if !call.Principal.Reaches(r.ID) {
		// A credential limited to other repositories is told what anyone is told of a repository that is not there.
		return nil, gitview.Caller{}, Repository{}, problem(ErrNotFound)
	}
	b, err := h.browser()
	if err != nil {
		return nil, gitview.Caller{}, Repository{}, browseProblem(err)
	}
	c := gitview.Caller{Key: call.Principal.ID.String(), Organization: call.Unit.Organization(), Repository: r.ID}
	return b, c, r, nil
}

// RefPageBody is a page of refs.
type RefPageBody struct {
	Items      []gitview.Ref `json:"items"`
	NextCursor *string       `json:"next_cursor,omitempty"`
}

// CommitPageBody is a page of a log.
type CommitPageBody struct {
	Items      []gitview.CommitEntry `json:"items"`
	NextCursor *string               `json:"next_cursor,omitempty"`
}

func (h *Hosting) listRefs(ctx context.Context, call *api.OrgCall, _ api.None) (RefPageBody, error) {
	b, c, r, err := h.target(ctx, call)
	if err != nil {
		return RefPageBody{}, err
	}
	page, err := call.Page()
	if err != nil {
		return RefPageBody{}, err
	}
	kind := queryOr(call, "kind", "branch")
	contains, _ := call.Query("q")
	base, _ := call.Query("base")
	after := ""
	if len(page.After) > 0 {
		after = page.After[0]
	}
	got, err := b.Refs(ctx, c, gitview.RefQuery{Kind: kind, Contains: contains, After: after, Limit: page.Limit, Base: base, Default: r.DefaultBranch})
	if err != nil {
		return RefPageBody{}, browseProblem(err)
	}
	out := RefPageBody{Items: orEmpty(got.Items)}
	if got.More && len(got.Items) > 0 {
		if out.NextCursor, err = page.Next([]string{got.Items[len(got.Items)-1].Name}); err != nil {
			return RefPageBody{}, err
		}
	}
	return out, nil
}

func (h *Hosting) listCommits(ctx context.Context, call *api.OrgCall, _ api.None) (CommitPageBody, error) {
	b, c, r, err := h.target(ctx, call)
	if err != nil {
		return CommitPageBody{}, err
	}
	page, err := call.Page()
	if err != nil {
		return CommitPageBody{}, err
	}
	rev := queryOr(call, "ref", defaultRev(r))
	path, _ := call.Query("path")
	skip := 0
	if len(page.After) == 2 {
		rev = page.After[0]
		if skip, err = strconv.Atoi(page.After[1]); err != nil || skip < 0 {
			return CommitPageBody{}, api.ErrCursor
		}
	}
	got, err := b.Commits(ctx, c, gitview.CommitQuery{Rev: rev, Path: path, Skip: skip, Limit: page.Limit})
	if err != nil {
		return CommitPageBody{}, browseProblem(missingRef(ctx, b, c, r, err))
	}
	out := CommitPageBody{Items: entriesOf(got.Items)}
	if got.More {
		if out.NextCursor, err = page.Next([]string{got.Tip, strconv.Itoa(skip + len(got.Items))}); err != nil {
			return CommitPageBody{}, err
		}
	}
	return out, nil
}

func (h *Hosting) getCommit(ctx context.Context, call *api.OrgCall, _ api.None) (gitview.Commit, error) {
	b, c, _, err := h.target(ctx, call)
	if err != nil {
		return gitview.Commit{}, err
	}
	path, _ := call.Query("path")
	out, err := b.Commit(ctx, c, call.Path("commit"), path)
	out.Parents, out.Files = orEmpty(out.Parents), orEmpty(out.Files)
	return out, browseProblem(err)
}

func (h *Hosting) listTree(ctx context.Context, call *api.OrgCall, _ api.None) (gitview.Tree, error) {
	b, c, r, err := h.target(ctx, call)
	if err != nil {
		return gitview.Tree{}, err
	}
	q := gitview.TreeQuery{Rev: queryOr(call, "ref", defaultRev(r)), WithLast: queryOr(call, "last_commits", "false") == "true"}
	q.Path, _ = call.Query("path")
	out, err := b.Tree(ctx, c, q)
	out.Entries = orEmpty(out.Entries)
	return out, browseProblem(missingRef(ctx, b, c, r, err))
}

func (h *Hosting) getBlob(ctx context.Context, call *api.OrgCall, _ api.None) (gitview.Blob, error) {
	b, c, r, err := h.target(ctx, call)
	if err != nil {
		return gitview.Blob{}, err
	}
	path, _ := call.Query("path")
	out, err := b.Blob(ctx, c, queryOr(call, "ref", defaultRev(r)), path)
	return out, browseProblem(missingRef(ctx, b, c, r, err))
}

// getRaw gives a file's bytes as a download: an attachment of the type that is never shown, so that what a repository holds is never
// run as a page of this installation.
func (h *Hosting) getRaw(ctx context.Context, call *api.OrgCall, _ api.None) (api.File, error) {
	b, c, r, err := h.target(ctx, call)
	if err != nil {
		return api.File{}, err
	}
	rev := queryOr(call, "ref", r.DefaultBranch)
	path, _ := call.Query("path")
	return api.File{Open: func(ctx context.Context, _ api.ByteRange) (io.ReadCloser, api.FileInfo, error) {
		data, err := b.Raw(ctx, c, rev, path)
		if err != nil {
			return nil, api.FileInfo{}, browseProblem(missingRef(ctx, b, c, r, err))
		}
		size := int64(len(data))
		info := api.FileInfo{Media: "application/octet-stream", Name: downloadName(path), Total: size, Length: size}
		return io.NopCloser(bytes.NewReader(data)), info, nil
	}}, nil
}

// archiveSendTime is the longest an archive takes to be made and sent: what a call to the Git server may take.
const archiveSendTime = 5 * time.Minute

// getArchive gives the files of a ref as one zip or tar.gz, saved under the repository's and the ref's names.
func (h *Hosting) getArchive(ctx context.Context, call *api.OrgCall, _ api.None) (api.File, error) {
	b, c, r, err := h.target(ctx, call)
	if err != nil {
		return api.File{}, err
	}
	rev := queryOr(call, "ref", r.DefaultBranch)
	q := gitview.ArchiveQuery{Rev: rev, Format: queryOr(call, "format", "zip"), Folder: downloadName(r.Name + "-" + strings.ReplaceAll(rev, "/", "-"))}
	return api.File{Open: func(ctx context.Context, _ api.ByteRange) (io.ReadCloser, api.FileInfo, error) {
		rc, size, err := b.Archive(ctx, c, q)
		if err != nil {
			return nil, api.FileInfo{}, browseProblem(err)
		}
		info := api.FileInfo{Media: "application/octet-stream", Name: downloadName(q.Folder + "." + q.Format), Total: size, Length: size}
		return rc, info, nil
	}}, nil
}

// downloadName is the name a file of a repository is saved as: its own, from its first letter or digit on, with every character a
// header's file name may not hold made an underscore, so that no name a repository holds reaches the header as it is.
func downloadName(path string) string {
	name := []byte(path[strings.LastIndexByte(path, '/')+1:])
	name = name[max(0, len(name)-128):]
	for len(name) > 0 && !plainByte(name[0]) {
		name = name[1:]
	}
	for i, b := range name {
		if !plainByte(b) && b != '.' && b != '-' && b != '_' {
			name[i] = '_'
		}
	}
	if len(name) == 0 {
		return "file"
	}
	return string(name)
}

func plainByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

func (h *Hosting) compare(ctx context.Context, call *api.OrgCall, _ api.None) (gitview.Compare, error) {
	b, c, r, err := h.target(ctx, call)
	if err != nil {
		return gitview.Compare{}, err
	}
	q := gitview.CompareQuery{Base: queryOr(call, "base", defaultRev(r))}
	q.Head, _ = call.Query("head")
	q.Path, _ = call.Query("path")
	out, err := b.Compare(ctx, c, q)
	out.Commits, out.Files = entriesOf(out.Commits), orEmpty(out.Files)
	return out, browseProblem(missingRef(ctx, b, c, r, err))
}

func (h *Hosting) blame(ctx context.Context, call *api.OrgCall, _ api.None) (gitview.Blame, error) {
	b, c, r, err := h.target(ctx, call)
	if err != nil {
		return gitview.Blame{}, err
	}
	q := gitview.BlameQuery{Rev: queryOr(call, "ref", defaultRev(r))}
	q.Path, _ = call.Query("path")
	q.From, _ = call.QueryInt("from")
	q.To, _ = call.QueryInt("to")
	out, err := b.Blame(ctx, c, q)
	out.Lines, out.Commits = orEmpty(out.Lines), orEmpty(out.Commits)
	return out, browseProblem(missingRef(ctx, b, c, r, err))
}

// defaultRev is the default branch as the full name of its ref: a branch may be named "@", or as a commit id is, and the short name would be
// read as that.
func defaultRev(r Repository) string { return branchRefPrefix + r.DefaultBranch }

// queryOr is a query parameter, or the value given when it is not there or empty.
func queryOr(call *api.OrgCall, name, def string) string {
	if v, ok := call.Query(name); ok && strings.TrimSpace(v) != "" {
		return v
	}
	return def
}

// orEmpty is the slice, or an empty one in place of none: a list of the API is never null.
func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// entriesOf is a list of commits with the parents of each as a list, never null.
func entriesOf(items []gitview.CommitEntry) []gitview.CommitEntry {
	items = orEmpty(items)
	for i := range items {
		items[i].Parents = orEmpty(items[i].Parents)
	}
	return items
}
