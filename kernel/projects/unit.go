package projects

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/projects/internal/projectsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Units is the part as a module uses it: the forms that take the module's unit of work, and nothing else. A module names its kinds
// of resource by their short names (the manifest's KindDecl.Name); the part adds the module's name, so a module never reaches a
// kind it did not declare. The forms that take a Scope are the kernel's (rule module-surface).
type Units struct{ s *Service }

// Units is the part as a module uses it.
func (s *Service) Units() *Units { return &Units{s: s} }

// writable refuses a unit that may only read.
func writable(u *work.Unit) error {
	if u.ReadOnly() {
		return work.ErrReadOnly
	}
	return nil
}

// PlaceIn registers a resource of the module in a Project, in the unit's transaction (see Service.Place). The default Project of
// the unit's Organization is DefaultID(u.Organization()).
func (p *Units) PlaceIn(ctx context.Context, u *work.Unit, kind string, id, project uuid.UUID, visibility string) (Resource, error) {
	if err := writable(u); err != nil {
		return Resource{}, err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return Resource{}, err
	}
	return p.s.Place(ctx, k.Tx, k.Scope, u.Module(), kind, id, project, visibility)
}

// PlaceFollowingIn registers a resource of the module that may follow another, in the unit's transaction (see Service.PlaceFollowing).
func (p *Units) PlaceFollowingIn(ctx context.Context, u *work.Unit, kind string, id uuid.UUID, at Placement) (Resource, error) {
	if err := writable(u); err != nil {
		return Resource{}, err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return Resource{}, err
	}
	return p.s.PlaceFollowing(ctx, k.Tx, k.Scope, u.Module(), kind, id, at)
}

// FollowIn changes what a resource of the module follows, in the unit's transaction (see Service.Follow).
func (p *Units) FollowIn(ctx context.Context, u *work.Unit, kind string, id, leader uuid.UUID) error {
	if err := writable(u); err != nil {
		return err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return err
	}
	return p.s.Follow(ctx, k.Tx, k.Scope, u.Module(), kind, id, leader)
}

// ListingsIn is what the register holds of each of the ids that is placed (see Service.Listings).
func (p *Units) ListingsIn(ctx context.Context, u *work.Unit, ids []uuid.UUID) (map[uuid.UUID]Listing, error) {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return nil, err
	}
	return p.s.Listings(ctx, k.Tx, k.Scope, ids)
}

// PlacedIn looks at one page of the register, the resources after an id, and returns the ids of those of the module's kind, the
// id the next page starts after, and whether there may be more: for a module that looks for places of what it no longer holds,
// as after a build that removed one without knowing of places.
func (p *Units) PlacedIn(ctx context.Context, u *work.Unit, kind string, after uuid.UUID, limit int) (ids []uuid.UUID, next uuid.UUID, more bool, err error) {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return nil, after, false, err
	}
	rows, err := projectsdb.New(k.Tx).ResourcesAfter(ctx, projectsdb.ResourcesAfterParams{OrgID: u.Organization(), After: after, RowLimit: p.s.limit(limit)})
	if err != nil || len(rows) == 0 {
		return nil, after, false, err
	}
	full := FullKind(u.Module(), kind)
	for _, r := range rows {
		if r.KindName == full {
			ids = append(ids, r.ID)
		}
	}
	return ids, rows[len(rows)-1].ID, true, nil
}

// AllowsPublicIn says whether the unit's Organization lets its resources be read by anyone.
func (p *Units) AllowsPublicIn(ctx context.Context, u *work.Unit) (bool, error) {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return false, err
	}
	return p.s.AllowsPublic(ctx, k.Tx, k.Scope)
}

// CarryIn sets what the module holds of a resource of its own in the register (see Service.Carry).
func (p *Units) CarryIn(ctx context.Context, u *work.Unit, kind string, id uuid.UUID, is Listing) error {
	if err := writable(u); err != nil {
		return err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return err
	}
	return p.s.Carry(ctx, k.Tx, k.Scope, u.Module(), kind, id, is)
}

// CarryPublicIn is the upgrade's decision whether the Organization allows public resources (see Service.CarryPublic).
func (p *Units) CarryPublicIn(ctx context.Context, u *work.Unit, public int64) error {
	if err := writable(u); err != nil {
		return err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return err
	}
	return p.s.CarryPublic(ctx, k.Tx, k.Scope, public)
}

// ReportIn records that a run of a resource of the module started or ended (see Service.Report).
func (p *Units) ReportIn(ctx context.Context, u *work.Unit, id uuid.UUID, r Report) error {
	if err := writable(u); err != nil {
		return err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return err
	}
	return p.s.Report(ctx, k.Tx, k.Scope, id, r)
}

