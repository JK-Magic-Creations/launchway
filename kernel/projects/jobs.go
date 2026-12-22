package projects

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects/internal/projectsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

const (
	// BackfillKind is the kind of the job that writes the Projects an Organization made before the software graph into it.
	BackfillKind = "projects.graph_backfill"
	// DefaultBackfillEvery is the period of the job when RegisterJobs is given none.
	DefaultBackfillEvery = time.Minute
	// backfillPage is how many Projects one read of the job takes.
	backfillPage = 500
	// maxHookMarks is the most marks one Organization keeps: one for each module, which a server composes in far fewer.
	maxHookMarks = 1000
)

// Subscriber is the part of the job queue that starts the schedule of an Organization: *jobs.Queue implements it. It is idempotent.
type Subscriber interface {
	Subscribe(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string) error
}

var _ Subscriber = (*jobs.Queue)(nil)

// backfills holds the queue the part starts the backfill on. The part does not remember which Organizations it has subscribed: the
// subscription is one idempotent write in the transaction of the change that asks for it, and remembering it outside the
// transaction would keep a subscription that rolled back, and grow by an entry for each Organization for the life of the process.
type backfills struct {
	mu  sync.Mutex
	sub Subscriber
}

// UseQueue gives the part the queue it starts the backfill of an Organization's graph on. Until it is given, none starts.
func (s *Service) UseQueue(sub Subscriber) {
	s.backfill.mu.Lock()
	defer s.backfill.mu.Unlock()
	s.backfill.sub = sub
}

// subscribe starts the Organization's backfill with each change of the structure of its Projects. It is one idempotent write in the
// change's own transaction: a change that rolls back leaves no subscription, and the next one writes it. An Organization with
// Projects from before the graph is found this way, and a new one finds nothing to write and ends its schedule at once.
func (s *Service) subscribe(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
	b := &s.backfill
	b.mu.Lock()
	sub := b.sub
	b.mu.Unlock()
	if sub == nil || s.graph == nil {
		return nil
	}
	return sub.Subscribe(ctx, tx, scope, BackfillKind)
}

// RegisterJobs registers the job that writes the Projects of an Organization that were made before the graph into it, a schedule of
// its own for each Organization the part has worked on (every, or DefaultBackfillEvery when it is zero). The job writes every Project
// in pages of backfillPage, which an Organization may have at most ProjectLimit of, and ends its schedule when it is done: a run
// that finds the graph whole writes nothing. The resources a module placed are written when it places them, and none was placed
// before the graph existed.
func (s *Service) RegisterJobs(reg *jobs.Registry, every time.Duration) error {
	if every <= 0 {
		every = DefaultBackfillEvery
	}
	if err := reg.Register(part, BackfillKind, s.backfillJob, jobs.KindOptions{}); err != nil {
		return fmt.Errorf("projects: register the backfill of the graph: %w", err)
	}
	if err := reg.EveryOrganization(BackfillKind, every); err != nil {
		return fmt.Errorf("projects: schedule the backfill of the graph: %w", err)
	}
	return nil
}

