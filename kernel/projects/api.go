package projects

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects/internal/projectsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

//go:embed contract.yaml
var contractYAML []byte

// Fragment is the part's fragment of the contract.
func Fragment() contract.Fragment { return contract.Fragment{Name: part, Data: contractYAML} }

// Name is the part's name.
func (*Service) Name() string { return part }

// Contract is the part's fragment of the contract.
func (*Service) Contract() contract.Fragment { return Fragment() }

// Register binds the handlers of the part's operations.
func (s *Service) Register(r *api.Registry) error {
	reads := s.readPermissions()
	return errors.Join(
		api.HandlePart(r, "listProjects", s.listProjects),
		api.HandlePart(r, "createProject", s.createProject),
		api.HandlePart(r, "getProject", s.getProject),
		api.HandlePart(r, "updateProject", s.updateProject),
		api.HandlePart(r, "deleteProject", s.deleteProject),
		api.HandlePart(r, "resolveProjectPath", s.resolveProjectPath),
		api.HandlePart(r, "listProjectResources", s.listProjectResources),
		api.AlsoHolds(r, "listProjectResources", append([]string{"project.manage"}, reads...)...),
		api.HandlePart(r, "moveProjectResource", s.moveProjectResource),
		alsoHolds(r, "moveProjectResource", reads),
		api.HandlePart(r, "moveProjectResources", s.moveProjectResources),
		alsoHolds(r, "moveProjectResources", reads),
		api.HandlePart(r, "getProjectSettings", s.getSettings),
		api.HandlePart(r, "updateProjectSettings", s.updateSettings),
		s.registerVariables(r),
	)
}

