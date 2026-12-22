package git

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

const (
	// maxViewed is how many files of one pull request a person marks as viewed: far more than a list of changed files shows.
	maxViewed = 5000
	// maxViewedPath is the longest path a mark is kept of, in bytes: what fits the key of the table.
	maxViewedPath = 2000
)

// What a file of a pull request is to the person who asks.
const (
	viewedNo      = "no"
	viewedYes     = "yes"
	viewedChanged = "changed"
)

// ViewedBody is the body of gitMarkPullFileViewed. Change is the id of the change to the file that the list of files gave, so a mark is of what
// its person saw, and one made while a push is on its way does not count for the code of the push.
type ViewedBody struct {
	Path   string `json:"path"`
	Change string `json:"change"`
	Viewed bool   `json:"viewed"`
}

// ViewedStateBody is the answer of gitMarkPullFileViewed.
type ViewedStateBody struct {
	Path   string `json:"path"`
	Viewed string `json:"viewed"`
}

// markViewed sets or takes away the caller's own mark on a file. It reads no Git: a mark on a file that is not in the pull request, or of a
// change that is not there, counts for nothing.
func (h *Hosting) markViewed(ctx context.Context, call *api.OrgCall, in ViewedBody) (ViewedStateBody, error) {
	u := call.Unit
	if u.Actor().Kind != entry.ActorPerson {
		return ViewedStateBody{}, api.NewError("forbidden", "A file is marked as viewed by the person who viewed it.")
	}
	if path, err := gitview.CleanPath(in.Path); err != nil || path == "" || path != in.Path {
		return ViewedStateBody{}, api.NewError("unprocessable", "Name the file as the list of changed files does.")
	}
	if len(in.Path) > maxViewedPath {
		return ViewedStateBody{}, api.NewError("unprocessable", "The path of that file is too long for a mark to be kept of it.")
	}
	_, row, err := h.pullOf(ctx, call)
	if err != nil {
		return ViewedStateBody{}, err
	}
	q := gitdb.New(u.Tx())
	if !in.Viewed {
		return ViewedStateBody{Path: in.Path, Viewed: viewedNo}, q.UnmarkPullViewed(ctx, gitdb.UnmarkPullViewedParams{OrgID: u.Organization(), PullRequestID: row.ID, Person: u.Actor().Ref, Path: in.Path})
	}
	id, err := uuid.NewV7()
	if err != nil {
		return ViewedStateBody{}, err
	}
	n, err := q.MarkPullViewed(ctx, gitdb.MarkPullViewedParams{OrgID: u.Organization(), ID: id, RepositoryID: row.RepositoryID, PullRequestID: row.ID, Person: u.Actor().Ref,
		Path: in.Path, ChangeID: in.Change, Now: u.Now(), Most: maxViewed})
	if err == nil && n == 0 {
		err = api.NewError("unprocessable", "You marked as many files of this pull request as a person may.")
	}
	return ViewedStateBody{Path: in.Path, Viewed: viewedYes}, err
}

// viewedOf writes into the files what each is to the actor of the unit: viewed as it is, viewed before it changed, or not.
func viewedOf(ctx context.Context, u *work.Unit, pull uuid.UUID, files []PullFileBody) error {
	paths := make([]string, len(files))
	for i := range files {
		files[i].Viewed, paths[i] = viewedNo, files[i].Path
	}
	if u.Actor().Kind != entry.ActorPerson || len(files) == 0 {
		return nil
	}
	marks, err := gitdb.New(u.Tx()).PullViewedBy(ctx, gitdb.PullViewedByParams{OrgID: u.Organization(), PullRequestID: pull, Person: u.Actor().Ref, Paths: paths})
	if err != nil {
		return err
	}
	seen := make(map[string]string, len(marks))
	for _, m := range marks {
		seen[m.Path] = m.ChangeID
	}
	for i := range files {
		change, ok := seen[files[i].Path]
		switch {
		case ok && change == files[i].Change:
			files[i].Viewed = viewedYes
		case ok:
			files[i].Viewed = viewedChanged
		}
	}
	return nil
}
