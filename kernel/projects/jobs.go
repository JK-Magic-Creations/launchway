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

// backfills remembers the Organizations this process has subscribed, so the part writes the subscription once for each.
type backfills struct {
	mu   sync.Mutex
	sub  Subscriber
	done map[[16]byte]bool
}

// UseQueue gives the part the queue it starts the backfill of an Organization's graph on. Until it is given, none starts.
func (s *Service) UseQueue(sub Subscriber) {
	s.backfill.mu.Lock()
	defer s.backfill.mu.Unlock()
	s.backfill.sub = sub
	s.backfill.done = map[[16]byte]bool{}
}

// subscribe starts the Organization's backfill the first time this process works on its Projects. It is one idempotent write, once
// for each Organization each time the server starts; an Organization with Projects from before the graph is found this way, and a
// new one finds nothing to write and ends its schedule at once.
func (s *Service) subscribe(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
	b := &s.backfill
	b.mu.Lock()
	sub, seen := b.sub, b.done[scope.Organization().ID()]
	b.mu.Unlock()
	if sub == nil || seen || s.graph == nil {
		return nil
	}
	if err := sub.Subscribe(ctx, tx, scope, BackfillKind); err != nil {
		return err
	}
	b.mu.Lock()
	b.done[scope.Organization().ID()] = true
	b.mu.Unlock()
	return nil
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

// backfillJob is the handler of the job. It takes the structure lock of the Organization first (the default Project's row, which every
// change to the Projects takes), so no Project is made, renamed, moved, archived or deleted while it reads and writes: what it writes
// is what is there, and a deletion cannot be undone by it. It writes every Project into the graph, as the part writes them (a Project
// already there with the same properties changes nothing), pages by id (a Project that is renamed keeps its id); it tells each module
// whose hooks are new to the Organization (no mark, or one that is not done) of a page of the Projects that exist, as Created does,
// and moves its mark; it records what it did, and ends the schedule when no module is left to catch up.
func (s *Service) backfillJob(ctx context.Context, u *work.Unit, _ []byte) error {
	if s.graph == nil && len(s.hooks) == 0 {
		return jobs.ErrStopSchedule
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return err
	}
	q := projectsdb.New(k.Tx)
	if _, err = lock(ctx, q, k.Scope.Organization().ID(), DefaultID(k.Scope.Organization().ID())); err != nil {
		if errors.Is(err, ErrNotFound) {
			return jobs.ErrStopSchedule // an Organization with no default Project has no Project: the first change makes both
		}
		return err
	}
	if err = s.backfillGraph(ctx, u, k, q); err != nil {
		return err
	}
	pending, err := s.catchUp(ctx, u, k, q)
	if err != nil || pending {
		return err
	}
	return jobs.ErrStopSchedule
}

// page reads the Projects after an id, in the order of ids.
func (s *Service) page(ctx context.Context, q *projectsdb.Queries, org, after uuid.UUID, size int) ([]row, error) {
	got, err := q.ListProjectsAfterID(ctx, projectsdb.ListProjectsAfterIDParams{OrgID: org, After: after, RowLimit: s.limit(size)})
	return convert(got, func(r projectsdb.ListProjectsAfterIDRow) row { return row(r) }), err
}

// backfillGraph writes every Project of the Organization into the graph, a page at a time.
func (s *Service) backfillGraph(ctx context.Context, u *work.Unit, k work.Kernel, q *projectsdb.Queries) error {
	if s.graph == nil {
		return nil
	}
	written, changed, after := int64(0), false, uuid.Nil
	for {
		rows, err := s.page(ctx, q, k.Scope.Organization().ID(), after, backfillPage)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		b := graph.Batch{Nodes: make([]graph.Node, 0, len(rows))}
		for _, r := range rows {
			b.Nodes = append(b.Nodes, graphProject{id: r.ID, name: r.Name, path: string(r.Path), archived: r.State == StateArchived}.node())
		}
		c, err := s.graphWriteChanged(ctx, k.Tx, k.Scope, b)
		if err != nil {
			return err
		}
		changed, written, after = changed || c, written+int64(len(rows)), rows[len(rows)-1].ID
	}
	if !changed {
		return nil
	}
	return u.Record(ctx, entry.Entry{Kind: KindGraphBackfilled, Target: entry.Ref{Kind: "projects.settings", ID: u.Organization()}, Outcome: entry.Succeeded,
		Facts: map[string]any{"projects": written}})
}

// catchUp tells each module whose hooks have not been told of the Organization's Projects of one page of them (Created), and moves
// the module's mark; it says whether any module has more to be told. A module's hook may hear of a Project twice (it was told as the
// Project was made and again here), so Created is for hooks that set what they keep to what the Project is, never add to it.
func (s *Service) catchUp(ctx context.Context, u *work.Unit, k work.Kernel, q *projectsdb.Queries) (pending bool, err error) {
	if len(s.hooks) == 0 {
		return false, nil
	}
	org := k.Scope.Organization().ID()
	marks, err := q.ListHookMarks(ctx, projectsdb.ListHookMarksParams{OrgID: org, RowLimit: maxHookMarks})
	if err != nil {
		return false, err
	}
	for _, h := range s.hooks {
		i := slices.IndexFunc(marks, func(m projectsdb.ListHookMarksRow) bool { return m.Module == h.Module })
		var mark projectsdb.ListHookMarksRow
		if i >= 0 {
			mark = marks[i]
		}
		if mark.IsDone {
			continue
		}
		more, perr := s.tellModule(ctx, u, k, q, h, mark.AfterID)
		if perr != nil {
			return false, perr
		}
		pending = pending || more
	}
	return pending, nil
}

// tellModule tells one module of the page of Projects after its mark, moves the mark and records it; it says whether more follow.
func (s *Service) tellModule(ctx context.Context, u *work.Unit, k work.Kernel, q *projectsdb.Queries, h NamedHooks, after uuid.UUID) (bool, error) {
	org := k.Scope.Organization().ID()
	rows, err := s.page(ctx, q, org, after, backfillPage)
	if err != nil {
		return false, err
	}
	for _, r := range rows {
		if err = s.createdFor(ctx, k.Tx, h, org, r.ID, string(r.Path)); err != nil {
			return false, err
		}
		after = r.ID
	}
	more := len(rows) >= int(s.limit(backfillPage))
	if err = q.UpsertHookMark(ctx, projectsdb.UpsertHookMarkParams{OrgID: org, ID: uuid.NewSHA1(org, []byte(h.Module)), Module: h.Module, AfterID: after, IsDone: !more, Now: s.now()}); err != nil {
		return false, err
	}
	return more, u.Record(ctx, entry.Entry{Kind: KindHooksCaughtUp, Target: entry.Ref{Kind: "projects.settings", ID: u.Organization()}, Outcome: entry.Succeeded,
		Facts: map[string]any{"module": h.Module, "projects": int64(len(rows))}})
}