// ProjectJSON is a Project in an answer.
type ProjectJSON struct {
	ID        uuid.UUID   `json:"id"`
	Parent    *uuid.UUID  `json:"parent,omitempty"`
	Name      string      `json:"name"`
	Path      string      `json:"path"`
	Depth     int         `json:"depth"`
	Ancestors []uuid.UUID `json:"ancestors"`
	Default   bool        `json:"default"`
	State     string      `json:"state"`
	Frozen    bool        `json:"frozen"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
}

// ProjectPage is a page of Projects.
type ProjectPage struct {
	Items      []ProjectJSON `json:"items"`
	NextCursor *string       `json:"next_cursor,omitempty"`
}

// NewProject is the body of a creation.
type NewProject struct {
	Name   string     `json:"name"`
	Parent *uuid.UUID `json:"parent,omitempty"`
}

// ProjectChange is the body of a change.
type ProjectChange struct {
	Name     *string    `json:"name,omitempty"`
	Parent   *uuid.UUID `json:"parent,omitempty"`
	Top      *bool      `json:"top,omitempty"`
	Archived *bool      `json:"archived,omitempty"`
}

// SettingsJSON is the Organization's settings in an answer.
type SettingsJSON struct {
	MaxDepth     int  `json:"max_depth"`
	DepthCeiling int  `json:"depth_ceiling"`
	AllowPublic  bool `json:"allow_public"`
}

// SettingsChange is the body of a change of the settings.
type SettingsChange struct {
	MaxDepth    int  `json:"max_depth"`
	AllowPublic bool `json:"allow_public"`
}

func projectJSON(p Project) ProjectJSON {
	out := ProjectJSON{ID: p.ID, Name: p.Name, Path: p.Path, Depth: p.Depth, Ancestors: p.Ancestors, Default: p.Default, State: p.State,
		Frozen: p.Frozen, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
	if p.Parent != uuid.Nil {
		parent := p.Parent
		out.Parent = &parent
	}
	return out
}

// etag is the ETag of a version of a Project.
func etag(p Project) string {
	return api.ETagOf("project", p.ID.String(), strconv.FormatInt(p.Version, 10))
}

// settingsETag is the ETag of a version of the settings.
func settingsETag(st Settings) string {
	return api.ETagOf("project-settings", strconv.FormatInt(st.Version, 10))
}

// saysItself is the answer of an error that carries its own: one of the API's, or a refused variable with the reason.
func saysItself(err error) error {
	var known *api.Error
	var variable *refusedVariable
	switch {
	case errors.As(err, &known):
		return err
	case errors.As(err, &variable):
		return api.NewError("unprocessable", variable.why)
	}
	return nil
}

// answer turns an error of the part into the API's; nothing of another Organization is told.
func answer(err error) error {
	if told := saysItself(err); told != nil {
		return told
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return api.NewError("not_found", "There is no such Project.")
	case errors.Is(err, ErrTaken):
		return api.NewError("already_exists", "Another Project has the path.")
	case errors.Is(err, ErrName):
		return api.NewError("unprocessable", "The name or the path is not in the grammar: lower-case letters, digits and dashes, joined by slashes.")
	case errors.Is(err, ErrDepth):
		return api.NewError("unprocessable", "The Project would nest deeper than the Organization allows.").WithCause(err)
	case errors.Is(err, ErrCycle):
		return api.NewError("unprocessable", "A Project cannot be moved below itself.")
	case errors.Is(err, ErrSetting), errors.Is(err, ErrVisibility):
		return api.NewError("unprocessable", "The setting is outside what the installation allows.")
	case errors.Is(err, ErrLimit):
		return api.NewError("project_limit", "The change is past a limit of Projects.").WithCause(err)
	case errors.Is(err, ErrNotEmpty):
		return api.NewError("project_not_empty", "The Project holds a resource or a Project. A repository or a pipeline in the trash counts, though lists leave it out: restore it and move it, or remove it for good.")
	case errors.Is(err, ErrArchived):
		return api.NewError("project_archived", "The Project, or one above it, is archived.")
	case errors.Is(err, ErrDefault):
		return api.NewError("default_project", "The default Project cannot be deleted, archived or moved below another.")
	case errors.Is(err, ErrVersion):
		return api.NewError("precondition_failed", "The Project changed since it was read. Read it again.")
	case errors.Is(err, ErrVariableLocked):
		return api.NewError("variable_locked", "The Organization locked the variable.")
	}
	return err
}

func (s *Service) listProjects(ctx context.Context, call *api.PartCall, _ api.None) (ProjectPage, error) {
	page, err := call.Page()
	if err != nil {
		return ProjectPage{}, err
	}
	after := ""
	if len(page.After) == 1 {
		after = page.After[0]
	}
	parentText, hasParent := call.Query("parent")
	prefix, hasPrefix := call.Query("prefix")
	var rows []Project
	switch {
	case hasParent && hasPrefix:
		return ProjectPage{}, api.NewError("unprocessable", "Ask for the children of a Project or for a prefix, not both.")
	case hasPrefix:
		rows, err = s.Search(ctx, call.Tx, call.Scope, prefix, after, int(page.Fetch()))
	default:
		parent := uuid.Nil
		if hasParent {
			if parent, err = uuid.Parse(parentText); err != nil {
				return ProjectPage{}, answer(ErrNotFound)
			}
		}
		rows, err = s.Children(ctx, call.Tx, call.Scope, parent, after, int(page.Fetch()))
	}
	if err != nil {
		return ProjectPage{}, answer(err)
	}
	items, next, err := api.Paginate(page, rows, func(p Project) []string { return []string{p.Path} })
	if err != nil {
		return ProjectPage{}, err
	}
	out := ProjectPage{Items: make([]ProjectJSON, 0, len(items)), NextCursor: next}
	for _, p := range items {
		out.Items = append(out.Items, projectJSON(p))
	}
	return out, nil
}

func (s *Service) createProject(ctx context.Context, call *api.PartCall, in NewProject) (ProjectJSON, error) {
	parent := uuid.Nil
	if in.Parent != nil {
		parent = *in.Parent
	}
	p, err := s.Create(ctx, call.Tx, call.Scope, parent, in.Name)
	if err != nil {
		return ProjectJSON{}, answer(err)
	}
	call.SetStatus(201)
	call.SetETag(etag(p))
	call.SetLocation("/v1/organizations/" + call.Scope.Organization().Slug() + "/projects/" + p.ID.String())
	return projectJSON(p), nil
}

// projectOf reads the id of the route.
func projectOf(call *api.PartCall) (uuid.UUID, error) {
	id, err := uuid.Parse(call.Path("project"))
	if err != nil {
		return uuid.Nil, answer(ErrNotFound)
	}
	return id, nil
}

func (s *Service) getProject(ctx context.Context, call *api.PartCall, _ api.None) (ProjectJSON, error) {
	id, err := projectOf(call)
	if err != nil {
		return ProjectJSON{}, err
	}
	p, err := s.Get(ctx, call.Tx, call.Scope, id)
	if err != nil {
		return ProjectJSON{}, answer(err)
	}
	call.SetETag(etag(p))
	return projectJSON(p), nil
}

func (s *Service) updateProject(ctx context.Context, call *api.PartCall, in ProjectChange) (ProjectJSON, error) {
	id, err := projectOf(call)
	if err != nil {
		return ProjectJSON{}, err
	}
	c := Change{Name: in.Name, Archived: in.Archived, Parent: in.Parent}
	switch {
	case in.Top != nil && in.Parent != nil:
		return ProjectJSON{}, api.NewError("unprocessable", "Name a new parent or move to the top, not both.")
	case in.Top != nil && *in.Top:
		top := uuid.Nil
		c.Parent = &top
	}
	p, err := s.Update(ctx, call.Tx, call.Scope, id, c, func(cur Project) error { return call.CheckIfMatch(etag(cur)) })
	if err != nil {
		return ProjectJSON{}, answer(err)
	}
	call.SetETag(etag(p))
	return projectJSON(p), nil
}

func (s *Service) deleteProject(ctx context.Context, call *api.PartCall, _ api.None) (api.None, error) {
	id, err := projectOf(call)
	if err != nil {
		return api.None{}, err
	}
	recursive := false
	if v, ok := call.Query("recursive"); ok {
		recursive = v == "true"
	}
	if _, err = s.Delete(ctx, call.Tx, call.Scope, id, recursive, func(cur Project) error { return call.CheckIfMatch(etag(cur)) }); err != nil {
		return api.None{}, answer(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

func (s *Service) resolveProjectPath(ctx context.Context, call *api.PartCall, _ api.None) (ProjectJSON, error) {
	path, _ := call.Query("path")
	p, err := s.Resolve(ctx, call.Tx, call.Scope, path)
	if err != nil {
		return ProjectJSON{}, answer(err)
	}
	call.SetETag(etag(p))
	return projectJSON(p), nil
}

func (s *Service) settingsJSON(st Settings) SettingsJSON {
	return SettingsJSON{MaxDepth: st.MaxDepth, DepthCeiling: s.lim.DepthCeiling, AllowPublic: st.AllowPublic}
}

func (s *Service) getSettings(ctx context.Context, call *api.PartCall, _ api.None) (SettingsJSON, error) {
	st, err := s.Settings(ctx, call.Tx, call.Scope)
	if err != nil {
		return SettingsJSON{}, answer(err)
	}
	call.SetETag(settingsETag(st))
	return s.settingsJSON(st), nil
}

func (s *Service) updateSettings(ctx context.Context, call *api.PartCall, in SettingsChange) (SettingsJSON, error) {
	cur, err := s.Settings(ctx, call.Tx, call.Scope)
	if err != nil {
		return SettingsJSON{}, answer(err)
	}
	if err = call.CheckIfMatch(settingsETag(cur)); err != nil {
		return SettingsJSON{}, err
	}
	st, err := s.SetSettings(ctx, call.Tx, call.Scope, Settings{MaxDepth: in.MaxDepth, AllowPublic: in.AllowPublic, Version: cur.Version}, nil)
	if err != nil {
		return SettingsJSON{}, answer(err)
	}
	call.SetETag(settingsETag(st))
	return s.settingsJSON(st), nil
}

// ResourceJSON is a resource of a Project in an answer.
type ResourceJSON struct {
	Kind     string    `json:"kind"`
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name,omitempty"`
	PlacedAt time.Time `json:"placed_at"`
}

