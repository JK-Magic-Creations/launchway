package projects

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/projects/internal/projectsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Settings are an Organization's settings of its Projects.
type Settings struct {
	// MaxDepth is how deep its Projects may nest, at most the installation's ceiling. Lowering it keeps the Projects that are
	// deeper already and refuses what would go deeper still.
	MaxDepth int
	// AllowPublic lets a resource be public (readable by anyone). Off, a public resource is read as visible to the Organization.
	AllowPublic bool
	// Version grows with every change; zero while the Organization has set nothing. A change is made only from the current one.
	Version   int64
	UpdatedAt time.Time
}

// Settings returns the Organization's settings, the installation's defaults where it set none.
func (s *Service) Settings(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (Settings, error) {
	return s.settings(ctx, projectsdb.New(tx), scope.Organization().ID())
}

// SetSettings changes the Organization's settings from the version next names (zero when it has set none). check, when not nil,
// is given the settings as they are before anything changes and refuses the change by returning an error.
func (s *Service) SetSettings(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, next Settings, check func(Settings) error) (Settings, error) {
	if next.MaxDepth < 1 || next.MaxDepth > s.lim.DepthCeiling {
		return Settings{}, ErrSetting
	}
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	cur, err := s.settings(ctx, q, org)
	if err != nil {
		return Settings{}, err
	}
	if check != nil {
		if err = check(cur); err != nil {
			return Settings{}, err
		}
	}
	if next.Version != cur.Version {
		return Settings{}, ErrVersion
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Settings{}, err
	}
	n, err := q.UpsertSettings(ctx, projectsdb.UpsertSettingsParams{OrgID: org, ID: id, MaxDepth: clamp16(next.MaxDepth), AllowPublic: next.AllowPublic, Now: s.now(), Version: cur.Version})
	if err != nil {
		return Settings{}, err
	}
	if n == 0 {
		return Settings{}, ErrVersion
	}
	out := Settings{MaxDepth: next.MaxDepth, AllowPublic: next.AllowPublic, Version: cur.Version + 1, UpdatedAt: s.now()}
	facts := map[string]any{"max_depth": int64(next.MaxDepth), "from_max_depth": int64(cur.MaxDepth), "allow_public": next.AllowPublic}
	return out, s.record(ctx, tx, scope, KindSettingsChanged, entry.Ref{Kind: "projects.settings", ID: org}, facts)
}

// Resource is a resource of a module as the register keeps it.
type Resource struct {
	// ID is the module's own id of the resource.
	ID uuid.UUID
	// Kind is the full kind: the module's name, a dot and the kind's name.
	Kind string
	// Project is the Project the resource lives in, its home.
	Project    uuid.UUID
	Visibility string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func resource(r projectsdb.GetResourceRow) Resource {
	return Resource{ID: r.ID, Kind: r.KindName, Project: r.ProjectID, Visibility: r.Visibility, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()}
}

// validVisibility says whether v is one of the three.
func validVisibility(v string) bool {
	return v == VisibilityPrivate || v == VisibilityOrganization || v == VisibilityPublic
}

// visible checks a visibility against the Organization's settings.
func (s *Service) visible(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, v string) error {
	if !validVisibility(v) {
		return ErrVisibility
	}
	if v != VisibilityPublic {
		return nil
	}
	st, err := s.settings(ctx, q, org)
	if err != nil {
		return err
	}
	if !st.AllowPublic {
		return ErrVisibility
	}
	return nil
}

// home reads the Project a resource is placed in or moved to and locks it and those above it against an archive, a move or a
// deletion until the transaction ends: the placement commits into a Project that is there and not frozen.
//
// It answers the Project as the graph's node holds it, so that a placement writes the node of the Project in the same batch as its
// edge: a Project made before the graph existed can be placed into before the backfill has reached it. What it answers is read after
// the locks: a change that was being made when it asked for them has been committed by then, and the values read before are its past.
func (*Service) home(ctx context.Context, q *projectsdb.Queries, scope tenancy.Scope, id uuid.UUID) (graphProject, error) {
	org := scope.Organization().ID()
	read := func() (projectsdb.GetProjectRow, error) {
		r, err := q.GetProject(ctx, projectsdb.GetProjectParams{OrgID: org, ID: id})
		if tenancy.IsNoRows(err) {
			return r, ErrNotFound
		}
		return r, err
	}
	r, err := read()
	if err != nil {
		return graphProject{}, err
	}
	// Once the Project itself is locked its ancestors stay, so a second turn is the last unless it was moved before that.
	for range HardDepth {
		locked, lerr := q.LockAncestors(ctx, projectsdb.LockAncestorsParams{OrgID: org, Ids: r.Ancestors})
		if lerr != nil {
			return graphProject{}, lerr
		}
		now, rerr := read()
		if rerr != nil {
			return graphProject{}, rerr
		}
		if !slices.Equal(now.Ancestors, r.Ancestors) {
			r = now // moved while the locks were waited for: the Projects above it now are locked too
			continue
		}
		if len(locked) != len(now.Ancestors) {
			return graphProject{}, ErrNotFound
		}
		for _, l := range locked {
			if l.State == StateArchived {
				return graphProject{}, ErrArchived
			}
		}
		return graphProject{id: now.ID, name: now.Name, path: string(now.Path), archived: now.State == StateArchived}, nil
	}
	return graphProject{}, ErrVersion
}

// owned reads a resource the module may change: one of its own kinds, placed. The row is locked for the rest of the transaction, so a
// move, a removal and a change of visibility of one resource are made one after the other, each reading where the last left it.
func (s *Service) owned(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, module, kind string, id uuid.UUID) (projectsdb.GetResourceRow, string, error) {
	full := FullKind(module, kind)
	if !s.owns(module, full) {
		return projectsdb.GetResourceRow{}, "", ErrKind
	}
	r, err := lockResource(ctx, q, org, id)
	if tenancy.IsNoRows(err) {
		return r, "", ErrNotFound
	}
	if err == nil && r.KindName != full {
		return r, "", ErrKind
	}
	return r, full, err
}

// lockResource reads a resource locked for the rest of the transaction.
func lockResource(ctx context.Context, q *projectsdb.Queries, org, id uuid.UUID) (projectsdb.GetResourceRow, error) {
	r, err := q.LockResource(ctx, projectsdb.LockResourceParams{OrgID: org, ID: id})
	return projectsdb.GetResourceRow(r), err
}

// Place registers a resource of the module, of one of the kinds it declared, in a Project, with a visibility.
func (s *Service) Place(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, module, kind string, id, project uuid.UUID, visibility string) (Resource, error) {
	full := FullKind(module, kind)
	if !s.owns(module, full) {
		return Resource{}, ErrKind
	}
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	if err := s.visible(ctx, q, org, visibility); err != nil {
		return Resource{}, err
	}
	home, err := s.homeIn(ctx, tx, q, scope, project)
	if err != nil {
		return Resource{}, err
	}
	// An Organization whose resources are placed and whose Projects are never changed has its graph filled too.
	if err = s.subscribe(ctx, tx, scope); err != nil {
		return Resource{}, err
	}
	now := s.now()
	err = q.InsertResource(ctx, projectsdb.InsertResourceParams{OrgID: org, ID: id, KindName: full, ProjectID: project, Visibility: visibility, Now: now})
	switch {
	case tenancy.IsDuplicate(err):
		return Resource{}, ErrTaken
	case tenancy.IsViolation(err) && !tenancy.IsRefusedValue(err):
		return Resource{}, ErrNotFound
	case err != nil:
		return Resource{}, err
	}
	if err = s.graphHold(ctx, tx, scope, home, full, id); err != nil {
		return Resource{}, err
	}
	out := Resource{ID: id, Kind: full, Project: project, Visibility: visibility, CreatedAt: now, UpdatedAt: now}
	return out, s.record(ctx, tx, scope, KindResourcePlaced, entry.Ref{Kind: full, ID: id}, map[string]any{"project_id": project, "visibility": visibility})
}

// homeIn is home, making the default Project first when it is the one named.
func (s *Service) homeIn(ctx context.Context, tx tenancy.Tx, q *projectsdb.Queries, scope tenancy.Scope, project uuid.UUID) (graphProject, error) {
	if project == DefaultID(scope.Organization().ID()) {
		if err := s.ensureDefault(ctx, tx, q, scope); err != nil {
			return graphProject{}, err
		}
	}
	return s.home(ctx, q, scope, project)
}

// MoveResource moves a resource of the module to another Project, which changes where it is listed; rights are held for the whole
// Organization. Neither Project may be frozen.
func (s *Service) MoveResource(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, module, kind string, id, to uuid.UUID) (Resource, error) {
	r, full, err := s.owned(ctx, projectsdb.New(tx), scope.Organization().ID(), module, kind, id)
	if err != nil {
		return Resource{}, err
	}
	out, err := s.moveResource(ctx, tx, scope, r, full, to)
	if err != nil || out.Project == r.ProjectID {
		return out, err
	}
	return out, s.takeAlong(ctx, tx, scope, id, to)
}

// MoveResourceOf moves a resource of any module to another Project: the kernel's form, for a person who moves what a module placed
// (the module's own form is MoveResource). The resource must be in the Project from; a resource that is not found, or is in another
// Project, is ErrNotFound.
func (s *Service) MoveResourceOf(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, from, id, to uuid.UUID) (Resource, error) {
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	// What it follows is locked first, as a move of that one locks them in that order.
	f, err := q.GetFollows(ctx, projectsdb.GetFollowsParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return Resource{}, ErrNotFound
	}
	if err != nil {
		return Resource{}, err
	}
	leader := uuid.Nil
	if f.FollowsID != nil {
		leader = *f.FollowsID
	}
	leads, err := s.leaderProject(ctx, q, org, leader)
	if err != nil {
		return Resource{}, err
	}
	r, err := lockResource(ctx, q, org, id)
	if tenancy.IsNoRows(err) || err == nil && r.ProjectID != from {
		return Resource{}, ErrNotFound
	}
	if err != nil {
		return Resource{}, err
	}
	out, err := s.moveResource(ctx, tx, scope, r, r.KindName, to)
	if err != nil || out.Project == from {
		return out, err
	}
	if leader != uuid.Nil {
		if err = s.setFollows(ctx, q, org, id, leader, to == leads); err != nil {
			return Resource{}, err
		}
	}
	if err = s.resourceMoved(ctx, tx, org, id, r.KindName, from, to); err != nil {
		return Resource{}, err
	}
	return out, s.takeAlong(ctx, tx, scope, id, to)
}

// moveResource moves a resource that is read to another Project.
func (s *Service) moveResource(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, r projectsdb.GetResourceRow, full string, to uuid.UUID) (Resource, error) {
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	id := r.ID
	if r.ProjectID == to {
		return resource(r), nil
	}
	if _, err := s.home(ctx, q, scope, r.ProjectID); err != nil {
		return Resource{}, err
	}
	dest, err := s.homeIn(ctx, tx, q, scope, to)
	if err != nil {
		return Resource{}, err
	}
	now := s.now()
	from := r.ProjectID
	n, err := q.MoveResource(ctx, projectsdb.MoveResourceParams{ProjectID: to, Now: now, OrgID: org, ID: id, KindName: full, FromProjectID: from})
	if err != nil {
		return Resource{}, err
	}
	if n == 0 {
		return Resource{}, ErrVersion // the resource is no longer where it was read: another change got there first
	}
	if err = s.graphRehome(ctx, tx, scope, from, dest, full, id); err != nil {
		return Resource{}, err
	}
	r.ProjectID, r.UpdatedAt = to, now
	return resource(r), s.record(ctx, tx, scope, KindResourceMoved, entry.Ref{Kind: full, ID: id}, map[string]any{"project_id": to, "from_project_id": from})
}

// SetVisibility changes who may read a resource of the module beyond its grants. Its Project may not be frozen.
func (s *Service) SetVisibility(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, module, kind string, id uuid.UUID, visibility string) (Resource, error) {
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	r, full, err := s.owned(ctx, q, org, module, kind, id)
	if err != nil {
		return Resource{}, err
	}
	if err = s.visible(ctx, q, org, visibility); err != nil {
		return Resource{}, err
	}
	if r.Visibility == visibility {
		return resource(r), nil
	}
	if _, err = s.home(ctx, q, scope, r.ProjectID); err != nil {
		return Resource{}, err
	}
	now := s.now()
	if _, err = q.SetResourceVisibility(ctx, projectsdb.SetResourceVisibilityParams{Visibility: visibility, Now: now, OrgID: org, ID: id, KindName: full}); err != nil {
		return Resource{}, err
	}
	from := r.Visibility
	r.Visibility, r.UpdatedAt = visibility, now
	return resource(r), s.record(ctx, tx, scope, KindVisibilityChanged, entry.Ref{Kind: full, ID: id}, map[string]any{"visibility": visibility, "from_visibility": from})
}

// Remove takes a resource of the module out of the register: the module removed it. It is allowed in a frozen Project, so a module
// can always clean up after itself.
func (s *Service) Remove(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, module, kind string, id uuid.UUID) error {
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	r, full, err := s.owned(ctx, q, org, module, kind, id)
	if errors.Is(err, ErrNotFound) {
		return errors.Join(err, forgetUnplaced(ctx, q, org, id))
	}
	if err != nil {
		return err
	}
	if err = forgetWork(ctx, q, org, id); err != nil {
		return err
	}
	n, err := q.DeleteResource(ctx, projectsdb.DeleteResourceParams{OrgID: org, ID: id, KindName: full})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if err = q.Unfollow(ctx, projectsdb.UnfollowParams{OrgID: org, FollowsID: &id}); err != nil {
		return err
	}
	if err = s.graphUnhold(ctx, tx, scope, r.ProjectID, full, id); err != nil {
		return err
	}
	return s.record(ctx, tx, scope, KindResourceRemoved, entry.Ref{Kind: full, ID: id}, map[string]any{"project_id": r.ProjectID})
}

// Resource returns a resource of the Organization by its module's id.
func (*Service) Resource(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID) (Resource, error) {
	r, err := projectsdb.New(tx).GetResource(ctx, projectsdb.GetResourceParams{OrgID: scope.Organization().ID(), ID: id})
	if tenancy.IsNoRows(err) {
		return Resource{}, ErrNotFound
	}
	return resource(r), err
}

// Resources returns the resources of a kind (full) in a Project whose ids sort after after, at most limit.
func (s *Service) Resources(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, project uuid.UUID, kind string, after uuid.UUID, limit int) ([]Resource, error) {
	return s.resources(ctx, tx, scope, project, kind, after, limit, true)
}

// resources is Resources, leaving out the private resources unless withPrivate: they are left out before the page is taken.
func (s *Service) resources(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, project uuid.UUID, kind string, after uuid.UUID, limit int, withPrivate bool) ([]Resource, error) {
	q, params := projectsdb.New(tx), projectsdb.ListResourcesParams{OrgID: scope.Organization().ID(), ProjectID: project, KindName: kind, After: after, RowLimit: s.limit(limit)}
	if !withPrivate {
		rows, err := q.ListVisibleResources(ctx, projectsdb.ListVisibleResourcesParams(params))
		return resourcesOf(rows, func(r projectsdb.ListVisibleResourcesRow) projectsdb.GetResourceRow {
			return projectsdb.GetResourceRow(r)
		}), err
	}
	rows, err := q.ListResources(ctx, params)
	return resourcesOf(rows, func(r projectsdb.ListResourcesRow) projectsdb.GetResourceRow { return projectsdb.GetResourceRow(r) }), err
}

func resourcesOf[T any](rows []T, row func(T) projectsdb.GetResourceRow) []Resource {
	out := make([]Resource, 0, len(rows))
	for _, r := range rows {
		out = append(out, resource(row(r)))
	}
	return out
}

// Held returns the resources of every kind in a Project after a kind and an id, in the order of kind and id, at most limit. kind,
// when it is not empty, is the one kind to list (after is then an id within it). A private resource is in the answer only when
// withPrivate says the caller may see them; otherwise it is left out before the page is taken, as if it were not there.
func (s *Service) Held(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, project uuid.UUID, kind, afterKind string, after uuid.UUID, limit int, withPrivate bool) ([]Resource, error) {
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	if kind != "" {
		return s.resources(ctx, tx, scope, project, kind, after, limit, withPrivate)
	}
	rows, err := q.ListProjectResources(ctx, projectsdb.ListProjectResourcesParams{OrgID: org, ProjectID: project, AfterKind: afterKind, AfterID: after, WithPrivate: withPrivate, RowLimit: s.limit(limit)})
	if err != nil {
		return nil, err
	}
	out := make([]Resource, 0, len(rows))
	for _, r := range rows {
		out = append(out, resource(projectsdb.GetResourceRow(r)))
	}
	return out, nil
}

// forgetUnplaced removes the reports of a resource that was removed before it had a place. One that another module holds is left.
func forgetUnplaced(ctx context.Context, q *projectsdb.Queries, org, id uuid.UUID) error {
	_, err := q.GetResource(ctx, projectsdb.GetResourceParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return forgetWork(ctx, q, org, id)
	}
	return err
}
