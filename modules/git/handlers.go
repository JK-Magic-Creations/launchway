package git

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// RepositoryBody is a live repository as the API shows it.
type RepositoryBody struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Visibility    string    `json:"visibility"`
	DefaultBranch string    `json:"default_branch"`
	DefaultPush   string    `json:"default_branch_push"`
	GitServer     string    `json:"git_server"`
	Archived      bool      `json:"archived"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	CloneHTTPS    string    `json:"clone_https,omitempty"`
	CloneSSH      string    `json:"clone_ssh,omitempty"`
	// MaxUploadBytes is the largest file an upload takes, so a page can say it before a file is chosen.
	MaxUploadBytes int64 `json:"max_upload_bytes,omitempty"`
	// Storage is ready, preparing or failed (storage.go), and StorageDetail says what that means when it is not ready. Both are left out of a
	// repository in the trash.
	Storage       string `json:"storage,omitempty"`
	StorageDetail string `json:"storage_detail,omitempty"`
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
	NextCursor *string          `json:"next_cursor,omitempty"`
}

// TrashPage is a page of the trash.
type TrashPage struct {
	Items      []TrashedBody `json:"items"`
	NextCursor *string       `json:"next_cursor,omitempty"`
}

// NewRepositoryBody is the body of gitCreateRepository.
type NewRepositoryBody struct {
	Name          string `json:"name"`
	Visibility    string `json:"visibility,omitempty"`
	DefaultBranch string `json:"default_branch,omitempty"`
	GitServer     string `json:"git_server,omitempty"`
	Project       string `json:"project,omitempty"`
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
	NextCursor *string      `json:"next_cursor,omitempty"`
}

// NewServerBody is the body of gitRegisterServer.
type NewServerBody struct {
	Name string `json:"name"`
}

// ChangeBody is the body of gitUpdateRepository.
type ChangeBody struct {
	Name          *string `json:"name,omitempty"`
	DefaultBranch *string `json:"default_branch,omitempty"`
	Archived      *bool   `json:"archived,omitempty"`
}

// VisibilityBody is the body of gitSetRepositoryVisibility.
type VisibilityBody struct {
	Visibility string `json:"visibility"`
}

// ReleaseBody is the body of gitReleaseOldName.
type ReleaseBody struct {
	Name string `json:"name"`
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
		ID: r.ID.String(), Name: r.Name, Visibility: string(r.Visibility), DefaultBranch: r.DefaultBranch, DefaultPush: string(r.DefaultPush), GitServer: r.GitServer.String(),
		Archived: r.Archived, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC(),
	}
}

// liveBody is the body of a repository that can be cloned: bodyOf with the addresses it is cloned from, made of what the server was
// told of its own addresses. A repository in the trash has none.
func (h *Hosting) liveBody(organization string, r Repository) RepositoryBody {
	out := bodyOf(r)
	out.MaxUploadBytes = gitview.MaxUpload
	out.CloneHTTPS, out.CloneSSH = h.cfg.cloneHTTPS(organization, r.Name), h.cfg.cloneSSH(organization, r.Name)
	return out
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
	case errors.Is(err, ErrNotAllowed):
		return api.NewError("forbidden", sentence(err))
	case errors.Is(err, projects.ErrArchived):
		return api.NewError("conflict", "The Project, or one above it, is archived.")
	case errors.Is(err, ErrLimit):
		return api.NewError("unprocessable", sentence(err))
	case errors.Is(err, ErrTooFast):
		return api.NewError("rate_limited", sentence(err)).WithRetryAfter(60)
	case errors.Is(err, ErrMoved):
		return api.NewError("conflict", sentence(err))
	case errors.Is(err, ErrStorageNotVerified):
		return api.NewError("unavailable", "Storage not verified: the Git storage is being checked at start. Try again in a moment.").WithRetryAfter(30)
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
		out.Items = append(out.Items, h.liveBody(call.Unit.Slug(), r))
	}
	if err != nil {
		return RepositoryPage{}, err
	}
	return out, h.storageOf(ctx, call.Unit, out.Items)
}

func (h *Hosting) createRepository(ctx context.Context, call *api.OrgCall, in NewRepositoryBody) (RepositoryBody, error) {
	server := uuid.Nil
	if in.GitServer != "" {
		var err error
		if server, err = uuid.Parse(in.GitServer); err != nil {
			return RepositoryBody{}, problem(refuse(ErrInvalid, "a Git server is named by its id"))
		}
	}
	project := uuid.Nil
	if in.Project != "" {
		var err error
		if project, err = uuid.Parse(in.Project); err != nil {
			return RepositoryBody{}, problem(refuse(ErrInvalid, "a Project is named by its id"))
		}
	}
	r, err := h.Create(ctx, call.Unit, NewRepository{
		Name: in.Name, Visibility: Visibility(in.Visibility), DefaultBranch: in.DefaultBranch, GitServer: server, Project: project,
	})
	if err != nil {
		return RepositoryBody{}, problem(err)
	}
	call.SetStatus(201)
	call.SetETag(etagOf(r))
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/git/repositories/" + r.Name)
	return h.live(ctx, call.Unit, r)
}

// current finds the repository of the route and checks If-Match against its version.
func (h *Hosting) current(ctx context.Context, call *api.OrgCall) (Repository, error) {
	r, moved, err := h.Find(ctx, call.Unit, call.Path("repository"))
	if err != nil {
		return Repository{}, problem(err)
	}
	if moved {
		return Repository{}, problem(refuse(ErrMoved, fmt.Sprintf("the repository is now named %q: address the change to it by that name", r.Name)))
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
	return h.live(ctx, call.Unit, r)
}

func (h *Hosting) updateRepository(ctx context.Context, call *api.OrgCall, in ChangeBody) (RepositoryBody, error) {
	r, err := h.current(ctx, call)
	if err != nil {
		return RepositoryBody{}, err
	}
	if err = h.mayNameDefault(ctx, call.Unit, r, in.DefaultBranch); err != nil {
		return RepositoryBody{}, err
	}
	was := r.DefaultBranch
	r, err = h.Update(ctx, call.Unit, r.ID, r.Version, Change(in))
	if err != nil {
		return RepositoryBody{}, problem(err)
	}
	// The secrets of pipelines may be used on the default branch, so whoever names another proves that they are there. It is asked once the
	// change is known to be a good one; a refusal takes the whole unit back.
	if r.DefaultBranch != was {
		if err = api.FreshPasskey(call.Call, stepUpWithin); err != nil {
			return RepositoryBody{}, err
		}
	}
	call.SetETag(etagOf(r))
	return h.live(ctx, call.Unit, r)
}

func (h *Hosting) setVisibility(ctx context.Context, call *api.OrgCall, in VisibilityBody) (RepositoryBody, error) {
	// A blind change (If-Match: *) is refused: this is the one change that can show code to people who were never given it, so it
	// is made only against a version the caller has read.
	if header, _ := call.Header("If-Match"); strings.Contains(header, "*") {
		return RepositoryBody{}, api.NewError("precondition_failed", "A visibility is changed against the version read; If-Match: * is not accepted. Read the repository and send its ETag.")
	}
	return h.changeRead(ctx, call, func(r Repository) (Repository, error) {
		return h.SetVisibility(ctx, call.Unit, r.ID, r.Version, Visibility(in.Visibility))
	})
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
	return h.live(ctx, call.Unit, r)
}

func (h *Hosting) purgeRepository(ctx context.Context, call *api.OrgCall, in PurgeBody) (api.None, error) {
	id, err := trashID(call)
	if err != nil {
		return api.None{}, err
	}
	// A repository whose purge was begun is purged on: the step that a lost job did not take is taken now, whatever version the caller read.
	if found, rerr := h.Repurge(ctx, call.Unit, id, in.Confirm); found || rerr != nil {
		if rerr != nil {
			return api.None{}, problem(rerr)
		}
		call.SetStatus(204)
		return api.None{}, nil
	}
	r, err := h.currentTrashed(ctx, call, id)
	if err != nil {
		return api.None{}, err
	}
	if _, err = h.Purge(ctx, call.Unit, id, r.Version, in.Confirm); err != nil {
		return api.None{}, problem(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

func (h *Hosting) registerServer(ctx context.Context, call *api.OrgCall, in NewServerBody) (ServerBody, error) {
	v, err := h.RegisterServer(ctx, call.Unit, in.Name)
	if err != nil {
		return ServerBody{}, problem(err)
	}
	call.SetStatus(201)
	return serverBodyOf(v), nil
}

func (h *Hosting) releaseOldName(ctx context.Context, call *api.OrgCall, in ReleaseBody) (RepositoryBody, error) {
	r, err := h.current(ctx, call)
	if err != nil {
		return RepositoryBody{}, err
	}
	r, err = h.ReleaseOldName(ctx, call.Unit, r.ID, r.Version, in.Name)
	if err != nil {
		return RepositoryBody{}, problem(err)
	}
	call.SetETag(etagOf(r))
	return h.live(ctx, call.Unit, r)
}

// byID reads a page of a list in the order of ids: the cursor holds the last id seen, read is the module's read of a page after
// an id, and body is what the API shows of each.
func byID[T, B any](call *api.OrgCall, read func(after uuid.UUID, size int32) ([]T, error), id func(T) uuid.UUID, body func(T) B) ([]B, *string, error) {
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
	rows, err := read(after, page.Fetch())
	if err != nil {
		return nil, nil, problem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(v T) []string { return []string{id(v).String()} })
	out := make([]B, 0, len(rows))
	for _, v := range rows {
		out = append(out, body(v))
	}
	return out, next, err
}

func (h *Hosting) listTrash(ctx context.Context, call *api.OrgCall, _ api.None) (TrashPage, error) {
	items, next, err := byID(call, func(after uuid.UUID, size int32) ([]Repository, error) {
		return h.ListTrash(ctx, call.Unit, after, size)
	}, func(r Repository) uuid.UUID { return r.ID }, trashedOf)
	return TrashPage{Items: items, NextCursor: next}, err
}

func (h *Hosting) listServers(ctx context.Context, call *api.OrgCall, _ api.None) (ServerPage, error) {
	items, next, err := byID(call, func(after uuid.UUID, size int32) ([]Server, error) {
		return h.Servers(ctx, call.Unit, after, size)
	}, func(v Server) uuid.UUID { return v.ID }, serverBodyOf)
	return ServerPage{Items: items, NextCursor: next}, err
}