// ResourcePage is a page of the resources of a Project.
type ResourcePage struct {
	Items      []ResourceJSON `json:"items"`
	NextCursor *string        `json:"next_cursor,omitempty"`
}

// ResourcesMove is the body of a move of several resources.
type ResourcesMove struct {
	Resources []uuid.UUID `json:"resources"`
	To        uuid.UUID   `json:"to"`
}

// ResourcesMoved are the resources of a move of several, as they are now.
type ResourcesMoved struct {
	Items []ResourceJSON `json:"items"`
}

// ResourceMove is the body of a move of a resource.
type ResourceMove struct {
	To uuid.UUID `json:"to"`
}

// resourcesJSON are the resources as an answer says them, each with the name its module gave it in the graph when there is one, the
// names read together.
func (s *Service) resourcesJSON(ctx context.Context, call *api.PartCall, rs []Resource) ([]ResourceJSON, error) {
	names, err := s.namesOf(ctx, call.Tx, call.Scope, rs)
	if err != nil {
		return nil, err
	}
	out := make([]ResourceJSON, 0, len(rs))
	for _, r := range rs {
		out = append(out, ResourceJSON{Kind: r.Kind, ID: r.ID, Name: names[r.ID], PlacedAt: r.UpdatedAt})
	}
	return out, nil
}

func (s *Service) listProjectResources(ctx context.Context, call *api.PartCall, _ api.None) (ResourcePage, error) {
	project, err := projectOf(call)
	if err != nil {
		return ResourcePage{}, err
	}
	page, err := call.Page()
	if err != nil {
		return ResourcePage{}, err
	}
	if _, err = s.Get(ctx, call.Tx, call.Scope, project); err != nil {
		return ResourcePage{}, answer(err)
	}
	kind, _ := call.Query("kind")
	afterKind, after := "", uuid.Nil
	if len(page.After) == 2 {
		afterKind = page.After[0]
		if after, err = uuid.Parse(page.After[1]); err != nil {
			return ResourcePage{}, api.ErrCursor
		}
	}
	// Who is shown a private resource is heldFor's to say: whoever may read its kind. Per-resource grants will refine this.
	manage := api.Holds(call.Call, "project.manage")
	rows, err := s.heldFor(ctx, call, project, kind, afterKind, after, int(page.Fetch()), manage)
	if err != nil {
		return ResourcePage{}, answer(err)
	}
	items, next, err := api.Paginate(page, rows, func(r Resource) []string { return []string{r.Kind, r.ID.String()} })
	if err != nil {
		return ResourcePage{}, err
	}
	shown, err := s.resourcesJSON(ctx, call, items)
	if err != nil {
		return ResourcePage{}, err
	}
	out := ResourcePage{Items: shown, NextCursor: next}
	return out, nil
}

