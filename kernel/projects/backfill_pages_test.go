package projects_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// pagedHook tells what it was told of: Created is logged by path. The call whose number (counted from one, the attempts that were
// refused included) is *failAt is refused, and logs nothing.
type pagedHook struct {
	log    *[]string
	calls  *int
	failAt *int
}

func (h pagedHook) Created(_ context.Context, _ tenancy.Tx, _, _ uuid.UUID, path string) error {
	if h.calls != nil {
		*h.calls++
		if *h.calls == *h.failAt {
			return errHook
		}
	}
	*h.log = append(*h.log, path)
	return nil
}

func (pagedHook) PathsChanged(context.Context, tenancy.Tx, uuid.UUID, []uuid.UUID, []string) error {
	return nil
}
func (pagedHook) Deleted(context.Context, tenancy.Tx, uuid.UUID, []uuid.UUID) error { return nil }
func (pagedHook) ResourceMoved(context.Context, tenancy.Tx, uuid.UUID, uuid.UUID, string, uuid.UUID, uuid.UUID) error {
	return nil
}

// pagedWorld is a world whose pages are two Projects, with n Projects made before the graph and before any hook.
func pagedWorld(t *testing.T, n int) *graphWorld {
	t.Helper()
	w := newGraphWorld(t, func(c *projects.Config) { c.Graph = nil; c.PageLimit = 2 })
	for i := range n {
		w.create(w.a, uuid.Nil, fmt.Sprintf("p%d", i))
	}
	w.clock.Set(time.Now().Add(time.Hour)) // after the Organization was made, as the Projects of an Organization are older than a catch-up
	return w
}

// graphed is the part of the world made again with the graph and the hooks given, and the same pages.
func (w *graphWorld) graphed(hooks ...projects.NamedHooks) *projects.Service {
	w.t.Helper()
	cfg := w.cfg
	cfg.Graph, cfg.Hooks = w.g, hooks
	svc, err := projects.New(cfg)
	if err != nil {
		w.t.Fatal(err)
	}
	return svc
}

// A backfill over many pages takes the structure lock for one page of one run at a time, and a Project made between two runs is
// made at once and told to the module as it is made: a run that took every page (the lock held from the first to the last) would
// leave no page for the pages that follow, and one that wrote the graph and told a module in the same run would do both at once.
func TestABackfillTakesOnePageForOneTellerInEachRunAndALiveCreateGoesBetweenThePages(t *testing.T) {
	w := pagedWorld(t, 5) // the default Project and five more: six, three pages of two
	var told []string
	svc := w.graphed(projects.NamedHooks{Module: "inventory", Hooks: pagedHook{log: &told}})
	nodes := func() int {
		n := 0
		ids := []uuid.UUID{projects.DefaultID(w.a.Organization().ID())}
		for _, path := range []string{"p0", "p1", "p2", "p3", "p4", "live"} {
			if p, err := w.resolve(w.a, path); err == nil {
				ids = append(ids, p.ID)
			}
		}
		for _, id := range ids {
			if _, err := w.node(projectRef(id)); err == nil {
				n++
			}
		}
		return n
	}
	if err := w.backfill(t.Context(), svc); err != nil || nodes() != 2 || len(told) != 0 {
		t.Fatalf("the first run: %v, %d of the Projects in the graph, %d told: want one page of the graph and none told", err, nodes(), len(told))
	}
	// A Project is made between the pages, by the part that has the hooks and the graph: it does not wait for the backfill.
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := svc.Create(ctx, tx, w.a, uuid.Nil, "live")
		return err
	})
	if !slices.Equal(told, []string{"live"}) {
		t.Fatalf("a Project made between the pages was told %v, want it told as it was made", told)
	}
	if err := w.backfill(t.Context(), svc); err != nil || nodes() != 5 { // two pages of the old six, and the live one
		t.Fatalf("the second run: %v, %d Projects in the graph", err, nodes())
	}
	runs, err := w.backfillAll(t.Context(), svc)
	if !errors.Is(err, projects.ErrStopSchedule) {
		t.Fatalf("the end of the backfill after %d more runs: %v", runs, err)
	}
	slices.Sort(told)
	want := []string{"default", "live", "live", "p0", "p1", "p2", "p3", "p4"}
	if !slices.Equal(told, want) {
		t.Fatalf("what the module was told: %v, want the live Project twice (as it was made, and again by the walk) and each other once", told)
	}
}

