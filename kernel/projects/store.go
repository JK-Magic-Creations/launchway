package projects

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/projects/internal/projectsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// row is a Project as the database keeps it; every query that reads one returns the same columns.
type row = projectsdb.GetProjectRow

// Change is a change to a Project: each field left nil stays as it is.
type Change struct {
	// Name is the new name.
	Name *string
	// Parent is the new parent; the zero id is the top.
	Parent *uuid.UUID
	// Archived archives (true) or restores (false) the Project.
	Archived *bool
}

// defaultRow is the default Project of the Organization as it reads before it is made, and as it is made: the same in both.
func defaultRow(scope tenancy.Scope) row {
	org := scope.Organization()
	id := DefaultID(org.ID())
	at := org.CreatedAt().UTC().Truncate(time.Microsecond)
	return row{ID: id, Name: DefaultName, Path: []byte(DefaultName), Ancestors: []uuid.UUID{id}, Depth: 1, IsDefault: true,
		State: StateActive, Version: 1, CreatedAt: at, UpdatedAt: at}
}

// project is a Project as a caller sees it.
func project(r row, frozen bool) Project {
	p := Project{ID: r.ID, Name: r.Name, Path: string(r.Path), Ancestors: slices.Clone(r.Ancestors), Depth: int(r.Depth), Default: r.IsDefault,
		State: r.State, Frozen: frozen || r.State == StateArchived, Version: r.Version, CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()}
	if r.ParentID != nil {
		p.Parent = *r.ParentID
	}
	return p
}

// get reads a Project, the default one included before it is made.
func get(ctx context.Context, q *projectsdb.Queries, scope tenancy.Scope, id uuid.UUID) (row, error) {
	org := scope.Organization().ID()
	r, err := q.GetProject(ctx, projectsdb.GetProjectParams{OrgID: org, ID: id})
	switch {
	case err == nil:
		return r, nil
	case !tenancy.IsNoRows(err):
		return row{}, err
	case id == DefaultID(org):
		return defaultRow(scope), nil
	}
	return row{}, ErrNotFound
}

// lock reads a Project locked for the rest of the transaction.
func lock(ctx context.Context, q *projectsdb.Queries, org, id uuid.UUID) (row, error) {
	r, err := q.LockProject(ctx, projectsdb.LockProjectParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return row{}, ErrNotFound
	}
	return row(r), err
}

// archivedAmong returns which of the ids are archived.
func archivedAmong(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	got, err := q.ArchivedIn(ctx, projectsdb.ArchivedInParams{OrgID: org, Ids: ids})
	for _, id := range got {
		out[id] = true
	}
	return out, err
}

// above returns the ancestors of a Project without the Project itself.
func above(r row) []uuid.UUID { return r.Ancestors[:len(r.Ancestors)-1] }

// frozen says whether a Project or one above it is archived.
func frozen(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, r row) (bool, error) {
	if r.State == StateArchived {
		return true, nil
	}
	arch, err := archivedAmong(ctx, q, org, above(r))
	return len(arch) > 0, err
}

// seen makes the Projects of rows as a caller sees them, with one read of which of their ancestors are archived.
func seen(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, rows []row) ([]Project, error) {
	var ids []uuid.UUID
	for _, r := range rows {
		for _, a := range r.Ancestors {
			if !slices.Contains(ids, a) {
				ids = append(ids, a)
			}
		}
	}
	arch, err := archivedAmong(ctx, q, org, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Project, 0, len(rows))
	for _, r := range rows {
		f := slices.ContainsFunc(r.Ancestors, func(id uuid.UUID) bool { return arch[id] })
		out = append(out, project(r, f))
	}
	return out, nil
}

