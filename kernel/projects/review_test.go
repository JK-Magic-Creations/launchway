package projects_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// backfill runs the backfill job of a part once, as the queue does: a run that ends its schedule is committed, so the unit here
// commits it too, and the error that ends the schedule is the answer.
func (w *graphWorld) backfill(ctx context.Context, svc *projects.Service) error {
	var stopped error
	err := w.kernel.Do(actortest.Job(ctx, "projects.graph_backfill", uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
		if stopped = projects.BackfillJob(ctx, svc, u); errors.Is(stopped, projects.ErrStopSchedule) {
			return nil
		}
		return stopped
	})
	if err != nil {
		return err
	}
	return stopped
}

// backfillAll runs the backfill job as the queue does until it ends its schedule, a run at a time, the clock moving past the settle
// delay between runs; it says the runs it took.
func (w *graphWorld) backfillAll(ctx context.Context, svc *projects.Service) (int, error) {
	if after := time.Now().Add(time.Hour); w.clock.Now().Before(after) {
		w.clock.Set(after) // the Projects of an Organization are older than a catch-up: the default Project dates from the Organization
	}
	for runs := 1; runs <= 60; runs++ {
		err := w.backfill(ctx, svc)
		if err != nil {
			return runs, err // the end of the schedule is an error of the job, ErrStopSchedule
		}
		w.clock.Advance(projects.DefaultSettleDelay + time.Second)
	}
	return 60, errors.New("the backfill did not end its schedule in sixty runs")
}

// withHooks is the part of the world made again with the hooks given, on the same database.
func (w *graphWorld) withHooks(hooks ...projects.NamedHooks) *projects.Service {
	w.t.Helper()
	cfg := w.cfg
	cfg.Hooks = hooks
	svc, err := projects.New(cfg)
	if err != nil {
		w.t.Fatal(err)
	}
	return svc
}

// The backfill takes the structure lock of the Organization before it reads: a change of the Projects in flight is waited for, so the
// job never writes into the graph a Project that change is deleting or the path it is replacing. A job that does not wait ends at
// once, whatever is in flight.
func TestTheBackfillWaitsForAChangeOfTheStructureThatIsInFlight(t *testing.T) {
	w := newGraphWorld(t)
	w.create(w.a, uuid.Nil, "alpha")
	inFlight, release, finished := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		finished <- w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
			if _, err := w.svc.Create(ctx, tx, w.a, uuid.Nil, "beta"); err != nil {
				return err
			}
			close(inFlight)
			<-release
			return nil
		})
	}()
	<-inFlight
	ctx, cancel := context.WithTimeout(t.Context(), 750*time.Millisecond)
	err := w.backfill(ctx, w.svc)
	cancel()
	if err == nil || errors.Is(err, projects.ErrStopSchedule) {
		t.Errorf("the job ran while a change of the structure was in flight: %v", err)
	}
	close(release)
	if err = <-finished; err != nil {
		t.Fatal(err)
	}
	if _, err = w.backfillAll(t.Context(), w.svc); !errors.Is(err, projects.ErrStopSchedule) {
		t.Fatalf("the job after the change: %v", err)
	}
	if _, err = w.node(projectRef(w.resolved("beta").ID)); err != nil {
		t.Errorf("the Project made while the job waited: %v", err)
	}
}

func (w *graphWorld) resolved(path string) projects.Project {
	w.t.Helper()
	p, err := w.resolve(w.a, path)
	if err != nil {
		w.t.Fatal(err)
	}
	return p
}

