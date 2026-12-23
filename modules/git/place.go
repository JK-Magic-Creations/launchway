package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// A repository is a resource of a Project: the module places it in the kernel's register and writes its node of the software graph,
// in the unit that makes it, and takes both out in the unit that removes it for good.
const (
	// resourceRepository is the kind of resource a repository is, and resourceKind its full name, which its node of the graph has.
	resourceRepository = "repository"
	resourceKind       = Name + "." + resourceRepository
	// KindPlace is the job that gives the repositories that have no place one, in the default Project. The kernel queues it for each
	// Organization after a change of build.
	KindPlace = "git.place_repositories"
	// PermissionRead is what reading a repository takes.
	PermissionRead = "git.read"
	// permissionPlace is what making something in a Project one names takes.
	permissionPlace = "project.place"
	projectPage       = 100
)

// ErrNotAllowed means that the caller may not make a repository in the Project they named.
var ErrNotAllowed = errors.New("git: not allowed")

// register is where the module keeps the places and the nodes of its repositories: the kernel's, or none for a Hosting made
// with New alone.
type register struct {
	places *projects.Units
	graph  graphWriter
}

type graphWriter interface {
	WriteIn(ctx context.Context, u *work.Unit, b module.GraphBatch) (module.GraphResult, error)
}

func nodeOf(id uuid.UUID) module.GraphRef {
	return module.GraphRef{Kind: resourceKind, Key: id.String()}
}

// describe writes the repository's node of the software graph, as it is named now.
func (h *Hosting) describe(ctx context.Context, u *work.Unit, id uuid.UUID, name string) error {
	if h.register.graph == nil {
		return nil
	}
	_, err := h.register.graph.WriteIn(ctx, u, module.GraphBatch{Nodes: []module.GraphNode{{Ref: nodeOf(id), Props: map[string]any{"name": name}, How: module.GraphObserved}}})
	return err
}

// registered is who the register says may read a repository of each visibility. What is missing or not known is private.
func registered(v Visibility) string {
	switch v {
	case Public:
		return projects.VisibilityPublic
	case Internal:
		return projects.VisibilityOrganization
	}
	return projects.VisibilityPrivate
}

// publicAllowed refuses to make a repository anyone may read where the Organization does not allow one.
func (h *Hosting) publicAllowed(ctx context.Context, u *work.Unit, v Visibility) error {
	if h.register.places == nil || v != Public {
		return nil
	}
	allowed, err := h.register.places.AllowsPublicIn(ctx, u)
	if err == nil && !allowed {
		return refuse(ErrInvalid, "the Organization does not allow public repositories: allow public resources in the Project settings first")
	}
	return err
}

// readableByAnyone says whether a repository may be read with no sign-in: it is public and the Organization allows that. One that
// has no place yet, made by an earlier build and not reached by the pass, is what its own row says.
func (h *Hosting) readableByAnyone(ctx context.Context, u *work.Unit, r Repository) (bool, error) {
	if r.Visibility != Public || h.register.places == nil {
		return r.Visibility == Public, nil
	}
	placed, err := h.register.places.ListingsIn(ctx, u, []uuid.UUID{r.ID})
	if err != nil {
		return false, err
	}
	if _, ok := placed[r.ID]; !ok {
		return true, nil
	}
	return h.register.places.AllowsPublicIn(ctx, u)
}

// keep writes to the register what the repository's row now holds.
func (h *Hosting) keep(ctx context.Context, u *work.Unit, id uuid.UUID, v Visibility, trashed bool) error {
	if h.register.places == nil {
		return nil
	}
	return h.register.places.CarryIn(ctx, u, resourceRepository, id, projects.Listing{Visibility: registered(v), Hidden: trashed})
}

// place gives a repository its place: in the Project named, or in the default Project when none is.
func (h *Hosting) place(ctx context.Context, u *work.Unit, id uuid.UUID, name string, project uuid.UUID) error {
	if h.register.places == nil {
		return nil
	}
	home := projects.DefaultID(u.Organization())
	if project != uuid.Nil && project != home {
		if h.mayPlace == nil {
			return ErrNotAllowed
		}
		may, err := h.mayPlace(ctx, u)
		if err != nil {
			return err
		}
		if !may {
			return refuse(ErrNotAllowed, "making a repository in a Project you name takes the permission project.place")
		}
		home = project
	}
	if err := h.describe(ctx, u, id, name); err != nil {
		return err
	}
	// Placed as private, the least anyone is shown, and then told what it is (keep): the register takes a public one only from a
	// repository that already is.
	_, err := h.register.places.PlaceIn(ctx, u, resourceRepository, id, home, projects.VisibilityPrivate)
	if errors.Is(err, projects.ErrNotFound) {
		return refuse(ErrInvalid, "there is no such Project")
	}
	return err
}