// structure makes the default Project if it is not made yet and locks it for the rest of the transaction: every change to the
// structure of an Organization's Projects (a creation, a rename, a move, an archive, a deletion) takes this lock first, so they
// are made one after the other and each sees the tree the last one left.
func (s *Service) structure(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (*projectsdb.Queries, error) {
	q := projectsdb.New(tx)
	if err := s.ensureDefault(ctx, tx, q, scope); err != nil {
		return nil, err
	}
	if err := s.subscribe(ctx, tx, scope); err != nil {
		return nil, err
	}
	_, err := lock(ctx, q, scope.Organization().ID(), DefaultID(scope.Organization().ID()))
	return q, err
}

// ensureDefault makes the default Project unless it is made, and records that it was.
func (s *Service) ensureDefault(ctx context.Context, tx tenancy.Tx, q *projectsdb.Queries, scope tenancy.Scope) error {
	d := defaultRow(scope)
	n, err := q.InsertDefaultProject(ctx, projectsdb.InsertDefaultProjectParams{
		OrgID: scope.Organization().ID(), ID: d.ID, Name: d.Name, Path: d.Path, Ancestors: d.Ancestors, Now: d.CreatedAt,
	})
	if err != nil || n == 0 {
		return err
	}
	if err = s.created(ctx, tx, scope.Organization().ID(), d.ID, string(d.Path)); err != nil {
		return err
	}
	if err = s.graphProjects(ctx, tx, scope, []graphProject{{id: d.ID, name: d.Name, path: string(d.Path)}}); err != nil {
		return err
	}
	return s.record(ctx, tx, scope, KindProjectCreated, projectRef(d.ID), map[string]any{"name": d.Name, "is_default": true})
}

// limit holds a page's size to the part's limit.
func (s *Service) limit(n int) int32 {
	if n < 1 || n > s.lim.PageLimit {
		n = s.lim.PageLimit
	}
	return clamp32(n)
}

// settings are the Organization's settings, the installation's defaults where it set none.
func (s *Service) settings(ctx context.Context, q *projectsdb.Queries, org uuid.UUID) (Settings, error) {
	r, err := q.GetSettings(ctx, org)
	if tenancy.IsNoRows(err) {
		return Settings{MaxDepth: s.lim.Depth}, nil
	}
	if err != nil {
		return Settings{}, err
	}
	return Settings{MaxDepth: int(r.MaxDepth), AllowPublic: r.AllowPublic, Version: r.Version, UpdatedAt: r.UpdatedAt.UTC()}, nil
}

// maxDepth is how deep the Organization's Projects may nest now: its setting, held to the installation's ceiling.
func (s *Service) maxDepth(st Settings) int { return min(st.MaxDepth, s.lim.DepthCeiling) }

// Get returns a Project of the Organization.
func (*Service) Get(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID) (Project, error) {
	q := projectsdb.New(tx)
	r, err := get(ctx, q, scope, id)
	if err != nil {
		return Project{}, err
	}
	f, err := frozen(ctx, q, scope.Organization().ID(), r)
	return project(r, f), err
}

// Resolve returns the Project at a path: the Project whose path it is, or, when none is, the Project an old path leads to (the
// longest old path that is a prefix of it, the rest of the path read below where that Project is now).
func (*Service) Resolve(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, path string) (Project, error) {
	if _, ok := SplitPath(path); !ok {
		return Project{}, ErrName
	}
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	cur := path
	// Each turn follows one alias to where its Project is now; an alias never leads back (a Project that takes a path removes its
	// aliases), so the turns are bounded by the depth.
	for range HardDepth {
		r, err := q.GetProjectByPath(ctx, projectsdb.GetProjectByPathParams{OrgID: org, Path: []byte(cur)})
		if err == nil {
			f, ferr := frozen(ctx, q, org, row(r))
			return project(row(r), f), ferr
		}
		if !tenancy.IsNoRows(err) {
			return Project{}, err
		}
		if cur == DefaultName {
			if d, derr := get(ctx, q, scope, DefaultID(org)); derr == nil && string(d.Path) == DefaultName {
				return project(d, false), nil
			}
		}
		aliases, err := q.FindAliases(ctx, projectsdb.FindAliasesParams{OrgID: org, Paths: prefixes(cur)})
		if err != nil {
			return Project{}, err
		}
		if len(aliases) == 0 {
			return Project{}, ErrNotFound
		}
		to, err := get(ctx, q, scope, aliases[0].ProjectID)
		if err != nil {
			return Project{}, err
		}
		cur = string(to.Path) + cur[len(aliases[0].Path):]
	}
	return Project{}, ErrNotFound
}

// Children returns the Projects directly below parent (the zero id: the top) whose paths sort after after, at most limit.
func (s *Service) Children(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, parent uuid.UUID, after string, limit int) ([]Project, error) {
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	var rows []row
	if parent == uuid.Nil {
		got, err := q.ListTopProjects(ctx, projectsdb.ListTopProjectsParams{OrgID: org, After: []byte(after), RowLimit: s.limit(limit)})
		if err != nil {
			return nil, err
		}
		rows = convert(got, func(r projectsdb.ListTopProjectsRow) row { return row(r) })
	} else {
		if _, err := get(ctx, q, scope, parent); err != nil {
			return nil, err
		}
		got, err := q.ListChildProjects(ctx, projectsdb.ListChildProjectsParams{OrgID: org, ParentID: &parent, After: []byte(after), RowLimit: s.limit(limit)})
		if err != nil {
			return nil, err
		}
		rows = convert(got, func(r projectsdb.ListChildProjectsRow) row { return row(r) })
	}
	if parent == uuid.Nil {
		return withDefault(ctx, q, scope, rows, func(p string) bool { return p > after })
	}
	return seen(ctx, q, org, rows)
}

// Search returns the Projects whose paths start with prefix (any prefix of the text, not only whole names) and sort after after,
// in the order of their paths, at most limit: one range of the index of paths.
func (s *Service) Search(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, prefix, after string, limit int) ([]Project, error) {
	if prefix != "" && !prefixPattern.MatchString(prefix) || len(prefix) > maxPathBytes {
		return nil, ErrName
	}
	q := projectsdb.New(tx)
	from, to := []byte{}, []byte{0xff}
	if prefix != "" {
		from, to = prefixRange(prefix)
	}
	got, err := q.ListProjectRange(ctx, projectsdb.ListProjectRangeParams{OrgID: scope.Organization().ID(), FromPath: from, ToPath: to, After: []byte(after), RowLimit: s.limit(limit)})
	if err != nil {
		return nil, err
	}
	rows := convert(got, func(r projectsdb.ListProjectRangeRow) row { return row(r) })
	return withDefault(ctx, q, scope, rows, func(p string) bool { return p > after && string(from) <= p && p < string(to) })
}

// MaxFilterIDs is the most ids one filter of List names in Within.
const MaxFilterIDs = 100000

// Filter says which Projects List returns, out of the Organization's, in the order of their paths.
type Filter struct {
	// After is the path of the last Project of the page before; empty for the first page.
	After string
	// Limit is the most Projects returned.
	Limit int
	// Restrict says only the Projects in Within are returned; with it unset, Within is read as nothing.
	Restrict bool
	// Within are the ids the list is restricted to, with Restrict set. An empty list then returns nothing.
	Within []uuid.UUID
	// Prefix is a prefix of the paths returned, in the grammar of a prefix of a path (lower-case letters, digits, dashes and
	// slashes), read as one range of the index of paths; empty means every path.
	Prefix string
	// State is StateActive or StateArchived for the Projects in that state of their own, or empty for both.
	State string
}

// List returns the Projects of the Organization the filter selects, in the order of their paths, at most the limit: one range of
// the index of paths, or one read by primary key for each id of Within, whatever the Organization holds. The default Project is
// among them before it is made, when it fits the filter.
func (s *Service) List(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, f Filter) ([]Project, error) {
	if err := f.check(); err != nil {
		return nil, err
	}
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	rows, err := f.read(ctx, q, org, s.limit(f.Limit))
	if err != nil {
		return nil, err
	}
	return withDefault(ctx, q, scope, rows, func(path string) bool { return path > f.After && f.holdsDefault(DefaultID(org)) })
}

// read runs the statement the filter needs: one by the ids when the list is restricted to some, one by the paths otherwise.
func (f Filter) read(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, limit int32) ([]row, error) {
	if f.Restrict {
		if len(f.Within) == 0 {
			return nil, nil
		}
		got, err := q.ListProjectsAmong(ctx, projectsdb.ListProjectsAmongParams{OrgID: org, Ids: f.Within, After: []byte(f.After), State: f.State, RowLimit: limit})
		return convert(got, func(r projectsdb.ListProjectsAmongRow) row { return row(r) }), err
	}
	from, to := []byte{}, []byte{0xff}
	if f.Prefix != "" {
		from, to = prefixRange(f.Prefix)
	}
	got, err := q.ListProjectsFiltered(ctx, projectsdb.ListProjectsFilteredParams{OrgID: org, After: []byte(f.After), FromPath: from, ToPath: to, State: f.State, RowLimit: limit})
	return convert(got, func(r projectsdb.ListProjectsFilteredRow) row { return row(r) }), err
}

// check refuses a filter the database cannot be asked.
func (f Filter) check() error {
	switch {
	case f.Prefix != "" && !prefixPattern.MatchString(f.Prefix) || len(f.Prefix) > maxPathBytes:
		return ErrName
	case f.State != "" && f.State != StateActive && f.State != StateArchived:
		return ErrName
	case len(f.Within) > MaxFilterIDs:
		return ErrLimit
	}
	return nil
}

// holdsDefault says whether the default Project, which is active and has the path DefaultName, fits the filter.
func (f Filter) holdsDefault(def uuid.UUID) bool {
	if f.State == StateArchived || f.Restrict && !slices.Contains(f.Within, def) {
		return false
	}
	return f.Prefix == "" || strings.HasPrefix(DefaultName, f.Prefix)
}

// Below returns every Project below one, at any depth, whose paths sort after after, in the order of their paths, at most limit.
func (s *Service) Below(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, after string, limit int) ([]Project, error) {
	q := projectsdb.New(tx)
	r, err := get(ctx, q, scope, id)
	if err != nil {
		return nil, err
	}
	from, to := below(r.Path)
	got, err := q.ListProjectRange(ctx, projectsdb.ListProjectRangeParams{OrgID: scope.Organization().ID(), FromPath: from, ToPath: to, After: []byte(after), RowLimit: s.limit(limit)})
	if err != nil {
		return nil, err
	}
	return seen(ctx, q, scope.Organization().ID(), convert(got, func(r projectsdb.ListProjectRangeRow) row { return row(r) }))
}

// withDefault adds the default Project to a list that found nothing, when the default is not made yet and the list would hold it:
// until the first write of an Organization's Projects, which makes the default, the Organization has no other.
func withDefault(ctx context.Context, q *projectsdb.Queries, scope tenancy.Scope, rows []row, holds func(path string) bool) ([]Project, error) {
	org := scope.Organization().ID()
	if len(rows) == 0 && holds(DefaultName) {
		_, err := q.GetProject(ctx, projectsdb.GetProjectParams{OrgID: org, ID: DefaultID(org)})
		switch {
		case tenancy.IsNoRows(err):
			rows = []row{defaultRow(scope)}
		case err != nil:
			return nil, err
		}
	}
	return seen(ctx, q, org, rows)
}

// convert maps rows of one generated type to another.
func convert[T any](in []T, fn func(T) row) []row {
	out := make([]row, 0, len(in))
	for _, r := range in {
		out = append(out, fn(r))
	}
	return out
}

// Create makes a Project named name below parent (the zero id: at the top).
func (s *Service) Create(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, parent uuid.UUID, name string) (Project, error) {
	if !ValidName(name) {
		return Project{}, ErrName
	}
	q, err := s.structure(ctx, tx, scope)
	if err != nil {
		return Project{}, err
	}
	org := scope.Organization().ID()
	if err = s.hasRoom(ctx, q, org); err != nil {
		return Project{}, err
	}
	up, err := openParent(ctx, q, scope, parent)
	if err != nil {
		return Project{}, err
	}
	depth, err := s.depthBelow(ctx, q, org, up)
	if err != nil {
		return Project{}, err
	}
	path := childPath(string(up.Path), name)
	if len(path) > maxPathBytes {
		return Project{}, ErrName
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Project{}, err
	}
	if err = take(ctx, q, org, []byte(path)); err != nil {
		return Project{}, err
	}
	r := row{ID: id, Name: name, Path: []byte(path), Ancestors: append(slices.Clone(up.Ancestors), id), Depth: clamp16(depth),
		State: StateActive, Version: 1, CreatedAt: s.now(), UpdatedAt: s.now()}
	var parentID *uuid.UUID
	if parent != uuid.Nil {
		parentID, r.ParentID = &parent, &parent
	}
	err = q.InsertProject(ctx, projectsdb.InsertProjectParams{OrgID: org, ID: id, ParentID: parentID, Name: name, Path: r.Path, Ancestors: r.Ancestors, Depth: r.Depth, Now: r.CreatedAt})
	if tenancy.IsDuplicate(err) {
		return Project{}, ErrTaken
	}
	if err != nil {
		return Project{}, err
	}
	if err = s.created(ctx, tx, org, id, path); err != nil {
		return Project{}, err
	}
	if err = s.graphProjects(ctx, tx, scope, []graphProject{{id: id, name: name, path: path}}); err != nil {
		return Project{}, err
	}
	facts := map[string]any{"name": name}
	if parent != uuid.Nil {
		facts["parent_id"] = parent
	}
	return project(r, false), s.record(ctx, tx, scope, KindProjectCreated, projectRef(id), facts)
}

// hasRoom refuses a new Project when the Organization already has the most Projects it may.
func (s *Service) hasRoom(ctx context.Context, q *projectsdb.Queries, org uuid.UUID) error {
	n, err := q.CountProjects(ctx, projectsdb.CountProjectsParams{OrgID: org, Bound: clamp32(s.lim.ProjectLimit)})
	if err != nil {
		return err
	}
	if n >= int64(s.lim.ProjectLimit) {
		return fmt.Errorf("%w: the Organization has %d Projects, the most it may", ErrLimit, s.lim.ProjectLimit)
	}
	return nil
}

// openParent reads the Project a new Project goes below, which must not be frozen. The zero id is the top, which is the zero row.
func openParent(ctx context.Context, q *projectsdb.Queries, scope tenancy.Scope, parent uuid.UUID) (row, error) {
	if parent == uuid.Nil {
		return row{}, nil
	}
	up, err := get(ctx, q, scope, parent)
	if err != nil {
		return row{}, err
	}
	if f, ferr := frozen(ctx, q, scope.Organization().ID(), up); ferr != nil || f {
		return row{}, errors.Join(ferr, frozenErr(f))
	}
	return up, nil
}

// depthBelow is the depth of a new Project below up, refused when it is deeper than the Organization allows.
func (s *Service) depthBelow(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, up row) (int, error) {
	st, err := s.settings(ctx, q, org)
	if err != nil {
		return 0, err
	}
	depth := int(up.Depth) + 1
	if depth > s.maxDepth(st) {
		return 0, fmt.Errorf("%w: %d levels, the Organization allows %d", ErrDepth, depth, s.maxDepth(st))
	}
	return depth, nil
}

// take readies a path for a Project that takes it: the path must be no other Project's, and the aliases of it and of every path
// below it are removed.
func take(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, path []byte) error {
	_, err := q.GetProjectByPath(ctx, projectsdb.GetProjectByPathParams{OrgID: org, Path: path})
	if err == nil {
		return ErrTaken
	}
	if !tenancy.IsNoRows(err) {
		return err
	}
	if _, err = q.DeleteAlias(ctx, projectsdb.DeleteAliasParams{OrgID: org, Path: path}); err != nil {
		return err
	}
	from, to := below(path)
	_, err = q.DeleteAliasesIn(ctx, projectsdb.DeleteAliasesInParams{OrgID: org, FromPath: from, ToPath: to})
	return err
}

// now is the time of a change, to the microsecond the database keeps.
func (s *Service) now() time.Time { return s.clock.Now().UTC().Truncate(time.Microsecond) }

// frozenErr is ErrArchived when f.
func frozenErr(f bool) error {
	if f {
		return ErrArchived
	}
	return nil
}

// Update changes a Project's name, parent or state. check, when not nil, is given the Project as it is, locked, before anything
// changes, and refuses the change by returning an error (a version the caller read that is no longer current). A restore is made
// before a move and an archive after it, so one change may restore, move and archive, and each is recorded.
func (s *Service) Update(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, c Change, check func(Project) error) (Project, error) {
	if c.Name != nil && !ValidName(*c.Name) {
		return Project{}, ErrName
	}
	q, err := s.structure(ctx, tx, scope)
	if err != nil {
		return Project{}, err
	}
	org := scope.Organization().ID()
	r, arch, err := lockChecked(ctx, q, org, id, check)
	if err != nil {
		return Project{}, err
	}
	if c.Archived != nil && !*c.Archived {
		if r, err = s.restore(ctx, tx, q, scope, r, len(arch) > 0); err != nil {
			return Project{}, err
		}
	}
	if c.Name != nil || c.Parent != nil {
		if r, arch, err = s.replace(ctx, tx, q, scope, r, arch, c); err != nil {
			return Project{}, err
		}
	}
	if c.Archived != nil && *c.Archived {
		if r, err = s.archive(ctx, tx, q, scope, r, len(arch) > 0); err != nil {
			return Project{}, err
		}
	}
	return project(r, len(arch) > 0), nil
}

// lockChecked locks a Project and reads the archived Projects above it, then gives check, when not nil, the Project as it is.
func lockChecked(ctx context.Context, q *projectsdb.Queries, org, id uuid.UUID, check func(Project) error) (row, map[uuid.UUID]bool, error) {
	r, err := lock(ctx, q, org, id)
	if err != nil {
		return row{}, nil, err
	}
	arch, err := archivedAmong(ctx, q, org, above(r))
	if err != nil {
		return row{}, nil, err
	}
	if check != nil {
		if err = check(project(r, len(arch) > 0)); err != nil {
			return row{}, nil, err
		}
	}
	return r, arch, nil
}

// replace places a Project under its new name or parent, then reads again the archived Projects above it.
func (s *Service) replace(ctx context.Context, tx tenancy.Tx, q *projectsdb.Queries, scope tenancy.Scope, r row, arch map[uuid.UUID]bool, c Change) (row, map[uuid.UUID]bool, error) {
	r, err := s.place(ctx, tx, q, scope, r, len(arch) > 0, c)
	if err != nil {
		return row{}, nil, err
	}
	arch, err = archivedAmong(ctx, q, scope.Organization().ID(), above(r))
	return r, arch, err
}

// restore makes an archived Project active again. A Project that is not archived itself is left as it is, unless one above it is
// archived: it is frozen by that one, and only restoring that one unfreezes it.
func (s *Service) restore(ctx context.Context, tx tenancy.Tx, q *projectsdb.Queries, scope tenancy.Scope, r row, frozenAbove bool) (row, error) {
	if r.State != StateArchived {
		return r, frozenErr(frozenAbove)
	}
	return s.setState(ctx, tx, q, scope, r, StateActive, nil, KindProjectRestored)
}

// archive archives a Project, which freezes it and everything below it.
func (s *Service) archive(ctx context.Context, tx tenancy.Tx, q *projectsdb.Queries, scope tenancy.Scope, r row, frozenAbove bool) (row, error) {
	switch {
	case r.IsDefault:
		return row{}, ErrDefault
	case r.State == StateArchived:
		return r, nil
	case frozenAbove:
		return row{}, ErrArchived
	}
	now := s.now()
	return s.setState(ctx, tx, q, scope, r, StateArchived, &now, KindProjectArchived)
}

func (s *Service) setState(ctx context.Context, tx tenancy.Tx, q *projectsdb.Queries, scope tenancy.Scope, r row, state string, at *time.Time, kind entry.Kind) (row, error) {
	n, err := q.SetProjectState(ctx, projectsdb.SetProjectStateParams{State: state, ArchivedAt: at, Now: s.now(), OrgID: scope.Organization().ID(), ID: r.ID, Version: r.Version})
	if err != nil {
		return row{}, err
	}
	if n == 0 {
		return row{}, ErrVersion
	}
	r.State, r.ArchivedAt, r.Version, r.UpdatedAt = state, at, r.Version+1, s.now()
	if err = s.graphProjects(ctx, tx, scope, []graphProject{{id: r.ID, name: r.Name, path: string(r.Path), archived: state == StateArchived}}); err != nil {
		return row{}, err
	}
	return r, s.record(ctx, tx, scope, kind, projectRef(r.ID), map[string]any{"name": r.Name})
}

// place gives a Project a new name or parent, with everything below it, and keeps its old path as an alias.
func (s *Service) place(ctx context.Context, tx tenancy.Tx, q *projectsdb.Queries, scope tenancy.Scope, r row, frozenAbove bool, c Change) (row, error) {
	org := scope.Organization().ID()
	name, parent, from := wanted(r, c)
	if name == r.Name && parent == from {
		return r, nil
	}
	if r.State == StateArchived || frozenAbove {
		return row{}, ErrArchived
	}
	if r.IsDefault && parent != uuid.Nil {
		return row{}, ErrDefault
	}
	up, err := newParent(ctx, q, scope, r, parent)
	if err != nil {
		return row{}, err
	}
	lo, hi := below(r.Path)
	size, err := s.measure(ctx, q, org, lo, hi)
	if err != nil {
		return row{}, err
	}
	depth := int(up.Depth) + 1
	change := depth - int(r.Depth)
	if err = s.movable(ctx, q, org, r, size, change); err != nil {
		return row{}, err
	}
	path := childPath(string(up.Path), name)
	if longest := len(path) + max(0, int(size.Longest)-len(r.Path)); longest > maxPathBytes {
		return row{}, ErrName
	}
	if err = take(ctx, q, org, []byte(path)); err != nil {
		return row{}, err
	}
	old := r
	r.Name, r.Path, r.Ancestors, r.Depth, r.Version, r.UpdatedAt = name, []byte(path), append(slices.Clone(up.Ancestors), r.ID), clamp16(depth), r.Version+1, s.now()
	r.ParentID = nil
	if parent != uuid.Nil {
		r.ParentID = &parent
	}
	if err = s.rewriteAndTell(ctx, tx, q, scope, old, r, up.Ancestors, change, size.Projects > 0, [2][]byte{lo, hi}); err != nil {
		return row{}, err
	}
	dropped, err := s.alias(ctx, q, org, old.Path, r.ID)
	if err != nil {
		return row{}, err
	}
	kind, facts := moveFacts(old, name, parent, from, size.Projects, dropped)
	return r, s.record(ctx, tx, scope, kind, projectRef(r.ID), facts)
}

// rewriteAndTell writes the new place of a moved Project and of those below it, and tells the hooks and the graph.
func (s *Service) rewriteAndTell(ctx context.Context, tx tenancy.Tx, q *projectsdb.Queries, scope tenancy.Scope, old, r row, up []uuid.UUID, change int, hasBelow bool, span [2][]byte) error {
	moved, err := s.rewrite(ctx, q, scope.Organization().ID(), old, r, up, change, hasBelow, span)
	if err != nil {
		return err
	}
	return s.told(ctx, tx, scope, r, moved)
}

// wanted is the name and parent a change gives a Project, and the parent it has now (the zero id: none).
func wanted(r row, c Change) (name string, parent, from uuid.UUID) {
	name = r.Name
	if r.ParentID != nil {
		parent = *r.ParentID
	}
	from = parent
	if c.Name != nil {
		name = *c.Name
	}
	if c.Parent != nil {
		parent = *c.Parent
	}
	return name, parent, from
}

// measure reads how many Projects lie below a path, how deep and how long, and refuses a move of more than the limit.
func (s *Service) measure(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, lo, hi []byte) (projectsdb.SubtreeSizeRow, error) {
	size, err := q.SubtreeSize(ctx, projectsdb.SubtreeSizeParams{OrgID: org, FromPath: lo, ToPath: hi, Bound: clamp32(s.lim.SubtreeLimit)})
	if err != nil {
		return size, err
	}
	if size.Projects+1 > int64(s.lim.SubtreeLimit) {
		return size, fmt.Errorf("%w: a move rewrites at most %d Projects", ErrLimit, s.lim.SubtreeLimit)
	}
	return size, nil
}

// moveFacts is the kind of entry a change of place is recorded as, with its facts: a rename, or a move when the parent changed.
func moveFacts(old row, name string, parent, from uuid.UUID, below int64, dropped int) (entry.Kind, map[string]any) {
	facts := map[string]any{"name": name, "from_name": old.Name, "aliases_dropped": int64(dropped)}
	if parent == from {
		return KindProjectRenamed, facts
	}
	facts["moved_below"] = below
	if parent != uuid.Nil {
		facts["parent_id"] = parent
	}
	if from != uuid.Nil {
		facts["from_parent_id"] = from
	}
	return KindProjectMoved, facts
}

// newParent reads the Project a moved Project goes below (the zero row at the top), which must not lie below the moved Project
// and must not be frozen.
func newParent(ctx context.Context, q *projectsdb.Queries, scope tenancy.Scope, moved row, parent uuid.UUID) (row, error) {
	if parent == uuid.Nil {
		return row{}, nil
	}
	up, err := get(ctx, q, scope, parent)
	if err != nil {
		return row{}, err
	}
	if slices.Contains(up.Ancestors, moved.ID) {
		return row{}, ErrCycle
	}
	if f, ferr := frozen(ctx, q, scope.Organization().ID(), up); ferr != nil || f {
		return row{}, errors.Join(ferr, frozenErr(f))
	}
	return up, nil
}

// movable refuses a move that makes the Projects deeper than the Organization allows. change is how many levels the move adds.
func (s *Service) movable(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, r row, size projectsdb.SubtreeSizeRow, change int) error {
	st, err := s.settings(ctx, q, org)
	if err != nil {
		return err
	}
	if deepest := max(int(r.Depth), int(size.Deepest)) + change; change > 0 && deepest > s.maxDepth(st) {
		return fmt.Errorf("%w: the move makes %d levels, the Organization allows %d", ErrDepth, deepest, s.maxDepth(st))
	}
	return nil
}

// rewrite writes the new place of a moved Project, by the version it was read at, and, when Projects lie below it, theirs.
func (s *Service) rewrite(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, old, r row, up []uuid.UUID, change int, hasBelow bool, span [2][]byte) ([]movedProject, error) {
	n, err := q.UpdateProjectPlace(ctx, projectsdb.UpdateProjectPlaceParams{ParentID: r.ParentID, Name: r.Name, Path: r.Path, Ancestors: r.Ancestors, Depth: r.Depth, Now: r.UpdatedAt, OrgID: org, ID: r.ID, Version: old.Version})
	if tenancy.IsDuplicate(err) {
		return nil, ErrTaken
	}
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrVersion
	}
	if hasBelow {
		return moveBelow(ctx, q, org, old, r, up, change, span[0], span[1], s.lim.SubtreeLimit)
	}
	return nil, nil
}