// A module whose hooks are new to the server is told of each Project that was there before them, once, by the job; a module that was
// told is not told again, and one that comes later is told alone.
func TestAModuleWhoseHooksAreNewIsToldOfTheProjectsThatWereThere(t *testing.T) {
	w := newGraphWorld(t)
	a := w.create(w.a, uuid.Nil, "alpha")
	w.create(w.a, a.ID, "beta")
	log := &hookLog{}
	inventory := w.withHooks(projects.NamedHooks{Module: "inventory", Hooks: hook{module: "inventory", log: log}})
	if _, err := w.backfillAll(t.Context(), inventory); !errors.Is(err, projects.ErrStopSchedule) {
		t.Fatalf("the first run: %v", err)
	}
	slices.Sort(log.calls)
	want := []string{"inventory:Created:alpha", "inventory:Created:alpha/beta", "inventory:Created:default"}
	if !slices.Equal(log.calls, want) {
		t.Fatalf("what the module was told of the Projects that were there: %v", log.calls)
	}
	log.calls = nil
	if _, err := w.backfillAll(t.Context(), inventory); !errors.Is(err, projects.ErrStopSchedule) || len(log.calls) != 0 {
		t.Fatalf("a module that was told is told again: %v, %v", err, log.calls)
	}
	both := w.withHooks(projects.NamedHooks{Module: "inventory", Hooks: hook{module: "inventory", log: log}}, projects.NamedHooks{Module: "billing", Hooks: hook{module: "billing", log: log}})
	if _, err := w.backfillAll(t.Context(), both); !errors.Is(err, projects.ErrStopSchedule) {
		t.Fatalf("the run for the module that came later: %v", err)
	}
	slices.Sort(log.calls)
	want = []string{"billing:Created:alpha", "billing:Created:alpha/beta", "billing:Created:default"}
	if !slices.Equal(log.calls, want) {
		t.Fatalf("what the module that came later was told: %v", log.calls)
	}
}

// A move names the Project the resource was read in: a resource that has gone elsewhere since is not moved from where it no longer is,
// and the graph is not touched.
func TestAMoveFromWhereTheResourceNoLongerIsChangesNothing(t *testing.T) {
	w := newGraphWorld(t)
	home := projects.DefaultID(w.a.Organization().ID())
	one, two := w.create(w.a, uuid.Nil, "one"), w.create(w.a, uuid.Nil, "two")
	id := uuid.New()
	if err := w.placeThing(id, home, true, nil); err != nil {
		t.Fatal(err)
	}
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.MoveResourceOf(ctx, tx, w.a, home, id, one.ID)
		return err
	})
	err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		return projects.MoveFromStale(ctx, w.svc, tx, w.a, id, "ping.thing", home, two.ID)
	})
	if !errors.Is(err, projects.ErrVersion) {
		t.Fatalf("a move from a Project the resource left: %v", err)
	}
	if got := w.holds(one.ID, nil); !slices.Equal(got, []string{id.String()}) || len(w.holds(two.ID, nil)) != 0 {
		t.Fatalf("after the refused move: %v here, %v there", got, w.holds(two.ID, nil))
	}
}

// Two moves of one resource at once, and a move against a removal, are made one after the other: the resource ends in one Project, and
// the graph holds exactly one edge of it (or none, when it was removed), the trail naming the Project it really left.
func TestConcurrentMovesAndRemovalsOfOneResourceLeaveTheGraphWhole(t *testing.T) {
	w := newGraphWorld(t)
	home := projects.DefaultID(w.a.Organization().ID())
	one, two := w.create(w.a, uuid.Nil, "one"), w.create(w.a, uuid.Nil, "two")
	id := uuid.New()
	if err := w.placeThing(id, home, true, nil); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, to := range []uuid.UUID{one.ID, two.ID} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
				_, err := w.svc.MoveResourceOf(ctx, tx, w.a, home, id, to)
				return err
			})
		}()
	}
	wg.Wait()
	moved := 0
	for _, err := range errs {
		switch {
		case err == nil:
			moved++
		case !errors.Is(err, projects.ErrNotFound) && !errors.Is(err, projects.ErrVersion):
			t.Errorf("a move that lost: %v", err)
		}
	}
	live := len(w.holds(home, nil)) + len(w.holds(one.ID, nil)) + len(w.holds(two.ID, nil))
	if moved != 1 || live != 1 || len(w.holds(home, nil)) != 0 {
		t.Fatalf("%d moves won and %d edges hold (home %v, one %v, two %v)", moved, live, w.holds(home, nil), w.holds(one.ID, nil), w.holds(two.ID, nil))
	}
}

// A move of a resource whose module wrote no node of it is refused by name: it is a state the module must put right, not a failure.
func TestAMoveOfAResourceThatHasNoNodeIsRefusedByName(t *testing.T) {
	w := newGraphWorld(t, func(c *projects.Config) { c.Graph = nil })
	home := projects.DefaultID(w.a.Organization().ID())
	folder := w.create(w.a, uuid.Nil, "folder")
	id := uuid.New()
	if err := w.placeThing(id, home, false, nil); err != nil {
		t.Fatal(err)
	}
	graphed := w.withGraph()
	err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		_, merr := graphed.MoveResourceOf(ctx, tx, w.a, home, id, folder.ID)
		return merr
	})
	if !errors.Is(err, graph.ErrNoNode) {
		t.Fatalf("a move of a resource with no node: %v", err)
	}
}