// RecountStartIn takes the lock of a resource's sums before the module reads its runs (see Service.RecountStart).
func (p *Units) RecountStartIn(ctx context.Context, u *work.Unit, id uuid.UUID) error {
	if err := writable(u); err != nil {
		return err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return err
	}
	return p.s.RecountStart(ctx, k.Tx, k.Scope, id)
}

// RecountIn writes the sums of a resource of the module anew from what it counted of its runs (see Service.Recount).
func (p *Units) RecountIn(ctx context.Context, u *work.Unit, id uuid.UUID, c Counted) error {
	if err := writable(u); err != nil {
		return err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return err
	}
	return p.s.Recount(ctx, k.Tx, k.Scope, id, c)
}

// MoveIn moves a resource of the module to another Project, in the unit's transaction (see Service.MoveResource).
func (p *Units) MoveIn(ctx context.Context, u *work.Unit, kind string, id, project uuid.UUID) (Resource, error) {
	if err := writable(u); err != nil {
		return Resource{}, err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return Resource{}, err
	}
	return p.s.MoveResource(ctx, k.Tx, k.Scope, u.Module(), kind, id, project)
}

// SetVisibilityIn changes who may read a resource of the module beyond its grants, in the unit's transaction (see
// Service.SetVisibility).
func (p *Units) SetVisibilityIn(ctx context.Context, u *work.Unit, kind string, id uuid.UUID, visibility string) (Resource, error) {
	if err := writable(u); err != nil {
		return Resource{}, err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return Resource{}, err
	}
	return p.s.SetVisibility(ctx, k.Tx, k.Scope, u.Module(), kind, id, visibility)
}

// RemoveIn takes a resource of the module out of the register, in the unit's transaction (see Service.Remove).
func (p *Units) RemoveIn(ctx context.Context, u *work.Unit, kind string, id uuid.UUID) error {
	if err := writable(u); err != nil {
		return err
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return err
	}
	return p.s.Remove(ctx, k.Tx, k.Scope, u.Module(), kind, id)
}

// ResourceIn returns a resource of the module by its id: where it lives and its visibility. A resource of another module's kind
// is not found.
func (p *Units) ResourceIn(ctx context.Context, u *work.Unit, kind string, id uuid.UUID) (Resource, error) {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return Resource{}, err
	}
	r, err := p.s.Resource(ctx, k.Tx, k.Scope, id)
	if err != nil {
		return Resource{}, err
	}
	if r.Kind != FullKind(u.Module(), kind) {
		return Resource{}, ErrNotFound
	}
	return r, nil
}

// ProjectIn returns a Project of the unit's Organization, in the unit's transaction.
func (p *Units) ProjectIn(ctx context.Context, u *work.Unit, id uuid.UUID) (Project, error) {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return Project{}, err
	}
	return p.s.Get(ctx, k.Tx, k.Scope, id)
}

// ResolveIn returns the Project at a path of the unit's Organization, old paths included (see Service.Resolve).
func (p *Units) ResolveIn(ctx context.Context, u *work.Unit, path string) (Project, error) {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return Project{}, err
	}
	return p.s.Resolve(ctx, k.Tx, k.Scope, path)
}

// ListIn returns the Projects of the unit's Organization that the filter selects, in the order of their paths, at most the
// filter's limit (see Service.List). The default Project is among them before it is made, when it fits.
func (p *Units) ListIn(ctx context.Context, u *work.Unit, f Filter) ([]Project, error) {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return nil, err
	}
	return p.s.List(ctx, k.Tx, k.Scope, f)
}

// VariablesFor reads the values the names have for a resource of the module, those for every environment, in the unit's
// transaction: of the Project the resource lives in over the Organization's, unless the Organization locked its own. One that has
// no place reads the Organization's. It answers which are locked; a name with no value is in neither map. Plain maps, so no type
// of the part reaches a module through it.
func (p *Units) VariablesFor(ctx context.Context, u *work.Unit, kind string, id uuid.UUID, names ...string) (values map[string]string, locked map[string]bool, err error) {
	project := uuid.Nil
	switch r, rerr := p.ResourceIn(ctx, u, kind, id); {
	case rerr == nil:
		project = r.Project
	case !errors.Is(rerr, ErrNotFound):
		return nil, nil, rerr
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return nil, nil, err
	}
	rows, err := p.s.Variables(ctx, k.Tx, k.Scope, project, names...)
	if err != nil {
		return nil, nil, err
	}
	values, locked = map[string]string{}, map[string]bool{}
	for _, v := range Resolve(rows, "") {
		values[v.Name], locked[v.Name] = v.Value, v.Locked
	}
	return values, locked, nil
}