// alias keeps an old path of a Project, and drops the oldest aliases past the limit. It returns how many it dropped.
func (s *Service) alias(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, path []byte, to uuid.UUID) (int, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return 0, err
	}
	if err = q.InsertAlias(ctx, projectsdb.InsertAliasParams{OrgID: org, ID: id, Path: path, ProjectID: to, Now: s.now()}); err != nil {
		return 0, err
	}
	n, err := q.CountAliases(ctx, projectsdb.CountAliasesParams{OrgID: org, Bound: clamp32(s.lim.AliasLimit + 1)})
	if err != nil || n <= int64(s.lim.AliasLimit) {
		return 0, err
	}
	gone, err := q.DropOldestAliases(ctx, projectsdb.DropOldestAliasesParams{OrgID: org, RowLimit: clamp32(n - int64(s.lim.AliasLimit))})
	return len(gone), err
}

// Delete removes a Project that holds nothing: no resource and, unless recursive, no child. With recursive, the Projects below it
// go too, deepest first, each recorded, as long as none of them holds a resource and they are no more than the limit. It returns
// how many Projects it removed. The default Project, and a Project below an archived one, are not deleted.
func (s *Service) Delete(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, recursive bool, check func(Project) error) (int, error) {
	q, err := s.structure(ctx, tx, scope)
	if err != nil {
		return 0, err
	}
	org := scope.Organization().ID()
	r, arch, err := lockChecked(ctx, q, org, id, check)
	if err != nil {
		return 0, err
	}
	switch {
	case r.IsDefault:
		return 0, ErrDefault
	case len(arch) > 0:
		return 0, ErrArchived
	}
	ids, err := s.doomed(ctx, q, org, r, recursive)
	if err != nil {
		return 0, err
	}
	held, err := q.AnyResourceIn(ctx, projectsdb.AnyResourceInParams{OrgID: org, ProjectIds: ids})
	if err != nil || held {
		return 0, errors.Join(err, notEmpty(held))
	}
	for _, p := range ids {
		if _, err = q.DeleteProject(ctx, projectsdb.DeleteProjectParams{OrgID: org, ID: p}); err != nil {
			return 0, refusedDeletion(err)
		}
		if err = s.graphProjectsRemoved(ctx, tx, scope, []uuid.UUID{p}); err != nil {
			return 0, err
		}
		facts := map[string]any{"is_recursive": recursive}
		if recursive {
			facts["root_id"] = r.ID
		}
		if err = s.record(ctx, tx, scope, KindProjectDeleted, projectRef(p), facts); err != nil {
			return 0, err
		}
	}
	if err = s.deleted(ctx, tx, org, ids); err != nil {
		return 0, err
	}
	return len(ids), nil
}

