package pipelines

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
)

// handlers are the module's handlers of the API: they decode, ask the records, and show what comes back.
type handlers struct {
	*Records
	*Flights
	check checker
	// covered reads what patterns cover in a repository; nil where the server has no Git part.
	covered CoveredFunc
}

// PipelineBody is a pipeline as the API shows it. The credential is a reference, present only when one is set.
type PipelineBody struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	RepositoryURL  string          `json:"repository_url"`
	Credential     *keys.SecretRef `json:"credential,omitempty"`
	DefaultBranch  string          `json:"default_branch"`
	DefinitionPath string          `json:"definition_path"`
	Settings       json.RawMessage `json:"settings"`
	PoolID         string          `json:"pool_id,omitempty"`
	RepositoryID   string          `json:"repository_id,omitempty"`
	SecretRefs     []string        `json:"secret_refs,omitempty"`
	// CredentialCleared is true in the answer of the change that took the credential off, because the pipeline now reads from elsewhere.
	CredentialCleared bool      `json:"credential_cleared,omitempty"`
	Archived          bool      `json:"archived"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
	// Can says what the caller may do with the pipeline, so a page can hide or explain an action before it is refused. It is absent
	// from the answers of the trash, which is not the caller's to run.
	Can *CanBody `json:"can,omitempty"`
	// SecretRefsCover is what the refs that were just named for the secrets cover: in the answer of pipelinesSetSecretRefs alone.
	SecretRefsCover *SecretRefsCover `json:"secret_refs_cover,omitempty"`
}

// CanBody is what the caller may do with a pipeline, decided as the operation that does it is.
type CanBody struct {
	// Run is true when the caller may start a Flight of the pipeline: they hold pipelines.run and the pipeline is not archived.
	Run bool `json:"run"`
}

// TrashedBody is a pipeline of the trash as the API shows it.
type TrashedBody struct {
	PipelineBody
	TrashedAt time.Time `json:"trashed_at"`
	// Purging is true while the pipeline is being removed for good: a job removes what it holds, and a purge of it again queues the job
	// again, for a removal that gave up.
	Purging bool `json:"purging"`
	// ETag is the version read, for the If-Match of a restore or a purge of it.
	ETag string `json:"etag"`
}

// PipelinePage is a page of live pipelines.
type PipelinePage struct {
	Items      []PipelineBody `json:"items"`
	NextCursor *string        `json:"next_cursor,omitempty"`
}

// TrashPage is a page of the trash.
type TrashPage struct {
	Items      []TrashedBody `json:"items"`
	NextCursor *string       `json:"next_cursor,omitempty"`
}

// NewPipelineBody is the body of pipelinesCreatePipeline.
type NewPipelineBody struct {
	Name           string          `json:"name"`
	RepositoryURL  string          `json:"repository_url"`
	Credential     *keys.SecretRef `json:"credential,omitempty"`
	DefaultBranch  string          `json:"default_branch,omitempty"`
	DefinitionPath string          `json:"definition_path,omitempty"`
	Settings       json.RawMessage `json:"settings,omitempty"`
	PoolID         string          `json:"pool_id,omitempty"`
	// RepositoryID is the id of the hosted repository whose pushes start the pipeline.
	RepositoryID string `json:"repository_id,omitempty"`
	// Project is the id of the Project it is made in.
	Project string `json:"project,omitempty"`
}

// ChangeBody is the body of pipelinesUpdatePipeline. The credential and the refs secrets may be used on are changed by routes of their own.
type ChangeBody struct {
	RepositoryURL  *string         `json:"repository_url,omitempty"`
	DefaultBranch  *string         `json:"default_branch,omitempty"`
	DefinitionPath *string         `json:"definition_path,omitempty"`
	Settings       json.RawMessage `json:"settings,omitempty"`
	// PoolID names the pool of Stations that run the Flights; an empty string clears it.
	PoolID *string `json:"pool_id,omitempty"`
	// RepositoryID links the pipeline to a hosted repository; an empty string removes the link.
	RepositoryID *string `json:"repository_id,omitempty"`
}

// RestoreBody is the body of pipelinesRestorePipeline; a restore is under the name the pipeline had.
type RestoreBody struct{}

// PurgeBody is the body of pipelinesPurgePipeline.
type PurgeBody struct {
	Confirm string `json:"confirm"`
}

func bodyOf(p Pipeline) PipelineBody {
	out := PipelineBody{
		ID: p.ID.String(), Name: p.Name, RepositoryURL: p.RepositoryURL, DefaultBranch: p.DefaultBranch,
		DefinitionPath: p.DefinitionPath, Settings: p.Settings, SecretRefs: p.SecretRefs, Archived: p.Archived, CreatedAt: p.CreatedAt.UTC(), UpdatedAt: p.UpdatedAt.UTC(),
	}
	if p.PoolID != uuid.Nil {
		out.PoolID = p.PoolID.String()
	}
	if p.RepositoryID != uuid.Nil {
		out.RepositoryID = p.RepositoryID.String()
	}
	if p.Credential != (keys.SecretRef{}) {
		ref := p.Credential
		out.Credential = &ref
	}
	return out
}

// operationStartFlight is the operation that does what can.run speaks of. The operations that answer a pipeline declare that they ask
// about it (api.AlsoAsks, in Start), so the server asks before their unit opens.
const operationStartFlight = "pipelinesStartFlight"

// pipelineBody is a live pipeline as the caller is shown it: with what the caller may do with it.
func pipelineBody(call *api.OrgCall, p Pipeline) PipelineBody {
	return withCan(bodyOf(p), p, mayRun(call))
}

// mayRun says whether the caller could start a Flight, decided as the start would be.
func mayRun(call *api.OrgCall) bool { return api.May(call.Call, operationStartFlight) }

func withCan(b PipelineBody, p Pipeline, mayRun bool) PipelineBody {
	b.Can = &CanBody{Run: mayRun && !p.Archived}
	return b
}

func trashedOf(p Pipeline) TrashedBody {
	out := TrashedBody{PipelineBody: bodyOf(p), ETag: etagOf(p), Purging: p.Purging}
	if p.TrashedAt != nil {
		out.TrashedAt = p.TrashedAt.UTC()
	}
	return out
}

// etagOf is the version of a pipeline as the API names it.
func etagOf(p Pipeline) string { return api.ETagOf(p.ID.String(), strconv.FormatInt(p.Version, 10)) }

// problem turns the module's errors into the API's; any other error is the framework's to map.
func problem(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return api.NewError("not_found", "There is no such pipeline.")
	case errors.Is(err, ErrNeedsCredentials):
		return api.NewError("forbidden", "A person who holds pipelines.credentials must do this, and an agent may not: the pipeline would come to a secret, by a credential it names or by the grants of a repository.")
	case errors.Is(err, ErrNotAllowedInProject):
		return api.NewError("forbidden", "Making a pipeline in a Project you name takes the permission project.place.")
	case errors.Is(err, projects.ErrArchived):
		return api.NewError("conflict", "The Project, or one above it, is archived.")
	case errors.Is(err, ErrNoRepository):
		return api.NewError("not_found", "There is no such repository.")
	case errors.Is(err, ErrTaken):
		return api.NewError("already_exists", sentence(err))
	case errors.Is(err, ErrOpenFlights):
		return api.NewError("conflict", sentence(err))
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrConfirm), errors.Is(err, ErrLimit):
		return api.NewError("unprocessable", sentence(err))
	case errors.Is(err, ErrVersion):
		return api.NewError("precondition_failed", "The pipeline changed since it was read. Read it again.")
	}
	return err
}

// sentence is the detail of a refusal of the module, which says what is wrong in words.
func sentence(err error) string {
	if errors.Is(err, ErrConfirm) {
		return "Type the name of the pipeline to remove it for good."
	}
	return detailOf(err) + "."
}

func (h *handlers) listPipelines(ctx context.Context, call *api.OrgCall, _ api.None) (PipelinePage, error) {
	page, err := call.Page()
	if err != nil {
		return PipelinePage{}, err
	}
	var after []byte
	if len(page.After) > 0 {
		after = []byte(page.After[0])
	}
	rows, err := h.List(ctx, call.Unit, after, page.Fetch())
	if err != nil {
		return PipelinePage{}, problem(err)
	}
	rows, next, err := api.Paginate(page, rows, func(p Pipeline) []string { return []string{strings.ToLower(p.Name)} })
	may := mayRun(call)
	out := PipelinePage{Items: make([]PipelineBody, 0, len(rows)), NextCursor: next}
	for _, p := range rows {
		out.Items = append(out.Items, withCan(bodyOf(p), p, may))
	}
	return out, err
}

func (h *handlers) createPipeline(ctx context.Context, call *api.OrgCall, in NewPipelineBody) (PipelineBody, error) {
	pool, err := parsePool(in.PoolID)
	if err != nil {
		return PipelineBody{}, problem(err)
	}
	repository, err := parseRepository(in.RepositoryID)
	if err != nil {
		return PipelineBody{}, problem(err)
	}
	project := uuid.Nil
	if in.Project != "" {
		if project, err = uuid.Parse(in.Project); err != nil {
			return PipelineBody{}, problem(refuse(ErrInvalid, "a Project is named by its id"))
		}
	}
	p, err := h.Create(ctx, call.Unit, NewPipeline{
		Name: in.Name, RepositoryURL: in.RepositoryURL, Credential: credentialOfBody(in.Credential), DefaultBranch: in.DefaultBranch,
		DefinitionPath: in.DefinitionPath, Settings: in.Settings, PoolID: pool, RepositoryID: repository, Project: project, Proof: besides(call),
	})
	if err != nil {
		return PipelineBody{}, problem(err)
	}
	call.SetStatus(201)
	call.SetETag(etagOf(p))
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/pipelines/" + p.Name)
	return pipelineBody(call, p), nil
}

// parsePool reads the pool a body names: the nil id for none, and a refusal for text that is not an id.
func parsePool(s string) (uuid.UUID, error) {
	if s == "" {
		return uuid.Nil, nil
	}
	id, err := uuid.Parse(s)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, refuse(ErrInvalid, "the pool is the id of a pool of Stations")
	}
	return id, nil
}

// parseRepository reads the id of a hosted repository; empty is none.
func parseRepository(s string) (uuid.UUID, error) {
	if s == "" {
		return uuid.Nil, nil
	}
	id, err := uuid.Parse(s)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, refuse(ErrInvalid, "the repository is the id of a hosted repository")
	}
	return id, nil
}

// credentialOfBody is the reference the body names, empty when it names none.
func credentialOfBody(ref *keys.SecretRef) keys.SecretRef {
	if ref == nil {
		return keys.SecretRef{}
	}
	return *ref
}

// current finds the pipeline of the route and checks If-Match against its version.
func (h *handlers) current(ctx context.Context, call *api.OrgCall) (Pipeline, error) {
	p, err := h.Find(ctx, call.Unit, call.Path("pipeline"))
	if err != nil {
		return Pipeline{}, problem(err)
	}
	return p, call.CheckIfMatch(etagOf(p))
}

func (h *handlers) getPipeline(ctx context.Context, call *api.OrgCall, _ api.None) (PipelineBody, error) {
	p, err := h.Find(ctx, call.Unit, call.Path("pipeline"))
	if err != nil {
		return PipelineBody{}, problem(err)
	}
	call.SetETag(etagOf(p))
	return pipelineBody(call, p), nil
}

func (h *handlers) updatePipeline(ctx context.Context, call *api.OrgCall, in ChangeBody) (PipelineBody, error) {
	p, err := h.current(ctx, call)
	if err != nil {
		return PipelineBody{}, err
	}
	c := Change{RepositoryURL: in.RepositoryURL, DefaultBranch: in.DefaultBranch, DefinitionPath: in.DefinitionPath, Settings: in.Settings, Proof: besides(call)}
	if in.PoolID != nil {
		pool, perr := parsePool(*in.PoolID)
		if perr != nil {
			return PipelineBody{}, problem(perr)
		}
		c.PoolID = &pool
	}
	if in.RepositoryID != nil {
		repository, perr := parseRepository(*in.RepositoryID)
		if perr != nil {
			return PipelineBody{}, problem(perr)
		}
		c.RepositoryID = &repository
	}
	named := p.Credential != (keys.SecretRef{})
	p, err = h.Update(ctx, call.Unit, p.ID, p.Version, c)
	if err != nil {
		return PipelineBody{}, problem(err)
	}
	call.SetETag(etagOf(p))
	body := pipelineBody(call, p)
	body.CredentialCleared = named && body.Credential == nil
	return body, nil
}

// setArchived is the change of the archive mark of the pipeline of the route.
func (h *handlers) setArchived(ctx context.Context, call *api.OrgCall, archived bool) (PipelineBody, error) {
	p, err := h.current(ctx, call)
	if err != nil {
		return PipelineBody{}, err
	}
	p, err = h.Update(ctx, call.Unit, p.ID, p.Version, Change{Archived: &archived})
	if err != nil {
		return PipelineBody{}, problem(err)
	}
	call.SetETag(etagOf(p))
	return pipelineBody(call, p), nil
}

func (h *handlers) archivePipeline(ctx context.Context, call *api.OrgCall, _ api.None) (PipelineBody, error) {
	return h.setArchived(ctx, call, true)
}

func (h *handlers) unarchivePipeline(ctx context.Context, call *api.OrgCall, _ api.None) (PipelineBody, error) {
	return h.setArchived(ctx, call, false)
}

func (h *handlers) trashPipeline(ctx context.Context, call *api.OrgCall, _ api.None) (TrashedBody, error) {
	p, err := h.current(ctx, call)
	if err != nil {
		return TrashedBody{}, err
	}
	p, err = h.Trash(ctx, call.Unit, p.ID, p.Version)
	if err != nil {
		return TrashedBody{}, problem(err)
	}
	call.SetETag(etagOf(p))
	return trashedOf(p), nil
}

// trashID is the id of the pipeline of a route of the trash; the contract holds it to the form of a uuid.
func trashID(call *api.OrgCall) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path("pipeline_id"))
	if err != nil {
		return uuid.Nil, problem(ErrNotFound)
	}
	return id, nil
}

// currentTrashed is the pipeline of the trash a restore or a purge names, when If-Match holds the ETag of its version.
func (h *handlers) currentTrashed(ctx context.Context, call *api.OrgCall, id uuid.UUID) (Pipeline, error) {
	p, err := h.FindTrashed(ctx, call.Unit, id)
	if err != nil {
		return Pipeline{}, problem(err)
	}
	return p, call.CheckIfMatch(etagOf(p))
}

func (h *handlers) restorePipeline(ctx context.Context, call *api.OrgCall, _ RestoreBody) (PipelineBody, error) {
	id, err := trashID(call)
	if err != nil {
		return PipelineBody{}, err
	}
	p, err := h.currentTrashed(ctx, call, id)
	if err != nil {
		return PipelineBody{}, err
	}
	p, err = h.Restore(ctx, call.Unit, id, p.Version)
	if err != nil {
		return PipelineBody{}, problem(err)
	}
	call.SetETag(etagOf(p))
	return pipelineBody(call, p), nil
}

func (h *handlers) purgePipeline(ctx context.Context, call *api.OrgCall, in PurgeBody) (api.None, error) {
	id, err := trashID(call)
	if err != nil {
		return api.None{}, err
	}
	p, err := h.currentTrashed(ctx, call, id)
	if err != nil {
		return api.None{}, err
	}
	if err = h.Purge(ctx, call.Unit, id, p.Version, in.Confirm); err != nil {
		return api.None{}, problem(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

func (h *handlers) listTrash(ctx context.Context, call *api.OrgCall, _ api.None) (TrashPage, error) {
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
	rows, next, err := api.Paginate(page, rows, func(p Pipeline) []string { return []string{p.ID.String()} })
	out := TrashPage{Items: make([]TrashedBody, 0, len(rows)), NextCursor: next}
	for _, p := range rows {
		out.Items = append(out.Items, trashedOf(p))
	}
	return out, err
}

// SecretRefsBody is the body of pipelinesSetSecretRefs: the patterns on full ref names the pipeline's secrets may be used on besides the
// default branch of its repository; an empty list means the default branch only.
type SecretRefsBody struct {
	// RepositoryURL is the address the one who decides saw (asSeen).
	RepositoryURL string   `json:"repository_url"`
	Refs          []string `json:"refs"`
}

// CredentialBody is the body of pipelinesSetCredential: the reference to the credential that clones the repository; an empty object clears it.
type CredentialBody struct {
	// RepositoryURL is the address the one who decides saw (asSeen).
	RepositoryURL string         `json:"repository_url"`
	Credential    keys.SecretRef `json:"credential"`
}

// setCredential is the change of the credential reference that clones the repository, a decision like setSecretRefs.
func (h *handlers) setCredential(ctx context.Context, call *api.OrgCall, in CredentialBody) (PipelineBody, error) {
	p, err := h.asSeen(ctx, call, in.RepositoryURL)
	if err != nil {
		return PipelineBody{}, err
	}
	proof := func() error {
		return call.FreshPasskeyFor(stepUpWithin, "", in.Credential.Store, in.Credential.Key)
	}
	p, err = h.Update(ctx, call.Unit, p.ID, p.Version, Change{Credential: &in.Credential, Proof: proof})
	if err != nil {
		return PipelineBody{}, problem(err)
	}
	call.SetETag(etagOf(p))
	return pipelineBody(call, p), nil
}

// stepUpWithin is how old the passkey of a decision about secrets may be, as the contract says of these operations.
const stepUpWithin = 5 * time.Minute

// fresh asks for the passkey of whoever decides about the secrets of a pipeline.
func fresh(call *api.OrgCall) Proof {
	return func() error { return api.FreshPasskey(call.Call, stepUpWithin) }
}

// besides asks for the passkey of whoever makes or changes a pipeline that comes to a secret by it, as the operations made for that ask. It
// says how to go on without one, since a token never has one.
func besides(call *api.OrgCall) Proof {
	return func() error {
		if fresh(call)() == nil {
			return nil
		}
		return api.NewError("step_up_required", "This brings the pipeline to a secret, by a credential it names, by another file the credential would read or by the grants of a repository, so it needs a passkey of the last five minutes; a token and a sign-in through an identity provider are not enough. If you have no passkey yet, add one first. Or leave the credential, or the link to the repository, out: a person adds it afterwards.")
	}
}

// asSeen is the pipeline of the route, if it is at the version and reads from the address the one who gives it a secret saw: whoever may
// change where the pipeline reads from, an agent among them, does not so choose where a secret goes that a person gives afterwards.
func (h *handlers) asSeen(ctx context.Context, call *api.OrgCall, seen string) (Pipeline, error) {
	p, err := h.Find(ctx, call.Unit, call.Path("pipeline"))
	if err != nil {
		return Pipeline{}, problem(err)
	}
	if err = call.CheckIfMatch(etagOf(p)); err != nil {
		return Pipeline{}, err
	}
	if seen != p.RepositoryURL {
		return Pipeline{}, api.NewError("conflict", "The pipeline reads from another address than the one you were shown. Nothing was changed. Look at the pipeline again, and decide for the address it reads from now.")
	}
	return p, nil
}