// A run that fails keeps what the runs before it did: the next run goes on from the mark, and the Projects already told are not told
// again.
func TestAFailedRunOfTheBackfillResumesFromItsMark(t *testing.T) {
	w := pagedWorld(t, 5)
	var told []string
	calls, failAt := 0, 3 // the first of the second page of the module
	svc := w.graphed(projects.NamedHooks{Module: "inventory", Hooks: pagedHook{log: &told, calls: &calls, failAt: &failAt}})
	if _, err := w.backfillAll(t.Context(), w.graphed()); !errors.Is(err, projects.ErrStopSchedule) {
		t.Fatalf("the graph: %v", err)
	}
	var err error
	for range 6 { // the module's pages: the second fails
		if err = w.backfill(t.Context(), svc); err != nil {
			break
		}
	}
	if !errors.Is(err, errHook) {
		t.Fatalf("the run with the Project the hook refuses: %v", err)
	}
	if len(told) != 2 {
		t.Fatalf("the module was told of %v before the failure, want the one page before it", told)
	}
	failAt = 0
	if _, err = w.backfillAll(t.Context(), svc); !errors.Is(err, projects.ErrStopSchedule) {
		t.Fatalf("after the hook was mended: %v", err)
	}
	slices.Sort(told)
	if want := []string{"default", "p0", "p1", "p2", "p3", "p4"}; !slices.Equal(told, want) {
		t.Fatalf("what the module was told in all: %v, want each Project once", told)
	}
}

// A Project made on a build that has no hooks (a server of the old build, during a rollout) after the walk passed the place of its
// id is told by the second look, which waits for the settle delay and then reads the Projects made since the walk began.
func TestAProjectMadeWhileTheWalkWasGoingOnIsToldBySecondLook(t *testing.T) {
	w := pagedWorld(t, 2)
	var told []string
	svc := w.graphed(projects.NamedHooks{Module: "inventory", Hooks: pagedHook{log: &told}})
	// The graph, then the module's pages, until its walk is over: the next run waits.
	var err error
	for range 10 {
		if err = w.backfill(t.Context(), svc); err != nil || len(told) == 3 {
			break
		}
	}
	for range 3 { // the run that finds nothing to tell and the waiting
		if err = w.backfill(t.Context(), svc); err != nil {
			break
		}
	}
	if err != nil || len(told) != 3 {
		t.Fatalf("the walk: %v, told %v", err, told)
	}
	late := w.create(w.a, uuid.Nil, "late") // made by the part that has no hooks
	if err = w.backfill(t.Context(), svc); err != nil || slices.Contains(told, "late") {
		t.Fatalf("a run before the settle delay: %v, told %v: it must wait", err, told)
	}
	w.clock.Advance(projects.DefaultSettleDelay + time.Second)
	if _, err = w.backfillAll(t.Context(), svc); !errors.Is(err, projects.ErrStopSchedule) {
		t.Fatalf("the second look: %v", err)
	}
	if got := slices.DeleteFunc(slices.Clone(told), func(p string) bool { return p != "late" }); len(got) != 1 {
		t.Fatalf("the Project made late was told %d times (%v), want once; it is %s", len(got), told, late.Path)
	}
}

// The name of the mark of the graph is not a module's.
func TestAModuleCannotTakeTheNameOfTheMarkOfTheGraph(t *testing.T) {
	w := newGraphWorld(t)
	cfg := w.cfg
	var told []string
	cfg.Hooks = []projects.NamedHooks{{Module: "projects_graph", Hooks: pagedHook{log: &told}}}
	if _, err := projects.New(cfg); !errors.Is(err, projects.ErrConfig) {
		t.Fatalf("hooks under the name of the graph's mark: %v", err)
	}
	cfg.Hooks, cfg.SettleDelay = nil, -time.Second
	if _, err := projects.New(cfg); !errors.Is(err, projects.ErrConfig) {
		t.Fatalf("a settle delay below zero: %v", err)
	}
}
