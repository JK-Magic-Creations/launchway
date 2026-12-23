package registry

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/oci"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry/registrydb"
)

// PrincipalBody names who did something.
type PrincipalBody struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// RepositoryBody is an image repository as the API shows it.
type RepositoryBody struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	CreatedBy PrincipalBody `json:"created_by"`
	CreatedAt time.Time     `json:"created_at"`
}

// RepositoryPage is a page of repositories.
type RepositoryPage struct {
	Items      []RepositoryBody `json:"items"`
	NextCursor *string          `json:"next_cursor,omitempty"`
}

// TagBody is a tag with the manifest it names: the manifest's own size, and the size of what it names, added up.
type TagBody struct {
	Name      string        `json:"name"`
	Digest    string        `json:"digest"`
	MediaType string        `json:"media_type"`
	Size      int64         `json:"size"`
	TotalSize int64         `json:"total_size"`
	PushedBy  PrincipalBody `json:"pushed_by"`
	PushedAt  time.Time     `json:"pushed_at"`
}

// TagPage is a page of tags.
type TagPage struct {
	Items      []TagBody `json:"items"`
	NextCursor *string   `json:"next_cursor,omitempty"`
}

// ManifestBody is a manifest of a repository: its own size, and the size of what it names, added up.
type ManifestBody struct {
	Digest    string        `json:"digest"`
	MediaType string        `json:"media_type"`
	Size      int64         `json:"size"`
	TotalSize int64         `json:"total_size"`
	PushedBy  PrincipalBody `json:"pushed_by"`
	PushedAt  time.Time     `json:"pushed_at"`
}

// ManifestPage is a page of manifests.
type ManifestPage struct {
	Items      []ManifestBody `json:"items"`
	NextCursor *string        `json:"next_cursor,omitempty"`
}

// DeleteRepositoryBody is the body of registryDeleteRepository.
type DeleteRepositoryBody struct {
	Confirm string `json:"confirm"`
}

// UploadBody is an upload of a blob under way.
type UploadBody struct {
	ID         string        `json:"id"`
	Repository string        `json:"repository"`
	StartedBy  PrincipalBody `json:"started_by"`
	StartedAt  time.Time     `json:"started_at"`
	MovedAt    time.Time     `json:"moved_at"`
}

// UploadPage is a page of uploads under way.
type UploadPage struct {
	Items      []UploadBody `json:"items"`
	NextCursor *string      `json:"next_cursor,omitempty"`
}

// operations binds a handler to every operation of the contract.
func (h *registry) operations(r *api.Registry) error {
	return errors.Join(
		api.HandleOrg(r, "registryListRepositories", h.listRepositories),
		api.HandleOrg(r, "registryGetRepository", h.getRepository),
		api.HandleOrg(r, "registryListTags", h.listRepositoryTags),
		api.HandleOrg(r, "registryListManifests", h.listManifests),
		api.HandleOrg(r, "registryDeleteManifest", h.deleteManifestOperation),
		api.HandleOrg(r, "registryDeleteRepository", h.deleteRepository),
		api.HandleOrg(r, "registryListUploads", h.listUploads),
		api.HandleOrg(r, "registryEndUpload", h.endUpload),
	)
}

// apiProblem is a refusal of the module as the API says it.
func apiProblem(err error) error {
	switch {
	case errors.Is(err, errNameUnknown()):
		return api.NewError("not_found", "There is no such repository.")
	case errors.Is(err, errNoManifest()):
		return api.NewError("not_found", "The repository holds no such manifest.")
	case errors.Is(err, errNamedByIndex()):
		return api.NewError("conflict", "An index of the repository names this manifest. Delete the index first.")
	}
	return err
}

// described is the repository the request's path names.
func described(ctx context.Context, call *api.OrgCall) (registrydb.DescribeRepositoryRow, error) {
	id, err := uuid.Parse(call.Path("repository_id"))
	if err != nil {
		return registrydb.DescribeRepositoryRow{}, apiProblem(errNameUnknown())
	}
	row, err := registrydb.New(call.Unit.Tx()).DescribeRepository(ctx, registrydb.DescribeRepositoryParams{OrgID: call.Unit.Organization(), ID: id})
	if tenancy.IsNoRows(err) {
		return row, apiProblem(errNameUnknown())
	}
	return row, err
}

func repositoryBody(id uuid.UUID, name, kind string, by uuid.UUID, at time.Time) RepositoryBody {
	return RepositoryBody{ID: id.String(), Name: name, CreatedBy: PrincipalBody{Kind: kind, ID: by.String()}, CreatedAt: at.UTC()}
}