// doomed lists the Projects a deletion of r removes, deepest first: r alone, or with recursive everything below it, which must be
// no more than the limit. Without recursive, a Project that has a child is not deleted.
func (s *Service) doomed(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, r row, recursive bool) ([]uuid.UUID, error) {
	if !recursive {
		child, err := q.AnyChildOf(ctx, projectsdb.AnyChildOfParams{OrgID: org, ParentID: &r.ID})
		if err != nil || child {
			return nil, errors.Join(err, notEmpty(child))
		}
		return []uuid.UUID{r.ID}, nil
	}
	lo, hi := below(r.Path)
	sub, err := q.SubtreeIDs(ctx, projectsdb.SubtreeIDsParams{OrgID: org, FromPath: lo, ToPath: hi, RowLimit: clamp32(s.lim.SubtreeLimit)})
	if err != nil {
		return nil, err
	}
	if len(sub)+1 > s.lim.SubtreeLimit {
		return nil, fmt.Errorf("%w: a deletion removes at most %d Projects", ErrLimit, s.lim.SubtreeLimit)
	}
	ids := make([]uuid.UUID, 0, len(sub)+1)
	for _, p := range sub {
		ids = append(ids, p.ID)
	}
	return append(ids, r.ID), nil
}

// notEmpty is ErrNotEmpty when held.
func notEmpty(held bool) error {
	if held {
		return ErrNotEmpty
	}
	return nil
}