// backfillJob is the handler of the job. Each run does ONE page (backfillPage Projects) of work for ONE teller (the graph, or one
// module's hooks), in its own transaction: it takes the structure lock of the Organization (the default Project's row, which every
// change to the Projects takes) for that one page and gives it back when the run commits, so a create, a rename or a move waits for
// at most one page of work however many Projects the Organization has, and never for the whole backfill. The work it has done is
// kept in a mark (the table project_hook_marks, one row for the graph and one for each module): a run that fails rolls back its own
// page and the next one goes on from the mark; what is done is never written again. The schedule is the queue of the pages: a run
// that left work leaves its schedule, which runs again at its period.
//
// A teller goes through three states. It catches up: pages by id from the start, the graph written with each Project (a Project
// already there with the same properties changes nothing) and the module told of each (Created). Then it waits the settle delay
// (Config.SettleDelay) from the end of the walk. Then it looks again, by page, at the Projects made or changed since the catch-up began, which
// a build still running during a rollout may have made or changed without telling it, with an id below the mark that the walk had passed. Only
// when every teller has done all three does the job end its schedule.
func (s *Service) backfillJob(ctx context.Context, u *work.Unit, _ []byte) error {
	if s.graph == nil && len(s.hooks) == 0 {
		return jobs.ErrStopSchedule
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return err
	}
	q := projectsdb.New(k.Tx)
	marks, err := marksUnderLock(ctx, q, k.Scope.Organization().ID())
	if err != nil {
		return err
	}
	waiting, now := false, s.now()
	for _, t := range s.tellers() {
		m := markOf(marks, t.mark)
		switch {
		case t.ended && !markOf(marks, graphMark).IsSettled:
			waiting = true // the nodes of deleted Projects are looked for once the graph is filled
			continue
		case m.IsSettled:
			continue
		case t.ended:
			return s.endPage(ctx, u, k, q, t, m)
		case !m.IsDone:
			return s.tellPage(ctx, u, k, q, t, m, false)
		case m.AfterID == uuid.Nil && now.Before(m.UpdatedAt.Add(s.lim.SettleDelay)):
			waiting = true // the walk ended a moment ago: the second look waits for the builds of a rollout to finish
		default:
			return s.tellPage(ctx, u, k, q, t, m, true)
		}
	}
	if waiting {
		return nil
	}
	return jobs.ErrStopSchedule
}

// marksUnderLock takes the lock of the default Project, under which the marks are written, and reads them. An Organization with
// no default Project has no Project (the first change makes both), so there is nothing to do (jobs.ErrStopSchedule).
func marksUnderLock(ctx context.Context, q *projectsdb.Queries, org uuid.UUID) ([]projectsdb.ListHookMarksRow, error) {
	if _, err := lock(ctx, q, org, DefaultID(org)); errors.Is(err, ErrNotFound) {
		return nil, jobs.ErrStopSchedule
	} else if err != nil {
		return nil, err
	}
	return q.ListHookMarks(ctx, projectsdb.ListHookMarksParams{OrgID: org, RowLimit: maxHookMarks})
}

// markOf is the mark kept under a name, the zero mark when there is none.
func markOf(marks []projectsdb.ListHookMarksRow, name string) projectsdb.ListHookMarksRow {
	if i := slices.IndexFunc(marks, func(m projectsdb.ListHookMarksRow) bool { return m.Module == name }); i >= 0 {
		return marks[i]
	}
	return projectsdb.ListHookMarksRow{}
}

// teller is what is told of the Projects of an Organization that were there before it: the graph, or one module's hooks.
type teller struct {
	// mark is the name its mark is kept under: the module's name, or graphMark.
	mark  string
	hooks *NamedHooks
	// ended is the teller that ends the nodes of Projects that are gone: it tells nothing of the Projects that are there.
	ended bool
}

// graphMark and endedMark are the names the marks of the graph are kept under: the part refuses (ErrConfig) the hooks of a module
// of either name.
const (
	graphMark = "projects_graph"
	endedMark = "projects_ended"
)

// tellers are the graph (when there is one), then the modules' hooks in the order of their names, then the end of the nodes of
// Projects that are gone.
func (s *Service) tellers() []teller {
	var out []teller
	if s.graph != nil {
		out = append(out, teller{mark: graphMark})
	}
	for i := range s.hooks {
		out = append(out, teller{mark: s.hooks[i].Module, hooks: &s.hooks[i]})
	}
	if s.graph != nil {
		out = append(out, teller{mark: endedMark, ended: true})
	}
	return out
}

