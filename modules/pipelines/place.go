package pipelines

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
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// A pipeline is a resource of a Project: the module places it in the kernel's register, following its repository, and writes its
// node of the software graph, in the unit that makes it, and takes both out in the unit that removes it for good.
const (
	// resourcePipeline is the kind of resource a pipeline is.
	resourcePipeline = "pipeline"
	// KindPlace is the job that gives the pipelines that have no place one, beside their repositories. The kernel queues it for each
	// Organization after a change of build.
	KindPlace = "pipelines.place_pipelines"
	// permissionPlace is what making something in a Project one names takes.
	permissionPlace = "project.place"
	placePage       = 100
)

// ErrNotAllowedInProject means that the caller may not make a pipeline in the Project they named.
var ErrNotAllowedInProject = errors.New("pipelines: making a pipeline in a Project you name takes the permission project.place")

// register is where the module keeps the places and the nodes of its pipelines: the kernel's, or none for Records made with New
// alone.
type register struct {
	places *projects.Units
	graph  graphWriter
}

type graphWriter interface {
	WriteIn(ctx context.Context, u *work.Unit, b module.GraphBatch) (module.GraphResult, error)
}

// WithRegister gives the records where to keep the places of pipelines in Projects and their nodes of the software graph.
func (r *Records) WithRegister(places *projects.Units, graph graphWriter) *Records {
	r.register = register{places: places, graph: graph}
	return r
}

// withKitRegister takes the register and the graph the server gave; a server that gave no graph gets none, not a nil one.
func (r *Records) withKitRegister(kit *module.Kit) {
	if g := kit.Graph(); g != nil {
		r.WithRegister(kit.Projects(), g)
		return
	}
	r.WithRegister(kit.Projects(), nil)
}

func nodeOf(id uuid.UUID) module.GraphRef {
	return module.GraphRef{Kind: TargetPipeline, Key: id.String()}
}

// place gives a pipeline its place: in the Project named, or beside its repository when none is (the default Project for one with
// no repository).
func (r *Records) place(ctx context.Context, u *work.Unit, id uuid.UUID, name string, project, repository uuid.UUID) error {
	if r.register.places == nil {
		return nil
	}
	if project != uuid.Nil && project != projects.DefaultID(u.Organization()) {
		may, err := r.authorized(ctx, u, permissionPlace)
		if err != nil {
			return err
		}
		if !may {
			return ErrNotAllowedInProject
		}
	}
	if r.register.graph != nil {
		node := module.GraphNode{Ref: nodeOf(id), Props: map[string]any{"name": name}, How: module.GraphObserved}
		if _, err := r.register.graph.WriteIn(ctx, u, module.GraphBatch{Nodes: []module.GraphNode{node}}); err != nil {
			return err
		}
	}
	_, err := r.register.places.PlaceFollowingIn(ctx, u, resourcePipeline, id, projects.Placement{Project: project, Follows: repository, Visibility: projects.VisibilityOrganization})
	if errors.Is(err, projects.ErrNotFound) {
		return refuse(ErrInvalid, "there is no such Project")
	}
	return err
}

// keep writes to the register whether the pipeline is in the trash, which its lists leave out.
func (r *Records) keep(ctx context.Context, u *work.Unit, id uuid.UUID, trashed bool) error {
	if r.register.places == nil {
		return nil
	}
	return r.register.places.CarryIn(ctx, u, resourcePipeline, id, projects.Listing{Visibility: projects.VisibilityOrganization, Hidden: trashed})
}

// follow has a pipeline follow the repository it is linked to now, none included.
func (r *Records) follow(ctx context.Context, u *work.Unit, id, repository uuid.UUID) error {
	if r.register.places == nil {
		return nil
	}
	err := r.register.places.FollowIn(ctx, u, resourcePipeline, id, repository)
	// One with no place yet follows its repository when it is given one.
	if errors.Is(err, projects.ErrNotFound) {
		return nil
	}
	return err
}

// unplace takes a pipeline that is removed for good out of the register and the graph.
func (r *Records) unplace(ctx context.Context, u *work.Unit, id uuid.UUID) error {
	if r.register.places == nil {
		return nil
	}
	if err := r.register.places.RemoveIn(ctx, u, resourcePipeline, id); err != nil && !errors.Is(err, projects.ErrNotFound) {
		return err
	}
	if r.register.graph == nil {
		return nil
	}
	_, err := r.register.graph.WriteIn(ctx, u, module.GraphBatch{Removes: []module.GraphRef{nodeOf(id)}})
	return err
}

// placeBeside gives a pipeline of an earlier build its place: beside its repository, or, when the repository's Project takes
// nothing more because it is archived, in the default Project, where it does not follow. One repository in an archived Project
// must not stop the pass over every other pipeline.
func (r *Records) placeBeside(ctx context.Context, u *work.Unit, id uuid.UUID, name string, repository uuid.UUID) error {
	err := r.place(ctx, u, id, name, uuid.Nil, repository)
	if errors.Is(err, projects.ErrArchived) {
		return r.place(ctx, u, id, name, projects.DefaultID(u.Organization()), repository)
	}
	return err
}

type placeTask struct {
	// Gone says the pipelines have their places and the pass now looks for places of pipelines that are gone.
	Gone  bool      `json:"gone,omitempty"`
	After uuid.UUID `json:"after"`
}

