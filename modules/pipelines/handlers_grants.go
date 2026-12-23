package pipelines

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// GrantTargetBody is what a grant is made to: a repository or a pipeline, by its id.
type GrantTargetBody struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// NewGrantBody is the body of pipelinesCreateSecretGrant.
type NewGrantBody struct {
	Store           string          `json:"store"`
	Key             string          `json:"key"`
	Field           string          `json:"field,omitempty"`
	Use             string          `json:"use,omitempty"`
	AnyPipeline     bool            `json:"any_pipeline,omitempty"`
	DefinitionPaths []string        `json:"definition_paths,omitempty"`
	Target          GrantTargetBody `json:"target"`
	// RepositoryURL and DefinitionPath are where the pipeline a grant is made to reads from, as the one who grants saw it.
	RepositoryURL  string `json:"repository_url,omitempty"`
	DefinitionPath string `json:"definition_path,omitempty"`
}

// GrantBody is a grant as the API shows it: the name of a secret and what it is granted to, never a value.
type GrantBody struct {
	ID              string          `json:"id"`
	Store           string          `json:"store"`
	Key             string          `json:"key"`
	Field           string          `json:"field,omitempty"`
	Use             string          `json:"use"`
	AnyPipeline     bool            `json:"any_pipeline"`
	DefinitionPaths []string        `json:"definition_paths"`
	Target          GrantTargetBody `json:"target"`
	GrantedBy       PrincipalBody   `json:"granted_by"`
	CreatedAt       time.Time       `json:"created_at"`
}

// GrantPage is a page of grants.
type GrantPage struct {
	Items      []GrantBody `json:"items"`
	NextCursor *string     `json:"next_cursor,omitempty"`
}

func grantBodyOf(g Grant) GrantBody {
	return GrantBody{ID: g.ID.String(), Store: g.Store, Key: g.Key, Field: g.Field, Use: g.Use, AnyPipeline: g.AnyPipeline, DefinitionPaths: nonNilPaths(g.DefinitionPaths), Target: GrantTargetBody{Kind: g.TargetKind, ID: g.TargetID.String()},
		GrantedBy: PrincipalBody{Kind: string(g.GrantedByKind), ID: g.GrantedBy.String()}, CreatedAt: g.CreatedAt.UTC()}
}

func grantProblem(err error) error {
	switch {
	case errors.Is(err, ErrGrantNotFound):
		return api.NewError("not_found", "There is no such grant.")
	case errors.Is(err, ErrGrantTaken):
		return api.NewError("already_exists", "That secret is granted to that target already.")
	case errors.Is(err, ErrGrantMoved):
		return api.NewError("conflict", "The pipeline reads from another address or another file than the one you were shown. Nothing was granted. Look at the pipeline again, and decide for what it reads now.")
	case errors.Is(err, ErrGrantLimit):
		return api.NewError("unprocessable", sentence(err))
	}
	return problem(err)
}

func (h *handlers) createSecretGrant(ctx context.Context, call *api.OrgCall, in NewGrantBody) (GrantBody, error) {
	target, err := uuid.Parse(in.Target.ID)
	if err != nil {
		return GrantBody{}, grantProblem(refuse(ErrInvalid, "the target is the id of a repository or a pipeline"))
	}
	granted, err := pipelinesdb.New(call.Unit.Tx()).TargetHasGrant(ctx, pipelinesdb.TargetHasGrantParams{OrgID: call.Unit.Organization(), TargetKind: in.Target.Kind, TargetID: target})
	if err != nil {
		return GrantBody{}, grantProblem(err)
	}
	if err = call.FreshPasskeyFor(stepUpWithin, in.Store, in.Key, !granted); err != nil {
		return GrantBody{}, err
	}
	g, err := h.CreateGrant(ctx, call.Unit, NewGrant{Store: in.Store, Key: in.Key, Field: in.Field, Use: in.Use, AnyPipeline: in.AnyPipeline, DefinitionPaths: in.DefinitionPaths, TargetKind: in.Target.Kind, TargetID: target,
		Seen: PipelineSource{RepositoryURL: in.RepositoryURL, DefinitionPath: in.DefinitionPath}})
	if err != nil {
		return GrantBody{}, grantProblem(err)
	}
	call.SetStatus(201)
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/secret-grants/" + g.ID.String())
	return grantBodyOf(g), nil
}

func (h *handlers) listSecretGrants(ctx context.Context, call *api.OrgCall, _ api.None) (GrantPage, error) {
	items, next, err := pageByID(call, func(after uuid.UUID, size int32) ([]Grant, error) { return h.ListGrants(ctx, call.Unit, after, size) },
		func(g Grant) uuid.UUID { return g.ID }, grantBodyOf)
	return GrantPage{Items: items, NextCursor: next}, grantProblem(err)
}

// pageByID reads a page of a list that is ordered by id: the cursor is the id the last page ended with, fetch reads the rows after it, and
// each row is shown by body. An error of the cursor is the API's, and any other is the reader's.
func pageByID[T, B any](call *api.OrgCall, fetch func(after uuid.UUID, size int32) ([]T, error), id func(T) uuid.UUID, body func(T) B) ([]B, *string, error) {
	page, err := call.Page()
	if err != nil {
		return nil, nil, err
	}
	after := uuid.Nil
	if len(page.After) > 0 {
		if after, err = uuid.Parse(page.After[0]); err != nil {
			return nil, nil, api.ErrCursor
		}
	}
	rows, err := fetch(after, page.Fetch())
	if err != nil {
		return nil, nil, err
	}
	rows, next, err := api.Paginate(page, rows, func(r T) []string { return []string{id(r).String()} })
	out := make([]B, 0, len(rows))
	for _, r := range rows {
		out = append(out, body(r))
	}
	return out, next, err
}

func (h *handlers) revokeSecretGrant(ctx context.Context, call *api.OrgCall, _ api.None) (api.None, error) {
	id, err := uuid.Parse(call.Path("grant_id"))
	if err != nil {
		return api.None{}, grantProblem(ErrGrantNotFound)
	}
	if err = h.RevokeGrant(ctx, call.Unit, id); err != nil {
		return api.None{}, grantProblem(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}
