package projects

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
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

// backfillJob is the handler of the job: it writes every Project of the Organization into the graph, as the part writes them (a
// Project already there with the same properties changes nothing), records what it wrote, and ends the schedule.
func (s *Service) backfillJob(ctx context.Context, u *work.Unit, _ []byte) error {
	if s.graph == nil {
		return jobs.ErrStopSchedule
	}
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return err
	}
	written, changed, after := int64(0), false, ""
	for {
		page, perr := s.Search(ctx, k.Tx, k.Scope, "", after, backfillPage)
		if perr != nil {
			return perr
		}
		if len(page) == 0 {
			break
		}
		nodes := make([]graphProject, 0, len(page))
		for _, p := range page {
			nodes = append(nodes, graphProject{id: p.ID, name: p.Name, path: p.Path, archived: p.State == StateArchived})
		}
		b := graph.Batch{Nodes: make([]graph.Node, 0, len(nodes))}
		for _, n := range nodes {
			b.Nodes = append(b.Nodes, n.node())
		}
		c, werr := s.graphWriteChanged(ctx, k.Tx, k.Scope, b)
		if werr != nil {
			return werr
		}
		changed, written = changed || c, written+int64(len(page))
		after = page[len(page)-1].Path
	}
	if changed {
		if err = u.Record(ctx, entry.Entry{Kind: KindGraphBackfilled, Target: entry.Ref{Kind: "projects.settings", ID: u.Organization()}, Outcome: entry.Succeeded,
			Facts: map[string]any{"projects": written}}); err != nil {
			return err
		}
	}
	return jobs.ErrStopSchedule
}