// PlaceJob looks at one page of the pipelines, gives those that have no place one, and queues the next page. Repeating it changes
// nothing.
func (r *Records) PlaceJob(ctx context.Context, u *work.Unit, raw []byte) error {
	if r.register.places == nil {
		return nil
	}
	var t placeTask
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &t); err != nil {
			return fmt.Errorf("pipelines: the payload of a step of placing: %w", err)
		}
	}
	if t.Gone {
		return r.unplaceGone(ctx, u, t.After)
	}
	rows, err := pipelinesdb.New(u.Tx()).PipelinesToPlace(ctx, pipelinesdb.PipelinesToPlaceParams{OrgID: u.Organization(), After: t.After, RowLimit: placePage})
	if err != nil {
		return err
	}
	ids, err := r.placeRows(ctx, u, rows)
	if err != nil {
		return err
	}
	if len(rows) < placePage {
		return r.lookForGone(ctx, u, uuid.Nil)
	}
	if r.queue == nil {
		return ErrNoQueue
	}
	_, err = r.queue.EnqueueFor(ctx, u, KindPlace, placeTask{After: ids[len(ids)-1]})
	return err
}

// placeRows places those of the pipelines that have no place, writes to the register whether each is in the trash, and returns
// their ids.
func (r *Records) placeRows(ctx context.Context, u *work.Unit, rows []pipelinesdb.PipelinesToPlaceRow) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	placed, err := r.register.places.ListingsIn(ctx, u, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if _, ok := placed[row.ID]; !ok {
			if err = r.placeBeside(ctx, u, row.ID, row.Name, poolOf(row.RepositoryID)); err != nil {
				return nil, err
			}
		}
		if err = r.keep(ctx, u, row.ID, row.IsTrashed); err != nil {
			return nil, err
		}
		if err = r.recount(ctx, u, row.ID); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

// lookForGone queues the next step of the look for places of pipelines that are gone, or takes it at once with no queue.
func (r *Records) lookForGone(ctx context.Context, u *work.Unit, after uuid.UUID) error {
	if r.queue == nil {
		return r.unplaceGone(ctx, u, after)
	}
	_, err := r.queue.EnqueueFor(ctx, u, KindPlace, placeTask{Gone: true, After: after})
	return err
}

// unplaceGone takes out of the register and the graph, a page at a time, the pipelines that are held there and are no more: a
// build from before places, running beside this one during a rollout, removes a pipeline and not its place.
func (r *Records) unplaceGone(ctx context.Context, u *work.Unit, after uuid.UUID) error {
	held, next, more, err := r.register.places.PlacedIn(ctx, u, resourcePipeline, after, placePage)
	if err != nil {
		return err
	}
	if len(held) > 0 {
		there, err := pipelinesdb.New(u.Tx()).ExistingPipelines(ctx, pipelinesdb.ExistingPipelinesParams{OrgID: u.Organization(), Ids: held})
		if err != nil {
			return err
		}
		for _, id := range held {
			if !slices.Contains(there, id) {
				if err = r.unplace(ctx, u, id); err != nil {
					return err
				}
			}
		}
	}
	if !more {
		return nil
	}
	return r.lookForGone(ctx, u, next)
}

// recountDays is how far back the Flights a recount reads ended, the days the sums keep; recountFlights the most it reads.
const (
	recountDays    = 14
	recountFlights = 5000
)

// onDefaultBranch says a Flight ran at the default branch of its pipeline.
func onDefaultBranch(kind, ref, branch string) bool {
	return (kind == RefBranch || kind == "") && (ref == branch || ref == "refs/heads/"+branch)
}

// report tells the register that a Flight started (no status) or ended, so that the Project's sums say it. It is part of the unit
// that starts or ends the Flight.
func (r *Records) report(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, status string) error {
	if r.register.places == nil {
		return nil
	}
	branch, err := pipelinesdb.New(u.Tx()).DefaultBranchOf(ctx, pipelinesdb.DefaultBranchOfParams{OrgID: u.Organization(), ID: fl.PipelineID})
	if err != nil {
		return notFound(err)
	}
	return r.register.places.ReportIn(ctx, u, fl.PipelineID, projects.Report{RunID: fl.ID, Number: fl.Number, Status: status,
		OnDefaultBranch: onDefaultBranch(refKindOf(fl), fl.Ref, branch), At: u.Now()})
}

// recount writes the sums of a pipeline anew from its Flights: a server of an earlier build reported none of those it ran.
func (r *Records) recount(ctx context.Context, u *work.Unit, id uuid.UUID) error {
	q := pipelinesdb.New(u.Tx())
	branch, err := q.DefaultBranchOf(ctx, pipelinesdb.DefaultBranchOfParams{OrgID: u.Organization(), ID: id})
	if err != nil {
		return notFound(err)
	}
	if err = r.register.places.RecountStartIn(ctx, u, id); err != nil {
		return err
	}
	rows, err := q.FlightsToRecount(ctx, pipelinesdb.FlightsToRecountParams{OrgID: u.Organization(), PipelineID: id, DefaultBranch: branch,
		Since: u.Now().AddDate(0, 0, -recountDays), RowLimit: recountFlights})
	if err != nil {
		return err
	}
	runs := make([]projects.Report, 0, len(rows))
	for _, fl := range rows {
		kind := deref(fl.TriggerRefKind)
		if kind == "" {
			kind = deref(fl.RefKind)
		}
		run := projects.Report{RunID: fl.ID, Number: fl.Number, OnDefaultBranch: onDefaultBranch(kind, fl.Ref, branch), At: fl.CreatedAt}
		if fl.FinishedAt != nil {
			run.Status, run.At = fl.Status, *fl.FinishedAt
		}
		runs = append(runs, run)
	}
	return r.register.places.RecountIn(ctx, u, id, runs)
}