func (s *Service) moveProjectResource(ctx context.Context, call *api.PartCall, in ResourceMove) (ResourceJSON, error) {
	from, err := projectOf(call)
	if err != nil {
		return ResourceJSON{}, err
	}
	id, err := uuid.Parse(call.Path("resource"))
	if err != nil {
		return ResourceJSON{}, answer(ErrNotFound)
	}
	r, err := s.moveReadable(ctx, call, from, id, in.To)
	if err != nil {
		return ResourceJSON{}, err
	}
	shown, err := s.resourcesJSON(ctx, call, []Resource{r})
	if err != nil {
		return ResourceJSON{}, err
	}
	return shown[0], nil
}

func (s *Service) moveProjectResources(ctx context.Context, call *api.PartCall, in ResourcesMove) (ResourcesMoved, error) {
	from, err := projectOf(call)
	if err != nil {
		return ResourcesMoved{}, err
	}
	ids, err := moveOrder(ctx, call, in.Resources)
	if err != nil {
		return ResourcesMoved{}, err
	}
	moved := make([]Resource, 0, len(ids))
	for _, id := range ids {
		// One that is there already, such as a pipeline taken along by its repository just now, is left as it is.
		r, gerr := s.Resource(ctx, call.Tx, call.Scope, id)
		if gerr == nil && r.Project == in.To && s.readable(call, r.Kind) {
			moved = append(moved, r)
			continue
		}
		if r, err = s.moveReadable(ctx, call, from, id, in.To); err != nil {
			return ResourcesMoved{}, err
		}
		moved = append(moved, r)
	}
	shown, err := s.resourcesJSON(ctx, call, moved)
	if err != nil {
		return ResourcesMoved{}, err
	}
	return ResourcesMoved{Items: shown}, nil
}

// moveOrder is the order a move of several is made in: those that follow nothing first, each group in the order of the ids. A
// resource that follows another and is moved before it would be put elsewhere than the one it follows, and stop following; and one
// order for every move keeps two moves of the same resources from waiting for each other.
func moveOrder(ctx context.Context, call *api.PartCall, resources []uuid.UUID) ([]uuid.UUID, error) {
	ids := slices.Clone(resources)
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	ids = slices.Compact(ids)
	q, org := projectsdb.New(call.Tx), call.Scope.Organization().ID()
	leaders, followers := make([]uuid.UUID, 0, len(ids)), []uuid.UUID{}
	for _, id := range ids {
		f, err := q.GetFollows(ctx, projectsdb.GetFollowsParams{OrgID: org, ID: id})
		switch {
		case tenancy.IsNoRows(err), err == nil && f.FollowsID == nil:
			leaders = append(leaders, id) // one that is not there is refused by its own move
		case err != nil:
			return nil, err
		default:
			followers = append(followers, id)
		}
	}
	return append(leaders, followers...), nil
}

// moveReadable moves a resource of a kind the caller may read from one Project to another, and answers what the API says.
func (s *Service) moveReadable(ctx context.Context, call *api.PartCall, from, id, to uuid.UUID) (Resource, error) {
	held, err := s.Resource(ctx, call.Tx, call.Scope, id)
	if err != nil {
		return Resource{}, answer(err)
	}
	if !s.readable(call, held.Kind) {
		return Resource{}, answer(ErrNotFound)
	}
	r, err := s.MoveResourceOf(ctx, call.Tx, call.Scope, from, id, to)
	switch {
	case errors.Is(err, graph.ErrNoNode):
		return Resource{}, api.NewError("unprocessable", "The resource has no node in the software graph, so it cannot be moved: its module has not written it.").WithCause(err)
	case errors.Is(err, graph.ErrTooManySpans):
		return Resource{}, api.NewError("conflict", "The resource has been moved between these Projects too many times to move again. Nothing changed.").WithCause(err)
	case errors.Is(err, ErrTooManyFollowers):
		return Resource{}, api.NewError("conflict", "Too many resources follow this one to move them together. Nothing changed.").WithCause(err)
	case err != nil:
		return Resource{}, answer(err)
	}
	return r, nil
}
