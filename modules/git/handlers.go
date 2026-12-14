package git

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// RepositoryBody is a live repository as the API shows it.
type RepositoryBody struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Visibility    string    `json:"visibility"`
	DefaultBranch string    `json:"default_branch"`
	GitServer     string    `json:"git_server"`
	Archived      bool      `json:"archived"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// TrashedBody is a repository of the trash as the API shows it.
type TrashedBody struct {
	RepositoryBody
	TrashedAt time.Time `json:"trashed_at"`
	// ETag is the version read, for the If-Match of a restore or a purge of it.
	ETag string `json:"etag"`
}

// RepositoryPage is a page of live repositories.
type RepositoryPage struct {
	Items      []RepositoryBody `json:"items"`
	NextCursor *string          `json:"next_cursor"`
}

// TrashPage is a page of the trash.
type TrashPage struct {
	Items      []TrashedBody `json:"items"`
	NextCursor *string       `json:"next_cursor"`
}

// NewRepositoryBody is the body of gitCreateRepository.
type NewRepositoryBody struct {
	Name          string `json:"name"`
	Visibility    string `json:"visibility,omitempty"`
	DefaultBranch string `json:"default_branch,omitempty"`
	GitServer     string `json:"git_server,omitempty"`
}

// ServerBody is a Git server as the API shows it.
type ServerBody struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	RunBy     string    `json:"run_by"`
	State     string    `json:"state"`
	Default   bool      `json:"default"`
	CreatedAt time.Time `json:"created_at"`
}

// ServerPage is a page of the Git servers.
type ServerPage struct {
	Items      []ServerBody `json:"items"`
	NextCursor *string      `json:"next_cursor"`
}

// NewServerBody is the body of gitRegisterServer.
type NewServerBody struct {
	Name string `json:"name"`
}

// ChangeBody is the body of gitUpdateRepository.
type ChangeBody struct {
	Name          *string `json:"name,omitempty"`
	Visibility    *string `json:"visibility,omitempty"`
	DefaultBranch *string `json:"default_branch,omitempty"`
	Archived      *bool   `json:"archived,omitempty"`
}

// RestoreBody is the body of gitRestoreRepository.
type RestoreBody struct {
	Name string `json:"name,omitempty"`
}

// PurgeBody is the body of gitPurgeRepository.
type PurgeBody struct {
	Confirm string `json:"confirm"`
}

func bodyOf(r Repository) RepositoryBody {
	return RepositoryBody{
		ID: r.ID.String(), Name: r.Name, Visibility: string(r.Visibility), DefaultBranch: r.DefaultBranch, GitServer: r.GitServer.String(),
		Archived: r.Archived, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
	}
}

func serverBodyOf(v Server) ServerBody {
	return ServerBody{ID: v.ID.String(), Name: v.Name, RunBy: string(v.RunBy), State: string(v.State), Default: v.Default, CreatedAt: v.CreatedAt.UTC()}
}

func trashedOf(r Repository) TrashedBody {
	out := TrashedBody{RepositoryBody: bodyOf(r), ETag: etagOf(r)}
	if r.TrashedAt != nil {
		out.TrashedAt = r.TrashedAt.UTC()
	}
	return out
}

// etagOf is the version of a repository as the API names it.
func etagOf(r Repository) string { return api.ETagOf(r.ID.String(), strconv.FormatInt(r.Version, 10)) }

// problem turns the module's errors into the API's; any other error is the framework's to map.
func problem(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return api.NewError("not_found", "There is no such repository.")
	case errors.Is(err, ErrTaken):
		return api.NewError("already_exists", sentence(err))
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrConfirm), errors.Is(err, ErrNotAvailable):
		return api.NewError("unprocessable", sentence(err))
	case errors.Is(err, ErrVersion):
		return api.NewError("precondition_failed", "The repository changed since it was read. Read it again.")
	}
	return err
}

// sentence is the detail of a refusal of the module, which says what is wrong in words.
func sentence(err error) string {
	if r := (*Refusal)(nil); errors.As(err, &r) {
		return r.Detail + "."
	}
	return "The request is not valid."
}

func (h *Hosting) listRepositories(ctx context.Context, call *api.OrgCall, _ api.None) (RepositoryPage, error) {
	page, err := call.Page()
	if err != nil {
		return RepositoryPage{}, err
	}
	prefix, _ := call.Query("prefix")
	after := ""
	if len(page.After) > 0 {
		after = page.After[0]
	}
	rows, err := h.List(ctx, call.Unit, prefix, after, page.Fetch())
	if err != nil {
		return RepositoryPage{}, problem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(r Repository) []string { return []string{r.Name} })
	out := RepositoryPage{Items: make([]RepositoryBody, 0, len(rows)), NextCursor: next}
	for _, r := range rows {
		out.Items = append(out.Items, bodyOf(r))
	}
	return out, err
}

func (h *Hosting) createRepository(ctx context.Context, call *api.OrgCall, in NewRepositoryBody) (RepositoryBody, error) {
	server := uuid.Nil
	if in.GitServer != "" {
		var err error
		if server, err = uuid.Parse(in.GitServer); err != nil {
			return RepositoryBody{}, problem(refuse(ErrInvalid, "a Git server is named by its id"))
		}
	}
	r, err := h.Create(ctx, call.Unit, NewRepository{
		Name: in.Name, Visibility: Visibility(in.Visibility), DefaultBranch: in.DefaultBranch, GitServer: server,
	})
	if err != nil {
		return RepositoryBody{}, problem(err)
	}
	call.SetStatus(201)
	call.SetETag(etagOf(r))
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/git/repositories/" + r.Name)
	return bodyOf(r), nil
}

// current finds the repository of the route and checks If-Match against its version.
func (h *Hosting) current(ctx context.Context, call *api.OrgCall) (Repository, error) {
	r, _, err := h.Find(ctx, call.Unit, call.Path("repository"))
	if err != nil {
		return Repository{}, problem(err)
	}
	return r, call.CheckIfMatch(etagOf(r))
}

// currentTrashed is the repository of the trash a restore or a purge names, when If-Match holds the ETag of its version.
func (h *Hosting) currentTrashed(ctx context.Context, call *api.OrgCall, id uuid.UUID) (Repository, error) {
	r, err := h.FindTrashed(ctx, call.Unit, id)
	if err != nil {
		return Repository{}, problem(err)
	}
	return r, call.CheckIfMatch(etagOf(r))
}

func (h *Hosting) getRepository(ctx context.Context, call *api.OrgCall, _ api.None) (RepositoryBody, error) {
	r, _, err := h.Find(ctx, call.Unit, call.Path("repository"))
	if err != nil {
		return RepositoryBody{}, problem(err)
	}
	call.SetETag(etagOf(r))
	return bodyOf(r), nil
}

func (h *Hosting) updateRepository(ctx context.Context, call *api.OrgCall, in ChangeBody) (RepositoryBody, error) {
	r, err := h.current(ctx, call)
	if err != nil {
		return RepositoryBody{}, err
	}
	c := Change{Name: in.Name, DefaultBranch: in.DefaultBranch, Archived: in.Archived}
	if in.Visibility != nil {
		v := Visibility(*in.Visibility)
		c.Visibility = &v
	}
	r, err = h.Update(ctx, call.Unit, r.ID, r.Version, c)
	if err != nil {
		return RepositoryBody{}, problem(err)
	}
	call.SetETag(etagOf(r))
	return bodyOf(r), nil
}

func (h *Hosting) deleteRepository(ctx context.Context, call *api.OrgCall, _ api.None) (TrashedBody, error) {
	r, err := h.current(ctx, call)
	if err != nil {
		return TrashedBody{}, err
	}
	r, err = h.Trash(ctx, call.Unit, r.ID, r.Version)
	if err != nil {
		return TrashedBody{}, problem(err)
	}
	call.SetETag(etagOf(r))
	return trashedOf(r), nil
}

func (h *Hosting) listTrash(ctx context.Context, call *api.OrgCall, _ api.None) (TrashPage, error) {
	page, err := call.Page()
	if err != nil {
		return TrashPage{}, err
	}
	after := uuid.Nil
	if len(page.After) > 0 {
		if after, err = uuid.Parse(page.After[0]); err != nil {
			return TrashPage{}, api.ErrCursor
		}
	}
	rows, err := h.ListTrash(ctx, call.Unit, after, page.Fetch())
	if err != nil {
		return TrashPage{}, problem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(r Repository) []string { return []string{r.ID.String()} })
	out := TrashPage{Items: make([]TrashedBody, 0, len(rows)), NextCursor: next}
	for _, r := range rows {
		out.Items = append(out.Items, trashedOf(r))
	}
	return out, err
}

// trashID is the id of the repository of the route of a form of the trash; the contract holds it to the form of a uuid.
func trashID(call *api.OrgCall) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path("repository_id"))
	if err != nil {
		return uuid.Nil, problem(ErrNotFound)
	}
	return id, nil
}

func (h *Hosting) restoreRepository(ctx context.Context, call *api.OrgCall, in RestoreBody) (RepositoryBody, error) {
	id, err := trashID(call)
	if err != nil {
		return RepositoryBody{}, err
	}
	r, err := h.currentTrashed(ctx, call, id)
	if err != nil {
		return RepositoryBody{}, err
	}
	r, err = h.Restore(ctx, call.Unit, id, r.Version, in.Name)
	if err != nil {
		return RepositoryBody{}, problem(err)
	}
	call.SetETag(etagOf(r))
	return bodyOf(r), nil
}

func (h *Hosting) purgeRepository(ctx context.Context, call *api.OrgCall, in PurgeBody) (api.None, error) {
	id, err := trashID(call)
	if err != nil {
		return api.None{}, err
	}
	r, err := h.currentTrashed(ctx, call, id)
	if err != nil {
		return api.None{}, err
	}
	if err = h.Purge(ctx, call.Unit, id, r.Version, in.Confirm); err != nil {
		return api.None{}, problem(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

func (h *Hosting) listServers(ctx context.Context, call *api.OrgCall, _ api.None) (ServerPage, error) {
	page, err := call.Page()
	if err != nil {
		return ServerPage{}, err
	}
	after := uuid.Nil
	if len(page.After) > 0 {
		if after, err = uuid.Parse(page.After[0]); err != nil {
			return ServerPage{}, api.ErrCursor
		}
	}
	rows, err := h.Servers(ctx, call.Unit, after, page.Fetch())
	if err != nil {
		return ServerPage{}, problem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(v Server) []string { return []string{v.ID.String()} })
	out := ServerPage{Items: make([]ServerBody, 0, len(rows)), NextCursor: next}
	for _, v := range rows {
		out.Items = append(out.Items, serverBodyOf(v))
	}
	return out, err
}

func (h *Hosting) registerServer(ctx context.Context, call *api.OrgCall, in NewServerBody) (ServerBody, error) {
	v, err := h.RegisterServer(ctx, call.Unit, in.Name)
	if err != nil {
		return ServerBody{}, problem(err)
	}
	call.SetStatus(201)
	return serverBodyOf(v), nil
}
