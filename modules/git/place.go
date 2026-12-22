package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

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
	placePage       = 100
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
	_, err := h.register.places.PlaceIn(ctx, u, resourceRepository, id, home, projects.VisibilityOrganization)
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

type placeTask struct {
	After uuid.UUID `json:"after"`
}

// placeJob looks at one page of the repositories, gives those that have no place one, and queues the next page. Repeating it
// changes nothing.
func (h *Hosting) placeJob(ctx context.Context, u *work.Unit, raw []byte) error {
	if h.register.places == nil {
		return nil
	}
	var t placeTask
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &t); err != nil {
			return fmt.Errorf("git: the payload of a step of placing: %w", err)
		}
	}
	rows, err := gitdb.New(u.Tx()).RepositoriesToPlace(ctx, gitdb.RepositoriesToPlaceParams{OrgID: u.Organization(), After: t.After, RowLimit: placePage})
	if err != nil || len(rows) == 0 {
		return err
	}
	names, ids := map[uuid.UUID]string{}, make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		names[row.ID], ids = row.Name, append(ids, row.ID)
	}
	unplaced, err := h.register.places.UnplacedIn(ctx, u, ids)
	if err != nil {
		return err
	}
	for _, id := range unplaced {
		if err = h.place(ctx, u, id, names[id], uuid.Nil); err != nil {
			return err
		}
	}
	if len(rows) < placePage {
		return nil
	}
	if h.jobs == nil {
		return errors.New("git: there are more repositories than one page and the module was given no job queue")
	}
	_, err = h.jobs.EnqueueFor(ctx, u, KindPlace, placeTask{After: ids[len(ids)-1]})
	return err
}