// gone reads one page of the nodes of Projects that hold, after a node id, and answers those whose Project is not there, with the
// id to go on from and whether there may be more.
func (s *Service) gone(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, after uuid.UUID) (refs []graph.Ref, next uuid.UUID, more bool, err error) {
	size := min(backfillPage, s.graph.Settings().MaxPage, s.graph.Settings().MaxBatch)
	held, err := s.graph.HoldingProjects(ctx, tx, scope, kernelViewer{}, after, size)
	if err != nil || len(held) == 0 {
		return nil, after, false, err
	}
	ids := make([]uuid.UUID, 0, len(held))
	for _, h := range held {
		id, perr := uuid.Parse(h.Key)
		if perr != nil {
			return nil, after, false, fmt.Errorf("projects: the key of a node of a Project: %w", perr)
		}
		ids = append(ids, id)
	}
	there, err := projectsdb.New(tx).ExistingProjects(ctx, projectsdb.ExistingProjectsParams{OrgID: scope.Organization().ID(), Ids: ids})
	if err != nil {
		return nil, after, false, err
	}
	exists := make(map[uuid.UUID]bool, len(there))
	for _, id := range there {
		exists[id] = true
	}
	for i, h := range held {
		if !exists[ids[i]] {
			refs = append(refs, graph.Ref{Kind: projectKind, Key: h.Key})
		}
	}
	return refs, held[len(held)-1].ID, len(held) >= size, nil
}

// endPage ends the nodes of one page whose Projects are gone (a build from before the graph deleted them), and moves the mark.
func (s *Service) endPage(ctx context.Context, u *work.Unit, k work.Kernel, q *projectsdb.Queries, t teller, m projectsdb.ListHookMarksRow) error {
	org := k.Scope.Organization().ID()
	refs, next, more, err := s.gone(ctx, k.Tx, k.Scope, m.AfterID)
	if err != nil {
		return err
	}
	if len(refs) > 0 {
		if err = s.graphWrite(ctx, k.Tx, k.Scope, graph.Batch{Removes: refs}); err != nil {
			return err
		}
	}
	if err = q.UpsertHookMark(ctx, projectsdb.UpsertHookMarkParams{OrgID: org, ID: uuid.NewSHA1(org, []byte(t.mark)), Module: t.mark, AfterID: next,
		IsDone: !more, IsSettled: !more, Now: s.now()}); err != nil {
		return err
	}
	return u.Record(ctx, entry.Entry{Kind: KindGraphBackfilled, Target: entry.Ref{Kind: "projects.settings", ID: u.Organization()}, Outcome: entry.Succeeded,
		Facts: map[string]any{"projects": int64(0), "removed": int64(len(refs))}})
}

// Resweep looks, for one Organization, for what a build from before the graph may have changed since its graph was filled, and
// starts the job for it: the server runs it for every Organization once it has started, so an Organization nobody changes is filled
// too, and a change made while an older build served (a rollout, a rollback) is found when a newer one starts again. It writes
// nothing when the Organization is filled and nothing changed. It costs reads bounded by the Projects the Organization has.
func (s *Service) Resweep(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
	if s.graph == nil && len(s.hooks) == 0 {
		return nil
	}
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	if _, err := lock(ctx, q, org, DefaultID(org)); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil // no default Project, no Project
		}
		return err
	}
	marks, err := q.ListHookMarks(ctx, projectsdb.ListHookMarksParams{OrgID: org, RowLimit: maxHookMarks})
	if err != nil {
		return err
	}
	var settled []teller
	for _, t := range s.tellers() {
		if markOf(marks, t.mark).IsSettled {
			settled = append(settled, t)
		}
	}
	if len(settled) < len(s.tellers()) {
		return s.subscribe(ctx, tx, scope)
	}
	missed, err := s.missed(ctx, tx, scope, q, marks, settled)
	if err != nil || !missed {
		return err
	}
	for _, t := range settled {
		if err = q.ReopenHookMark(ctx, projectsdb.ReopenHookMarkParams{OrgID: org, Module: t.mark, AfterID: uuid.Nil, IsDone: !t.ended,
			MarginSeconds: s.lim.SettleDelay.Seconds(), Now: s.now()}); err != nil {
			return err
		}
	}
	return s.subscribe(ctx, tx, scope)
}