// unplace takes a repository that is removed for good out of the register and the graph.
func (h *Hosting) unplace(ctx context.Context, u *work.Unit, id uuid.UUID) error {
	if h.register.places == nil {
		return nil
	}
	if err := h.register.places.RemoveIn(ctx, u, resourceRepository, id); err != nil && !errors.Is(err, projects.ErrNotFound) {
		return err
	}
	if h.register.graph == nil {
		return nil
	}
	_, err := h.register.graph.WriteIn(ctx, u, module.GraphBatch{Removes: []module.GraphRef{nodeOf(id)}})
	return err
}

type projectTask struct {
	// Gone says the repositories have their places and the pass now looks for places of repositories that are gone.
	Gone  bool      `json:"gone,omitempty"`
	After uuid.UUID `json:"after"`
}

// placeJob looks at one page of the repositories, gives those that have no place one, writes to the register what each row holds,
// and queues the next page. It runs after each change of build, so what an earlier build changed during a rollout is carried over.
// Repeating it changes nothing.
func (h *Hosting) placeJob(ctx context.Context, u *work.Unit, raw []byte) error {
	if h.register.places == nil {
		return nil
	}
	var t projectTask
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &t); err != nil {
			return fmt.Errorf("git: the payload of a step of placing: %w", err)
		}
	}
	if t.Gone {
		return h.unplaceGone(ctx, u, t.After)
	}
	q := gitdb.New(u.Tx())
	if t.After == uuid.Nil {
		if err := h.carryPublic(ctx, u); err != nil {
			return err
		}
	}
	rows, err := q.RepositoriesToPlace(ctx, gitdb.RepositoriesToPlaceParams{OrgID: u.Organization(), After: t.After, RowLimit: projectPage})
	if err != nil {
		return err
	}
	ids, err := h.placeRows(ctx, u, rows)
	if err != nil {
		return err
	}
	if len(rows) < projectPage {
		return h.lookForGone(ctx, u, uuid.Nil)
	}
	if h.jobs == nil {
		return errors.New("git: there are more repositories than one page and the module was given no job queue")
	}
	_, err = h.jobs.EnqueueFor(ctx, u, KindPlace, projectTask{After: ids[len(ids)-1]})
	return err
}

// carryPublic holds the Organization's say over public resources to what it did before: one that has public repositories goes on
// allowing them.
func (h *Hosting) carryPublic(ctx context.Context, u *work.Unit) error {
	public, err := gitdb.New(u.Tx()).CountPublicRepositories(ctx, u.Organization())
	if err != nil {
		return err
	}
	return h.register.places.CarryPublicIn(ctx, u, public)
}

// placeRows places those of the repositories that have no place, writes to the register what each row holds, and returns their ids.
func (h *Hosting) placeRows(ctx context.Context, u *work.Unit, rows []gitdb.RepositoriesToPlaceRow) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	placed, err := h.register.places.ListingsIn(ctx, u, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if _, ok := placed[row.ID]; !ok {
			if err = h.place(ctx, u, row.ID, row.Name, uuid.Nil); err != nil {
				return nil, err
			}
		}
		if err = h.keep(ctx, u, row.ID, Visibility(row.Visibility), row.State != "live"); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

// lookForGone queues the next step of the look for places of repositories that are gone, or takes it at once with no queue.
func (h *Hosting) lookForGone(ctx context.Context, u *work.Unit, after uuid.UUID) error {
	if h.jobs == nil {
		return h.unplaceGone(ctx, u, after)
	}
	_, err := h.jobs.EnqueueFor(ctx, u, KindPlace, projectTask{Gone: true, After: after})
	return err
}

// unplaceGone takes out of the register and the graph, a page at a time, the repositories that are held there and are no more:
// a build from before places, running beside this one during a rollout, removes a repository and not its place.
func (h *Hosting) unplaceGone(ctx context.Context, u *work.Unit, after uuid.UUID) error {
	held, next, more, err := h.register.places.PlacedIn(ctx, u, resourceRepository, after, projectPage)
	if err != nil {
		return err
	}
	if len(held) > 0 {
		there, err := gitdb.New(u.Tx()).ExistingRepositories(ctx, gitdb.ExistingRepositoriesParams{OrgID: u.Organization(), Ids: held})
		if err != nil {
			return err
		}
		for _, id := range held {
			if !slices.Contains(there, id) {
				if err = h.unplace(ctx, u, id); err != nil {
					return err
				}
			}
		}
	}
	if !more {
		return nil
	}
	return h.lookForGone(ctx, u, next)
}