func (w *graphWorld) withGraph() *projects.Service {
	w.t.Helper()
	cfg := w.cfg
	cfg.Graph = w.g
	svc, err := projects.New(cfg)
	if err != nil {
		w.t.Fatal(err)
	}
	return svc
}

// The module that owns a resource is told when a person moves it, and the move is refused when its hook refuses.
func TestTheHooksHearOfTheMoveOfAResourceAndCanRefuseIt(t *testing.T) {
	log := &hookLog{}
	fail := ""
	w := newGraphWorld(t, func(c *projects.Config) {
		c.Hooks = []projects.NamedHooks{{Module: "ping", Hooks: hookFailing{hook{module: "ping", log: log}, &fail}}}
	})
	home := projects.DefaultID(w.a.Organization().ID())
	folder := w.create(w.a, uuid.Nil, "folder")
	id := uuid.New()
	if err := w.placeThing(id, home, true, nil); err != nil {
		t.Fatal(err)
	}
	log.calls = nil
	move := func(to uuid.UUID) error {
		return w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := w.svc.MoveResourceOf(ctx, tx, w.a, home, id, to)
			return err
		})
	}
	fail = "ResourceMoved"
	if err := move(folder.ID); !errors.Is(err, errHook) {
		t.Fatalf("a move the hook refuses: %v", err)
	}
	if got := w.holds(home, nil); !slices.Equal(got, []string{id.String()}) {
		t.Fatalf("a refused move left the resource at %v", got)
	}
	fail = ""
	log.calls = nil
	if err := move(folder.ID); err != nil || !slices.Equal(log.calls, []string{"ping:ResourceMoved:1"}) {
		t.Fatalf("the move the hook heard: %v, %v", err, log.calls)
	}
}

// keeper is a hook that keeps the transaction it is lent and uses it in the next call.
type keeper struct {
	hook
	kept  tenancy.Tx
	use   bool
	used  error
	svc   *projects.Service
	scope tenancy.Scope
}

func (k *keeper) Created(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID, path string) error {
	if k.kept == nil {
		k.kept = tx
	}
	if k.use {
		if _, k.used = k.svc.Resolve(ctx, k.kept, k.scope, "default"); k.used != nil {
			return k.used
		}
	}
	return k.hook.Created(ctx, tx, org, id, path)
}

// The transaction a hook is lent is closed when its call returns: a hook that kept it cannot use it, and its use fails the change.
func TestATransactionLentToAHookIsClosedWhenTheCallReturns(t *testing.T) {
	k := &keeper{hook: hook{module: "inventory", log: &hookLog{}}}
	w := newGraphWorld(t, func(c *projects.Config) { c.Hooks = []projects.NamedHooks{{Module: "inventory", Hooks: k}} })
	w.create(w.a, uuid.Nil, "alpha")
	k.use, k.svc, k.scope = true, w.svc, w.a
	err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		_, cerr := w.svc.Create(ctx, tx, w.a, uuid.Nil, "beta")
		return cerr
	})
	if !errors.Is(err, tenancy.ErrLentClosed) || !errors.Is(k.used, tenancy.ErrLentClosed) {
		t.Fatalf("a hook that used the transaction it kept: %v (it saw %v)", err, k.used)
	}
	if _, rerr := w.resolve(w.a, "beta"); !errors.Is(rerr, projects.ErrNotFound) {
		t.Errorf("the Project of the refused creation: %v", rerr)
	}
}

// stuck is a hook that does not return until its context ends.
type stuck struct{ hook }

func (stuck) Created(ctx context.Context, _ tenancy.Tx, _, _ uuid.UUID, _ string) error {
	<-ctx.Done()
	return ctx.Err()
}

// A hook that runs past its time is an error of the hook like any other, and fails the change.
func TestAHookThatRunsPastItsTimeFailsTheChange(t *testing.T) {
	w := newGraphWorld(t, func(c *projects.Config) {
		c.HookTimeout = time.Millisecond
		c.Hooks = []projects.NamedHooks{{Module: "inventory", Hooks: stuck{}}}
	})
	err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		_, cerr := w.svc.Create(ctx, tx, w.a, uuid.Nil, "alpha")
		return cerr
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a hook that waited for its deadline: %v", err)
	}
	if _, rerr := w.resolve(w.a, "alpha"); !errors.Is(rerr, projects.ErrNotFound) {
		t.Errorf("the Project of the creation the hook did not answer: %v", rerr)
	}
}