// missed says whether a Project was made or changed since a little before the marks settled, or a node holds of a Project that is gone.
func (s *Service) missed(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, q *projectsdb.Queries, marks []projectsdb.ListHookMarksRow, settled []teller) (bool, error) {
	since := s.now()
	for _, t := range settled {
		if at := markOf(marks, t.mark).UpdatedAt; at.Before(since) {
			since = at
		}
	}
	changed, err := q.AnyProjectChangedSince(ctx, projectsdb.AnyProjectChangedSinceParams{OrgID: scope.Organization().ID(), Since: since.Add(-s.lim.SettleDelay)})
	if err != nil || changed || s.graph == nil {
		return changed, err
	}
	for after, more := uuid.Nil, true; more; {
		var refs []graph.Ref
		if refs, after, more, err = s.gone(ctx, tx, scope, after); err != nil || len(refs) > 0 {
			return len(refs) > 0, err
		}
	}
	return false, nil
}

// page reads the Projects after an id, in the order of ids.
func (s *Service) page(ctx context.Context, q *projectsdb.Queries, org, after uuid.UUID, size int) ([]row, error) {
	got, err := q.ListProjectsAfterID(ctx, projectsdb.ListProjectsAfterIDParams{OrgID: org, After: after, RowLimit: s.limit(size)})
	return convert(got, func(r projectsdb.ListProjectsAfterIDRow) row { return row(r) }), err
}

// pageFor reads the page of Projects a teller is to be told of next: after its mark by id, and, in the second look, only those made
// or changed since its catch-up began.
func (s *Service) pageFor(ctx context.Context, q *projectsdb.Queries, org uuid.UUID, m projectsdb.ListHookMarksRow, second bool) ([]row, error) {
	if !second {
		return s.page(ctx, q, org, m.AfterID, backfillPage)
	}
	got, err := q.ListProjectsSinceAfterID(ctx, projectsdb.ListProjectsSinceAfterIDParams{OrgID: org, Since: m.BeganAt, After: m.AfterID, RowLimit: s.limit(backfillPage)})
	return convert(got, func(r projectsdb.ListProjectsSinceAfterIDRow) row { return row(r) }), err
}

// tellPage tells a teller of one page of Projects (the catch-up, or the second look), moves its mark and records what it did. The
// mark moves in the same transaction as the page: a page that fails leaves the mark where it was.
func (s *Service) tellPage(ctx context.Context, u *work.Unit, k work.Kernel, q *projectsdb.Queries, t teller, m projectsdb.ListHookMarksRow, second bool) error {
	org := k.Scope.Organization().ID()
	rows, err := s.pageFor(ctx, q, org, m, second)
	if err != nil {
		return err
	}
	after := m.AfterID
	if t.hooks == nil {
		b := graph.Batch{Nodes: make([]graph.Node, 0, len(rows))}
		for _, r := range rows {
			b.Nodes = append(b.Nodes, graphProject{id: r.ID, name: r.Name, path: string(r.Path), archived: r.State == StateArchived}.node())
		}
		if err = s.graphWrite(ctx, k.Tx, k.Scope, b); err != nil {
			return err
		}
	} else {
		for _, r := range rows {
			if err = s.createdFor(ctx, k.Tx, *t.hooks, org, r.ID, string(r.Path)); err != nil {
				return err
			}
		}
	}
	if len(rows) > 0 {
		after = rows[len(rows)-1].ID
	}
	more := len(rows) >= int(s.limit(backfillPage))
	done, settled := m.IsDone || !more, second && !more
	if !second && !more {
		after = uuid.Nil // the walk is over: the second look starts from the beginning of the Projects made since
	}
	if err = q.UpsertHookMark(ctx, projectsdb.UpsertHookMarkParams{OrgID: org, ID: uuid.NewSHA1(org, []byte(t.mark)), Module: t.mark, AfterID: after,
		IsDone: done, IsSettled: settled, Now: s.now()}); err != nil {
		return err
	}
	facts := map[string]any{"projects": int64(len(rows))}
	kind := KindGraphBackfilled
	if t.hooks != nil {
		kind, facts["module"] = KindHooksCaughtUp, t.mark
	}
	return u.Record(ctx, entry.Entry{Kind: kind, Target: entry.Ref{Kind: "projects.settings", ID: u.Organization()}, Outcome: entry.Succeeded, Facts: facts})
}
