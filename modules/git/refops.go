package git

import (
	"context"
	"errors"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// Branches and tags are made, removed and renamed without a clone. Each is a push in every respect: it goes the way a commit of files
// goes (commits.go), so the rules of the refs judge it, the same record is made, and the pipelines that a push starts are started.

// NewBranchBody is the body of gitCreateBranch.
type NewBranchBody struct {
	Name string `json:"name"`
	// From is the branch, tag or commit it starts at; the default branch when empty.
	From string `json:"from,omitempty"`
}

// NewTagBody is the body of gitCreateTag.
type NewTagBody struct {
	Name string `json:"name"`
	From string `json:"from,omitempty"`
	// Message makes the tag annotated.
	Message string `json:"message,omitempty"`
}

// RenameBranchBody is the body of gitRenameBranch.
type RenameBranchBody struct {
	Name    string `json:"name"`
	NewName string `json:"new_name"`
}

// RefMadeBody is the answer of the calls that move a branch or a tag.
type RefMadeBody struct {
	// Name is the branch or tag, by its short name.
	Name string `json:"name"`
	// Commit is where it is now, and Was where a removed one was: a removal is undone by making it again from that.
	Commit string `json:"commit,omitempty"`
	Was    string `json:"was,omitempty"`
}

const (
	refBranch = "refs/heads/"
	refTag    = "refs/tags/"
)

func (h *Hosting) createBranch(ctx context.Context, call *api.OrgCall, in NewBranchBody) (RefMadeBody, error) {
	return h.moveRef(ctx, call, func(r Repository) gitview.RefWrite {
		return gitview.RefWrite{Name: refBranch + in.Name, From: orDefault(in.From, r)}
	})
}

func (h *Hosting) createTag(ctx context.Context, call *api.OrgCall, in NewTagBody) (RefMadeBody, error) {
	return h.moveRef(ctx, call, func(r Repository) gitview.RefWrite {
		return gitview.RefWrite{Name: refTag + in.Name, From: orDefault(in.From, r), Message: in.Message}
	})
}

func (h *Hosting) deleteBranch(ctx context.Context, call *api.OrgCall, _ api.None) (RefMadeBody, error) {
	return h.moveRef(ctx, call, func(Repository) gitview.RefWrite {
		name, _ := call.Query("name")
		return gitview.RefWrite{Name: refBranch + name, Delete: true}
	})
}

func (h *Hosting) deleteTag(ctx context.Context, call *api.OrgCall, _ api.None) (RefMadeBody, error) {
	return h.moveRef(ctx, call, func(Repository) gitview.RefWrite {
		name, _ := call.Query("name")
		return gitview.RefWrite{Name: refTag + name, Delete: true}
	})
}

func (h *Hosting) renameBranch(ctx context.Context, call *api.OrgCall, in RenameBranchBody) (RefMadeBody, error) {
	return h.moveRef(ctx, call, func(Repository) gitview.RefWrite {
		return gitview.RefWrite{Name: refBranch + in.NewName, Gone: refBranch + in.Name}
	})
}

func orDefault(from string, r Repository) string {
	if from == "" {
		return refBranch + r.DefaultBranch
	}
	return from
}

// moveRef is the first unit of a move of a branch or a tag: the move is put together, judged and intended, and then published and
// recorded as a commit of files is.
func (h *Hosting) moveRef(ctx context.Context, call *api.OrgCall, want func(Repository) gitview.RefWrite) (RefMadeBody, error) {
	b, c, repo, err := h.target(ctx, call)
	if err != nil {
		return RefMadeBody{}, err
	}
	if repo.Archived {
		return RefMadeBody{}, archivedCommit()
	}
	ref := want(repo)
	who, _ := h.signature(call.Unit.Actor())
	p, err := b.PrepareWrite(ctx, c, gitview.Write{By: who, When: call.Unit.Now(), Ref: &ref})
	if err != nil {
		var moved *gitview.Conflict
		if errors.As(err, &moved) {
			return RefMadeBody{}, api.NewError("conflict", sentence(errors.New(moved.Detail)))
		}
		return RefMadeBody{}, commitProblem(err, CommitFilesBody{})
	}
	m := &madeCommit{h: h, b: b, c: c, repo: repo, prepared: p, branch: intentName(p.Ref, p.Drop), who: call.Unit.Actor(), org: call.Unit.Slug(), ref: true}
	if p.Repeated {
		call.SetStatus(200)
		return refBody(p), nil
	}
	if _, err = m.decide(ctx, call); err != nil {
		h.letGo(ctx, b, c, p)
		return RefMadeBody{}, err
	}
	return RefMadeBody{}, nil
}

// refBody is the answer for a move that was made.
func refBody(p gitview.Prepared) RefMadeBody {
	out := RefMadeBody{Name: strings.TrimPrefix(strings.TrimPrefix(p.Ref, refBranch), refTag), Commit: p.Commit}
	if strings.Trim(p.Commit, "0") == "" {
		out.Commit, out.Was = "", p.Old
	}
	return out
}

// refWriteRoutes are the routes that make, rename and remove branches and tags.
func (h *Hosting) refWriteRoutes(r *api.Registry) error {
	return errors.Join(
		api.HandleOrg(r, "gitCreateBranch", h.createBranch),
		api.HandleOrg(r, "gitDeleteBranch", h.deleteBranch),
		api.HandleOrg(r, "gitRenameBranch", h.renameBranch),
		api.HandleOrg(r, "gitCreateTag", h.createTag),
		api.HandleOrg(r, "gitDeleteTag", h.deleteTag),
	)
}