func (*registry) listRepositories(ctx context.Context, call *api.OrgCall, _ api.None) (RepositoryPage, error) {
	page, err := call.Page()
	if err != nil {
		return RepositoryPage{}, err
	}
	after := ""
	if len(page.After) > 0 {
		after = page.After[0]
	}
	rows, err := registrydb.New(call.Unit.Tx()).ListRepositories(ctx, registrydb.ListRepositoriesParams{OrgID: call.Unit.Organization(), After: after, PageSize: pageSize(int64(page.Fetch()))})
	if err != nil {
		return RepositoryPage{}, err
	}
	rows, next, err := api.Paginate(page, rows, func(r registrydb.ListRepositoriesRow) []string { return []string{r.Name} })
	out := make([]RepositoryBody, 0, len(rows))
	for _, r := range rows {
		out = append(out, repositoryBody(r.ID, r.Name, r.CreatedByKind, r.CreatedBy, r.CreatedAt))
	}
	return RepositoryPage{Items: out, NextCursor: next}, err
}

func (*registry) getRepository(ctx context.Context, call *api.OrgCall, _ api.None) (RepositoryBody, error) {
	r, err := described(ctx, call)
	if err != nil {
		return RepositoryBody{}, err
	}
	return repositoryBody(r.ID, r.Name, r.CreatedByKind, r.CreatedBy, r.CreatedAt), nil
}

func (h *registry) listRepositoryTags(ctx context.Context, call *api.OrgCall, _ api.None) (TagPage, error) {
	repo, err := described(ctx, call)
	if err != nil {
		return TagPage{}, err
	}
	page, err := call.Page()
	if err != nil {
		return TagPage{}, err
	}
	after := []byte{}
	if len(page.After) > 0 {
		after = []byte(page.After[0])
	}
	rows, err := registrydb.New(call.Unit.Tx()).ListRepositoryTags(ctx, registrydb.ListRepositoryTagsParams{OrgID: call.Unit.Organization(), RepositoryID: repo.ID, After: after,
		PageSize: pageSize(int64(page.Fetch()))})
	if err != nil {
		return TagPage{}, err
	}
	rows, next, err := api.Paginate(page, rows, func(r registrydb.ListRepositoryTagsRow) []string { return []string{r.Name} })
	if err != nil {
		return TagPage{}, err
	}
	out := make([]TagBody, 0, len(rows))
	for _, r := range rows {
		digest, uerr := h.unseal(ctx, call.Unit, manifestsTable, r.ManifestID, r.DigestSealed)
		if uerr != nil {
			return TagPage{}, uerr
		}
		out = append(out, TagBody{Name: r.Name, Digest: digest, MediaType: r.MediaType, Size: r.Size, TotalSize: r.TotalSize, PushedBy: PrincipalBody{Kind: r.MovedByKind, ID: r.MovedBy.String()}, PushedAt: r.MovedAt.UTC()})
	}
	return TagPage{Items: out, NextCursor: next}, nil
}

func (h *registry) listManifests(ctx context.Context, call *api.OrgCall, _ api.None) (ManifestPage, error) {
	repo, err := described(ctx, call)
	if err != nil {
		return ManifestPage{}, err
	}
	page, err := call.Page()
	if err != nil {
		return ManifestPage{}, err
	}
	after := uuid.Nil
	if len(page.After) > 0 {
		if after, err = uuid.Parse(page.After[0]); err != nil {
			return ManifestPage{}, api.ErrCursor
		}
	}
	rows, err := registrydb.New(call.Unit.Tx()).ListRepositoryManifests(ctx, registrydb.ListRepositoryManifestsParams{OrgID: call.Unit.Organization(), RepositoryID: repo.ID, After: after,
		PageSize: pageSize(int64(page.Fetch()))})
	if err != nil {
		return ManifestPage{}, err
	}
	rows, next, err := api.Paginate(page, rows, func(r registrydb.ListRepositoryManifestsRow) []string { return []string{r.ID.String()} })
	if err != nil {
		return ManifestPage{}, err
	}
	out := make([]ManifestBody, 0, len(rows))
	for _, r := range rows {
		digest, uerr := h.unseal(ctx, call.Unit, manifestsTable, r.ID, r.DigestSealed)
		if uerr != nil {
			return ManifestPage{}, uerr
		}
		out = append(out, ManifestBody{Digest: digest, MediaType: r.MediaType, Size: r.Size, TotalSize: r.TotalSize, PushedBy: PrincipalBody{Kind: r.PushedByKind, ID: r.PushedBy.String()},
			PushedAt: r.PushedAt.UTC()})
	}
	return ManifestPage{Items: out, NextCursor: next}, nil
}