// refusedDeletion turns a refusal of a foreign key (a child or a resource placed while the deletion ran) into ErrNotEmpty.
func refusedDeletion(err error) error {
	if tenancy.IsViolation(err) && !tenancy.IsDuplicate(err) && !tenancy.IsRefusedValue(err) {
		return ErrNotEmpty
	}
	return err
}

// moveBelow rewrites the Projects below a moved one (old as it was, moved as it is now): the old path's prefix becomes the new one
// and the ancestors above it become those of the new parent (above), each Project read from the range of the old path and
// written by its id.
func moveBelow(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, old, moved row, above []uuid.UUID, change int, lo, hi []byte, limit int) ([]movedProject, error) {
	sub, err := q.SubtreeIDs(ctx, projectsdb.SubtreeIDsParams{OrgID: org, FromPath: lo, ToPath: hi, RowLimit: clamp32(limit)})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(sub))
	paths := make([][]byte, 0, len(sub))
	out := make([]movedProject, 0, len(sub))
	for _, p := range sub {
		ids = append(ids, p.ID)
		path := append(slices.Clone(moved.Path), p.Path[len(old.Path):]...)
		paths = append(paths, path)
		out = append(out, movedProject{id: p.ID, name: p.Name, path: string(path), archived: p.State == StateArchived})
	}
	_, err = q.MoveDescendants(ctx, projectsdb.MoveDescendantsParams{
		NewAncestors: above, FirstKept: clamp32(old.Depth), DepthChange: clamp16(change),
		Now: moved.UpdatedAt, Ids: ids, Paths: paths, OrgID: org,
	})
	return out, err
}
