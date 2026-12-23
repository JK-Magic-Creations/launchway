package git

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// ApplySuggestionsBody is the body of gitApplyPullSuggestions: the comments whose suggestions are applied, all in one commit, or none.
type ApplySuggestionsBody struct {
	Head     string   `json:"head"`
	Comments []string `json:"comments"`
	Title    string   `json:"title,omitempty"`
	Body     string   `json:"body,omitempty"`
}

// applySuggestions makes one commit of the suggestions of the comments given, on the source branch of the pull request. The commit is one
// of commitFiles in every respect, so it is judged, recorded and followed as any push of its caller is.
func (h *Hosting) applySuggestions(ctx context.Context, call *api.OrgCall, in ApplySuggestionsBody) (CommitMadeBody, error) {
	b, c, row, err := h.pullReader(ctx, call)
	if err != nil {
		return CommitMadeBody{}, err
	}
	if s := pulls.State(row.State); s != pulls.Open && s != pulls.Queued {
		return CommitMadeBody{}, pullProblem(pulls.Refuse("the pull request is %s, so nothing is applied to it", row.State))
	}
	if in.Head != row.Head {
		return CommitMadeBody{}, pullProblem(pulls.Refuse("the code changed since you read it: the pull request is at %s now; read what changed and apply again", short(row.Head)))
	}
	files, err := h.suggested(ctx, call, row, in.Comments)
	if err != nil {
		return CommitMadeBody{}, err
	}
	commit := CommitFilesBody{Branch: row.SourceBranch, Base: row.Head, Title: in.Title, Body: in.Body}
	for _, f := range files {
		change, cerr := applied(ctx, b, c, row, f)
		if cerr != nil {
			return CommitMadeBody{}, cerr
		}
		commit.Changes = append(commit.Changes, change)
	}
	if commit.Title == "" {
		commit.Title = fmt.Sprintf("Apply %d suggestions from the review of #%d", len(in.Comments), row.Number)
		if len(in.Comments) == 1 {
			commit.Title = fmt.Sprintf("Apply a suggestion from the review of #%d", row.Number)
		}
	}
	return h.commitFiles(ctx, call, commit)
}

// suggestedFile is a file and the edits suggested to it.
type suggestedFile struct {
	path  string
	edits []pulls.Edit
}

// suggested reads the suggestions of the comments, by file. Each must be a comment on the pull request that suggests something for lines
// that are where it says at the head: one that is outdated, or whose lines were not looked for since the last push, is refused.
func (h *Hosting) suggested(ctx context.Context, call *api.OrgCall, row gitdb.GitPullRequest, comments []string) ([]suggestedFile, error) {
	ids := make([]uuid.UUID, 0, len(comments))
	for _, text := range comments {
		id, err := uuid.Parse(text)
		if err != nil || slices.Contains(ids, id) {
			return nil, api.NewError("unprocessable", "Name each comment once, by its id.")
		}
		ids = append(ids, id)
	}
	rows, err := gitdb.New(call.Unit.Tx()).SuggestedPullComments(ctx, gitdb.SuggestedPullCommentsParams{OrgID: call.Unit.Organization(), PullRequestID: row.ID, Ids: ids})
	if err != nil {
		return nil, err
	}
	found := make(map[uuid.UUID]gitdb.SuggestedPullCommentsRow, len(rows))
	for _, r := range rows {
		found[r.ID] = r
	}
	var files []suggestedFile
	for i, id := range ids {
		r, ok := found[id]
		if !ok {
			return nil, api.NewError("unprocessable", fmt.Sprintf("Suggestion %d of %d is no comment on this pull request.", i+1, len(ids)))
		}
		with, serr := h.suggestionOf(ctx, call, row, r)
		if serr != nil {
			return nil, serr
		}
		at := slices.IndexFunc(files, func(f suggestedFile) bool { return f.path == r.Path })
		if at < 0 {
			at, files = len(files), append(files, suggestedFile{path: r.Path})
		}
		files[at].edits = append(files[at].edits, pulls.Edit{Number: i + 1, Start: int(r.SeenStartLine), End: int(r.SeenLine), With: with})
	}
	return files, nil
}

func (h *Hosting) suggestionOf(ctx context.Context, call *api.OrgCall, row gitdb.GitPullRequest, r gitdb.SuggestedPullCommentsRow) (string, error) {
	switch {
	case r.Path == "" || r.SeenLine == 0 || r.Side != string(pulls.SideNew):
		return "", api.NewError("unprocessable", "A suggestion takes the place of lines of the new side of a file, and this comment is about none.")
	case r.IsOutdated:
		return "", api.NewError("unprocessable", "The lines of a suggestion on "+r.Path+" were changed since it was made, so it cannot be applied.")
	case r.SeenCommit != row.Head:
		return "", api.NewError("conflict", "The last push is still being looked at, so where the lines of a suggestion are is not known yet. Try again in a moment.")
	}
	body, err := h.openIn(ctx, call.Unit, pullCommentTable, pullCommentBodyColumn, r.ID, r.BodySealed)
	if err != nil {
		return "", err
	}
	with, ok := pulls.Suggestion(body)
	if !ok {
		return "", api.NewError("unprocessable", "A comment on "+r.Path+" suggests nothing: it has no suggestion block.")
	}
	return with, nil
}

// applied is the change of a commit that applies the edits to a file as it is at the head.
func applied(ctx context.Context, b Browser, c gitview.Caller, row gitdb.GitPullRequest, f suggestedFile) (FileChangeBody, error) {
	blob, err := b.Blob(ctx, c, row.Head, f.path)
	if errors.Is(err, gitview.ErrNoPath) {
		return FileChangeBody{}, api.NewError("unprocessable", "There is no file "+f.path+" in the pull request any more.")
	}
	if err != nil {
		return FileChangeBody{}, pullReadProblem(err, row)
	}
	if blob.Kind != "file" || blob.Binary || blob.Truncated || blob.Encoding != "utf8" {
		return FileChangeBody{}, api.NewError("unprocessable", f.path+" is not a text file that can be changed here.")
	}
	text, err := pulls.Apply(blob.Content, f.edits)
	if err != nil {
		return FileChangeBody{}, pullProblem(err)
	}
	return FileChangeBody{Action: gitview.ActionUpdate, Path: f.path, Text: &text}, nil
}