func (h *registry) deleteManifestOperation(ctx context.Context, call *api.OrgCall, _ api.None) (api.None, error) {
	repo, err := described(ctx, call)
	if err != nil {
		return api.None{}, err
	}
	digest := call.Path("digest")
	if _, ok := oci.ParseDigest(digest); !ok {
		return api.None{}, apiProblem(errNoManifest())
	}
	if err = lock(ctx, call.Unit, repo.ID); err != nil {
		return api.None{}, apiProblem(err)
	}
	m, err := h.lookUp(ctx, call.Unit, repo.ID, reference{digest: digest})
	if err != nil {
		return api.None{}, apiProblem(err)
	}
	if err = h.removeManifest(ctx, call.Unit, repo.ID, repo.Name, m); err != nil {
		return api.None{}, apiProblem(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

// deleteRepository takes a repository away in one act: from then on nothing shows it and its name is free, and a job removes what
// it held a batch at a time. A blob another repository mounted from it stays there.
func (h *registry) deleteRepository(ctx context.Context, call *api.OrgCall, in DeleteRepositoryBody) (api.None, error) {
	repo, err := described(ctx, call)
	if err != nil {
		return api.None{}, err
	}
	if in.Confirm != repo.Name {
		return api.None{}, api.NewError("unprocessable", "Confirm with the name of the repository, as it is shown.")
	}
	if err = h.remove(ctx, call.Unit, repo.ID, repo.Name); err != nil {
		return api.None{}, apiProblem(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

// remove marks the repository deleted, takes it out of its Project, records it and queues the purge.
func (h *registry) remove(ctx context.Context, u *work.Unit, id uuid.UUID, name string) error {
	if err := lock(ctx, u, id); err != nil {
		return err
	}
	db, org := registrydb.New(u.Tx()), u.Organization()
	manifests, err := db.CountRepositoryManifests(ctx, registrydb.CountRepositoryManifestsParams{OrgID: org, RepositoryID: id})
	if err != nil {
		return err
	}
	if _, err = db.MarkRepositoryDeleted(ctx, registrydb.MarkRepositoryDeletedParams{OrgID: org, ID: id, Now: u.Now()}); err != nil {
		return err
	}
	if err = h.places.RemoveIn(ctx, u, ResourceRepository, id); err != nil {
		return err
	}
	if _, err = h.graph.WriteIn(ctx, u, module.GraphBatch{Removes: []module.GraphRef{repositoryNode(id)}}); err != nil {
		return err
	}
	if err = h.purgeLater(ctx, u); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindRepositoryDeleted, Target: entry.Ref{Kind: targetRepository, ID: id},
		Facts: map[string]any{"repository": name, "manifests": manifests}})
}

func (*registry) listUploads(ctx context.Context, call *api.OrgCall, _ api.None) (UploadPage, error) {
	page, err := call.Page()
	if err != nil {
		return UploadPage{}, err
	}
	after := uuid.Nil
	if len(page.After) > 0 {
		if after, err = uuid.Parse(page.After[0]); err != nil {
			return UploadPage{}, api.ErrCursor
		}
	}
	rows, err := registrydb.New(call.Unit.Tx()).ListOpenUploads(ctx, registrydb.ListOpenUploadsParams{OrgID: call.Unit.Organization(), After: after, PageSize: pageSize(int64(page.Fetch()))})
	if err != nil {
		return UploadPage{}, err
	}
	rows, next, err := api.Paginate(page, rows, func(r registrydb.ListOpenUploadsRow) []string { return []string{r.ID.String()} })
	if err != nil {
		return UploadPage{}, err
	}
	out := make([]UploadBody, 0, len(rows))
	for _, r := range rows {
		out = append(out, UploadBody{ID: r.ID.String(), Repository: r.Repository, StartedBy: PrincipalBody{Kind: r.StartedByKind, ID: r.StartedBy.String()},
			StartedAt: r.CreatedAt.UTC(), MovedAt: r.TouchedAt.UTC()})
	}
	return UploadPage{Items: out, NextCursor: next}, nil
}

// endUpload takes an upload away from its sender. Its object is abandoned once that is committed, so it no longer counts towards
// the uploads the Organization may have open; if that does not happen, blob storage removes it once nobody has written to it for
// its idle time.
func (h *registry) endUpload(ctx context.Context, call *api.OrgCall, _ api.None) (api.None, error) {
	id, err := uuid.Parse(call.Path("upload_id"))
	if err != nil {
		return api.None{}, api.NewError("not_found", "There is no such upload.")
	}
	db, org := registrydb.New(call.Unit.Tx()), call.Unit.Organization()
	row, err := db.GetOpenUpload(ctx, registrydb.GetOpenUploadParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return api.None{}, api.NewError("not_found", "There is no such upload.")
	}
	if err != nil {
		return api.None{}, err
	}
	var object *blob.Upload
	if row.ObjectID != nil {
		switch up, gone := h.blobs.Upload(ctx, call.Unit, *row.ObjectID); {
		case gone == nil:
			object = &up
		case !errors.Is(gone, blob.ErrNotFound):
			return api.None{}, gone
		}
	}
	if _, err = db.EndContent(ctx, registrydb.EndContentParams{OrgID: org, ID: id, Now: call.Unit.Now()}); err != nil {
		return api.None{}, err
	}
	call.SetStatus(204)
	if object != nil {
		api.Later(call.Call, func(ctx context.Context) (any, error) {
			err := object.Abandon(ctx, row.LeaseToken)
			// Its sender may have finished or given it up meanwhile.
			if errors.Is(err, blob.ErrNotFound) || errors.Is(err, blob.ErrNotGrowing) || errors.Is(err, blob.ErrFenced) {
				err = nil
			}
			return api.None{}, err
		})
	}
	return api.None{}, call.Unit.Record(ctx, entry.Entry{Kind: KindUploadEnded, Target: entry.Ref{Kind: targetRepository, ID: row.RepositoryID},
		Facts: map[string]any{"repository": row.Repository}})
}
